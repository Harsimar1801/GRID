package postgres

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/project"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/transport"
	"grid.local/grid/internal/workload/buildjob"
	"grid.local/grid/internal/workload/dataset"
	"grid.local/grid/internal/workload/javajob"
	"grid.local/grid/internal/workload/nativejob"
	"grid.local/grid/internal/workload/predefined"
	"grid.local/grid/internal/workload/pythonjob"
	"grid.local/grid/internal/workload/renderjob"
	"grid.local/grid/internal/workload/sciencejob"
	"grid.local/grid/internal/workload/videojob"
)

type AdaptiveQueue struct {
	Store  Store
	Policy scheduler.Policy
}

func (q AdaptiveQueue) Acquire(ctx context.Context, offer scheduler.Offer, seconds int) (*execution.Lease, error) {
	return q.Store.acquire(ctx, offer, seconds, &q.Policy)
}

func selectWorker(ctx context.Context, tx pgx.Tx, policy scheduler.Policy, job, caller, kind string, l *execution.Lease, task scheduler.Task, batched, pending bool) ([]byte, error) {
	adapter, taskID := l.Partition.Adapter, l.TaskID
	var now time.Time

	var dependencies, ordinal int
	var edgeBytes *int64
	profiled := l.ProjectSHA256 != "" && adapter != project.Runtime
	if profiled {
		// Only price the selected node's direct edges. The controller projects
		// custom results to at most 14 bytes. Other DAGs fetch verified receipts.
		if err := tx.QueryRow(ctx, `SELECT clock_timestamp(),coalesce(t.input_ordinal,0),coalesce(cardinality(t.dag_parents),0),
  CASE WHEN $2='grid.project-parallel.v1' THEN 14*cardinality(t.dag_parents)
  ELSE (SELECT sum(octet_length(a.structured_result)) FROM tasks parent
    JOIN task_attempts a ON a.id=parent.attempt_id
    WHERE parent.job_id=t.job_id AND parent.input_ordinal=ANY(t.dag_parents)) END,
  (SELECT count(*) FROM tasks s WHERE s.job_id=t.job_id AND cardinality(s.dag_parents)=0
   AND (s.state='pending' OR s.state='retrying' AND s.retry_at<=statement_timestamp()))
  FROM tasks t WHERE t.id=$1`, taskID, kind).Scan(&now, &ordinal, &dependencies, &edgeBytes, &task.Remaining); err != nil {
			return nil, err
		}
		if dependencies > 0 && runtimeGraph(kind) && edgeBytes != nil {
			task.Bytes = float64(*edgeBytes)
		}
	} else if err := tx.QueryRow(ctx, `SELECT clock_timestamp(),
 count(*) FILTER (WHERE (state='pending' OR (state='retrying' AND retry_at<=clock_timestamp()))
 AND (dag_parents IS NULL OR grid_ready(job_id,dag_parents))),
 coalesce(avg(coalesce(input_bytes,16777216)) FILTER (WHERE id<>$2 AND (dag_parents IS NULL OR grid_ready(job_id,dag_parents)) AND
 (state='pending' OR (state='retrying' AND retry_at<=clock_timestamp()))),0)::float8,
 coalesce(max(greatest(0,extract(epoch FROM expires_at-clock_timestamp())))
 FILTER (WHERE state IN ('running','leased')),0)::float8 FROM tasks WHERE job_id=$1`, job, taskID).
		Scan(&now, &task.Remaining, &task.MeanSiblingBytes, &task.ActiveTail); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT w.id,w.cpu_slots,w.memory_mib,
 coalesce((p.profile->>'logical_cores')::float8, w.cpu_slots)*
 (1-coalesce((p.profile->>'cpu_utilization_percent')::float8,0)/100),
 least(w.memory_mib,coalesce(floor((p.profile->>'ram_available_bytes')::float8/1048576),w.memory_mib))::int,
 coalesce((p.profile->>'sha256_v1_bytes_per_second')::float8,0),
 coalesce((p.profile->'limits'->>'concurrent_tasks')::integer,1),
 coalesce((p.profile->'limits'->>'cpu_slots')::integer,w.cpu_slots),
 coalesce((p.profile->'limits'->>'memory_mib')::integer,w.memory_mib),
 w.last_assigned_at,w.waiting_since,
 (SELECT count(*) FROM tasks t WHERE t.worker_id=w.id AND t.state IN ('leased','running')),
 coalesce(h.compute,0),coalesce(h.network,0),h.reliability,w.predefined_operations,coalesce(w.rpc_rtt_seconds,0),
 pressure.overloaded,
 coalesce((SELECT greatest(0.05,least(extract(epoch FROM t.expires_at-statement_timestamp()),
 coalesce((a.scheduling_decision->>'task_seconds')::float8,1)-extract(epoch FROM statement_timestamp()-a.leased_at)))
 FROM tasks t JOIN task_attempts a ON a.id=t.attempt_id WHERE t.worker_id=w.id AND t.state IN ('leased','running')),0)::float8
 FROM workers w JOIN worker_health wh ON wh.id=w.id AND wh.health IN ('ONLINE','BUSY')
 JOIN worker_pressure pressure ON pressure.id=w.id
 CROSS JOIN LATERAL (SELECT CASE WHEN w.telemetry_received_at>=$2 THEN w.hardware_profile END AS profile) p
 CROSS JOIN LATERAL (
 SELECT avg((transfer_bytes-restored_bytes)/greatest(0.01,extract(epoch FROM ended_at-started_at)-transfer_seconds))
 FILTER (WHERE outcome='success' AND transfer_bytes>=65536) AS compute,
 avg(transfer_bytes/greatest(0.01,transfer_seconds)) FILTER (WHERE transfer_bytes>=65536) AS network,
 (4.0+count(*) FILTER (WHERE outcome='success'))/
 (5+count(*) FILTER (WHERE outcome IN ('success','expired','retryable','permanent'))) AS reliability
 FROM (SELECT outcome,transfer_bytes,transfer_seconds,ended_at,started_at,restored_bytes FROM task_attempts
 WHERE worker_id=w.id AND ended_at IS NOT NULL ORDER BY ended_at DESC,id LIMIT 32) recent
 ) h
 WHERE w.unregistered_at IS NULL AND (w.last_poll_at>=$1 OR wh.health='BUSY') AND w.cpu_slots IS NOT NULL
 AND w.dataset_execution AND (NOT $3 OR w.checkpoint_version=$4) AND ($5::text='' OR w.project_sha256=$5) ORDER BY w.id COLLATE "C"`,
		now.Add(-policy.PollWindow), now.Add(-policy.TelemetryTTL), batched, checkpoint.Version, l.ProjectSHA256)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var candidates []scheduler.Worker
	for rows.Next() {
		var w scheduler.Worker
		var last, waiting *time.Time
		var slots, cpu, ram int
		var supportsOperations bool
		if err := rows.Scan(&w.ID, &w.CPU, &w.RAM, &w.FreeCPU, &w.FreeRAM, &w.Benchmark, &slots, &cpu, &ram, &last, &waiting,
			&w.Queued, &w.Throughput, &w.Network, &w.Reliability, &supportsOperations, &w.RTT, &w.Overloaded, &w.BusySeconds); err != nil {
			return nil, err
		}
		w.Compatible = adapter == dataset.Name || (adapter == predefined.Name || adapter == project.Runtime || adapter == pythonjob.Name || nativejob.Supports(adapter) || adapter == javajob.Name || adapter == buildjob.Name || adapter == videojob.Name || adapter == sciencejob.Name || adapter == renderjob.Name) && supportsOperations
		w.Slots = min(1, slots)
		w.CPU = min(w.CPU, cpu)
		w.RAM = min(w.RAM, ram)
		w.FreeCPU = min(w.FreeCPU, float64(w.CPU))
		w.FreeRAM = min(w.FreeRAM, w.RAM)
		if last != nil {
			w.LastAssigned = *last
		}
		if waiting != nil {
			w.WaitingSince = *waiting
		}
		candidates = append(candidates, w)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if profiled {
		return selectRuntime(ctx, tx, now, policy, caller, l, task, candidates, pending, kind, dependencies, ordinal)
	}
	if pending && policy.Elastic.Enabled {
		return balancePending(ctx, tx, now, policy, job, caller, l, task, candidates)
	}
	decision, err := policy.Choose(now, task, candidates)
	if err != nil || decision.Worker != caller {
		return nil, err
	}
	return json.Marshal(decision)
}

// RecordTransfer samples the completed stream under the existing lease fence.
func (s Store) RecordTransfer(ctx context.Context, task, lease string, bytes int, seconds float64) error {
	owner, ok := transport.Worker(ctx)
	if !ok {
		return execution.ErrCredential
	}
	return s.workerTx(ctx, false, func(tx pgx.Tx) error {
		var job string
		err := tx.QueryRow(ctx, `SELECT j.id FROM jobs j JOIN tasks t ON t.job_id=j.id WHERE t.id=$1 FOR UPDATE OF j`, task).Scan(&job)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE task_attempts a SET transfer_bytes=$3,transfer_seconds=$4
  FROM tasks t WHERE t.id=$1 AND t.lease_id=$2 AND t.attempt_id=a.id AND t.state='running'
  AND EXISTS (SELECT FROM workers w WHERE w.id=a.worker_id AND w.session_id=a.owner_session AND w.unregistered_at IS NULL)
  AND t.worker_id=$5 AND t.expires_at>clock_timestamp() AND a.ended_at IS NULL AND a.transfer_seconds IS NULL`, task, lease, bytes, seconds, owner.ID)
		return err
	})
}

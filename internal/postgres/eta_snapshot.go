package postgres

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/eta"
	"grid.local/grid/internal/partition"
)

// All observations in a forecast come from one repeatable-read snapshot.
// Only the controller checks partial outputs. No dataset bytes leave the store.
func etaSnapshot(ctx context.Context, tx pgx.Tx, requested string, poll time.Duration) (eta.Snapshot, error) {
	var s eta.Snapshot
	if err := tx.QueryRow(ctx, "SELECT transaction_timestamp()").Scan(&s.Now); err != nil {
		return s, err
	}
	rows, err := tx.Query(ctx, `SELECT j.id,j.state,j.project_sha256,j.created_at,j.updated_at,j.operation_config,j.batch_checkpoints,j.min_cpu,j.min_ram_mib,
 coalesce(convert_from(j.operation_config,'UTF8')::json->>'kind',j.adapter),
 coalesce(t.id::text,''),coalesce(t.state::text,''),coalesce(t.input_bytes,a.transfer_bytes,16777216),
 t.input_bytes IS NULL AND a.transfer_bytes IS NULL,coalesce(t.worker_id,''),t.retry_at,t.expires_at,
 coalesce(t.attempts,0),`+attemptLimit+`,j.retry_seconds,coalesce(a.started_at,a.leased_at),a.transfer_seconds,
 CASE WHEN t.input_manifest ? 'batch_ends' AND t.state NOT IN ('completed','checkpointed') THEN t.input_manifest END,
 coalesce(t.attempt_id::text,''),coalesce(a.restored_bytes,0),coalesce(a.restored_batches,0)
 FROM (SELECT job_id FROM eta_watch UNION SELECT nullif($1,'')::uuid) wanted
 JOIN jobs j ON j.id=wanted.job_id
 LEFT JOIN tasks t ON t.job_id=j.id AND j.state IN ('queued','running')
 LEFT JOIN task_attempts a ON a.id=t.attempt_id
 ORDER BY j.priority DESC,j.created_at,j.id,t.attempts,t.id`, requested)
	if err != nil {
		return s, err
	}
	defer rows.Close()
	type boundary struct {
		job, task          int
		id, attempt        string
		config, manifest   []byte
		started            *time.Time
		transfer, restored float64
		completed          int
	}
	var boundaries []boundary
	// The production queue has at most one live assignment per worker.
	liveNetwork := map[string]float64{}
	for rows.Next() {
		var j eta.Job
		var t eta.Task
		var b boundary
		var state string
		var ready, expiry *time.Time
		var transfer *float64
		var attempts, limit, delay int
		if err = rows.Scan(&j.ID, &j.State, &j.ProjectSHA256, &j.Created, &j.Updated, &b.config, &j.Batched, &j.MinCPU, &j.MinRAM, &j.Kind, &b.id, &state, &t.Bytes, &t.Unknown, &t.Owner, &ready, &expiry, &attempts, &limit, &delay, &b.started, &transfer, &b.manifest, &b.attempt, &b.restored, &b.completed); err != nil {
			return s, err
		}
		j.Managed = b.config != nil
		if len(s.Jobs) == 0 || s.Jobs[len(s.Jobs)-1].ID != j.ID {
			s.Jobs = append(s.Jobs, j)
		}
		if b.id == "" {
			continue
		}
		b.job = len(s.Jobs) - 1
		job := &s.Jobs[b.job]
		job.Parts++
		job.Bytes += t.Bytes
		if state == "completed" || state == "failed" || state == "cancelled" {
			continue
		}
		t.Sealed = state == "checkpointed"
		t.Retry = state == "retrying" || attempts > 1
		if ready != nil {
			t.Ready = max(0, ready.Sub(s.Now).Seconds())
		}
		if expiry != nil {
			t.Lease = expiry.Sub(s.Now).Seconds()
			t.Exhausted = attempts >= limit
			t.Backoff = float64(min(3600, delay<<max(0, attempts-1)))
			if b.started != nil {
				t.Elapsed = max(0, s.Now.Sub(*b.started).Seconds())
			}
			if transfer != nil {
				b.transfer = *transfer
				t.Transferred = true
				t.Elapsed = max(0, t.Elapsed-b.transfer)
				liveNetwork[t.Owner] = t.Bytes / b.transfer
			}
		}
		if b.manifest != nil {
			b.task = len(job.Tasks)
			boundaries = append(boundaries, b)
		}
		job.Tasks = append(job.Tasks, t)
	}
	if err = rows.Err(); err != nil || len(s.Jobs) == 0 {
		return s, err
	}
	if poll <= 0 {
		poll = 5 * time.Second
	}
	if err = loadETAWorkers(ctx, tx, &s, poll); err != nil {
		return s, err
	}
	if err = loadETAHistory(ctx, tx, &s); err != nil {
		return s, err
	}
	for i := range s.Workers {
		w := &s.Workers[i]
		w.Network.Add(liveNetwork[w.ID])
	}
	for _, b := range boundaries {
		j := &s.Jobs[b.job]
		t := &j.Tasks[b.task]
		var p partition.Part
		if err = json.Unmarshal(b.manifest, &p); err != nil {
			return s, err
		}
		t.Batches = len(p.BatchEnds)
		if t.Owner == "" && !t.Retry {
			continue
		}
		snap, err := latestProgress(ctx, tx, b.id, p, b.config)
		if err != nil {
			return s, err
		}
		t.Offset = float64(snap.Offset)
		t.Batches -= snap.Batches
		if snap.Batches > 0 && snap.Attempt == b.attempt && t.Owner != "" && b.started != nil {
			t.Elapsed = max(0, s.Now.Sub(snap.Published).Seconds())
			t.Transferred = true
			// Live throughput supplements closed attempts without counting an
			// earlier worker's restored prefix as this worker's work.
			for i := range s.Workers {
				w := &s.Workers[i]
				if w.ID == t.Owner {
					h := w.Profiles[j.Kind]
					h.Observe(t.Offset-b.restored, snap.Batches-b.completed, snap.Published.Sub(*b.started).Seconds()-b.transfer)
					w.Profiles[j.Kind] = h
					break
				}
			}
		}
	}
	return s, nil
}

func loadETAWorkers(ctx context.Context, tx pgx.Tx, s *eta.Snapshot, poll time.Duration) error {
	rows, err := tx.Query(ctx, `SELECT w.id,w.project_sha256,w.predefined_operations,w.checkpoint_version=$1,
 h.health IN ('SUSPECTED','OFFLINE'),
 h.health NOT IN ('BUSY','ONLINE') OR NOT w.dataset_execution OR
 (h.health<>'BUSY' AND (w.last_poll_at IS NULL OR w.last_poll_at<$2)),
 least(1,coalesce((p->'limits'->>'concurrent_tasks')::int,1)),
 least(w.cpu_slots,coalesce((p->'limits'->>'cpu_slots')::int,w.cpu_slots),
 coalesce((p->>'logical_cores')::float8,w.cpu_slots)*(1-coalesce((p->>'cpu_utilization_percent')::float8,0)/100)),
 pressure.overloaded,least(w.memory_mib,coalesce((p->'limits'->>'memory_mib')::int,w.memory_mib),
 coalesce(floor((p->>'ram_available_bytes')::float8/1048576),w.memory_mib))::int, 
 coalesce((p->>'sha256_v1_bytes_per_second')::float8,0),coalesce(w.rpc_rtt_seconds,0)
 FROM workers w JOIN worker_health h ON h.id=w.id JOIN worker_pressure pressure ON pressure.id=w.id
 CROSS JOIN LATERAL (SELECT CASE WHEN NOT h.expired THEN w.hardware_profile END AS p) profile
 WHERE w.cpu_slots IS NOT NULL AND (w.unregistered_at IS NULL OR EXISTS
 (SELECT 1 FROM tasks WHERE worker_id=w.id AND state IN ('leased','running'))) ORDER BY w.id`, checkpoint.Version, s.Now.Add(-poll))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		w := eta.Worker{Profiles: map[string]eta.Profile{}}
		if err = rows.Scan(&w.ID, &w.ProjectSHA256, &w.Managed, &w.Batches, &w.Unavailable, &w.Stale, &w.Slots, &w.CPU, &w.Overloaded, &w.RAM, &w.Benchmark, &w.RTT); err != nil {
			return err
		}
		w.Overloaded = w.Overloaded || w.CPU < .1 || w.RAM < 64
		s.Workers = append(s.Workers, w)
	}
	return rows.Err()
}

func loadETAHistory(ctx context.Context, tx pgx.Tx, s *eta.Snapshot) error {
	ids := make([]string, len(s.Workers))
	workers := map[string]*eta.Worker{}
	for i, w := range s.Workers {
		ids[i] = w.ID
		workers[w.ID] = &s.Workers[i]
	}
	rows, err := tx.Query(ctx, `SELECT a.worker_id,coalesce(convert_from(j.operation_config,'UTF8')::json->>'kind',j.adapter),
 coalesce(a.transfer_bytes,t.input_bytes,0),coalesce(a.transfer_seconds,0),
 extract(epoch FROM a.ended_at-coalesce(a.started_at,a.leased_at))::float8,
 a.restored_bytes,coalesce(jsonb_array_length(t.input_manifest->'batch_ends'),1)-a.restored_batches,
 coalesce(a.restore_seconds,0)
 FROM unnest($1::text[]) w(id) CROSS JOIN LATERAL (
 SELECT worker_id,id,task_id,started_at,leased_at,ended_at,transfer_bytes,transfer_seconds,restored_bytes,restored_batches,restore_seconds
 FROM task_attempts WHERE worker_id=w.id AND outcome='success' AND ended_at IS NOT NULL
 ORDER BY ended_at DESC,id DESC LIMIT 32) a
 JOIN tasks t ON t.id=a.task_id JOIN jobs j ON j.id=t.job_id ORDER BY a.ended_at,a.id`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, kind string
		var size, transfer, duration, restored, restore float64
		var batches int
		if err = rows.Scan(&id, &kind, &size, &transfer, &duration, &restored, &batches, &restore); err != nil {
			return err
		}
		w := workers[id]
		h := w.Profiles[kind]
		h.Observe(size-restored, batches, duration-transfer)
		w.Profiles[kind] = h
		if transfer > 0 {
			w.Network.Add(size / transfer)
		}
		s.Restore.Add(restore)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	rows, err = tx.Query(ctx, `SELECT kind,input_bytes,partitions,seconds FROM
 (SELECT * FROM eta_aggregation ORDER BY observed_at DESC,job_id DESC LIMIT 128) recent ORDER BY observed_at,job_id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	s.Aggregation = map[string]eta.Profile{}
	for rows.Next() {
		var kind string
		var size, seconds float64
		var parts int
		if err = rows.Scan(&kind, &size, &parts, &seconds); err != nil {
			return err
		}
		p := s.Aggregation[kind]
		p.Observe(size, parts, seconds)
		s.Aggregation[kind] = p
	}
	return rows.Err()
}

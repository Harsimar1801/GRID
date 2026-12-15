// Package postgres owns all authoritative mutations. Every operation on an
// existing task locks its parent first so sibling reports cannot race rollup.
package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/workload"
)

type Store struct{ Pool *pgxpool.Pool }

func (s Store) Submit(ctx context.Context, parts []workload.Partition) (string, error) {
	return s.SubmitWithPolicy(ctx, parts, execution.Policy{})
}

func (s Store) SubmitWithPolicy(ctx context.Context, parts []workload.Partition, policy execution.Policy) (string, error) {
	if !policy.Valid() || len(parts) == 0 {
		return "", workload.ErrInvalid
	}
	var id string
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		keys := make([]string, len(parts))
		sizes := make([]*int64, len(parts))
		for i, p := range parts {
			if p.Adapter != parts[0].Adapter {
				return workload.ErrInvalid
			}
			keys[i] = p.Input
			sizes[i] = p.InputBytes
		}
		var err error
		var replay bool
		// Input sizes are advisory and can be missing during a storage outage.
		id, replay, err = reserveSubmission(ctx, tx, policy, struct {
			Adapter string
			Keys    []string
		}{parts[0].Adapter, keys})
		if err != nil || replay {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO jobs(adapter,priority,max_attempts,retry_seconds,id,min_cpu,min_ram_mib)
 VALUES($1,$2,coalesce(nullif($3::integer,0),3),coalesce(nullif($4::integer,0),1),$5,$6,$7)`, parts[0].Adapter, policy.Priority, policy.MaxAttempts, policy.RetrySeconds, id, max(10, policy.MinCPU), max(64, policy.MinRAM)); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "INSERT INTO tasks(job_id,input_key,input_bytes) SELECT $1,k,b FROM unnest($2::text[],$3::bigint[]) AS t(k,b)", id, keys, sizes)
		return err
	})
	return id, err
}

const progress = "SELECT id,state,partitions,completed,lines FROM job_progress "

func (s Store) Inspect(ctx context.Context, id string) (execution.Job, error) {
	var j execution.Job
	err := s.Pool.QueryRow(ctx, progress+"WHERE id=$1", id).Scan(&j.ID, &j.State, &j.Partitions, &j.Completed, &j.Lines)
	if errors.Is(err, pgx.ErrNoRows) {
		err = execution.ErrMissing
	}
	return j, err
}

func (s Store) Recent(ctx context.Context) ([]execution.Job, error) {
	rows, err := s.Pool.Query(ctx, progress+"ORDER BY created_at DESC,id LIMIT 30")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[execution.Job])
}

func (s Store) Acquire(ctx context.Context, offer scheduler.Offer, seconds int) (*execution.Lease, error) {
	return s.acquire(ctx, offer, seconds, nil)
}

func (s Store) acquire(ctx context.Context, offer scheduler.Offer, seconds int, policy *scheduler.Policy) (*execution.Lease, error) {
	worker := offer.WorkerID
	var result *execution.Lease
	err := s.workerTx(ctx, false, func(tx pgx.Tx) error {
		// Lock the registration before the parent so replacement, departure
		// and concurrent polls cannot slip between validation and claim.
		pollWindow := 5.0
		if policy != nil {
			pollWindow = policy.PollWindow.Seconds()
		}
		tag, err := tx.Exec(ctx, `UPDATE workers w SET last_seen=clock_timestamp(),last_poll_at=clock_timestamp(),predefined_operations=$6,checkpoint_version=$7,
		 waiting_since=CASE WHEN EXISTS(SELECT 1 FROM tasks t WHERE t.worker_id=w.id AND t.state IN ('leased','running')) THEN NULL
		 WHEN last_poll_at>=clock_timestamp()-make_interval(secs=>$5) THEN coalesce(waiting_since,clock_timestamp())
		 ELSE clock_timestamp() END
         WHERE id=$1 AND session_id=$2 AND cpu_slots=$3 AND memory_mib=$4
         AND unregistered_at IS NULL`, worker, offer.SessionID, offer.CPU, offer.MemoryMiB, pollWindow, offer.PredefinedOperations, int(offer.CheckpointVersion))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return execution.ErrSession
		}
		var job string
		var state execution.State
		var l execution.Lease
		var ordinal int
		var maxAttempts, minCPU, minRAM int
		var batched bool
		var decision []byte
		// A cooldown or an unprofitable steal on the highest priority job
		// must not idle a worker while other compatible jobs need it. Keep
		// the search bounded and release each skipped parent via savepoint.
		// NO KEY UPDATE conflicts with execution writers but permits the
		// KEY SHARE lock taken by an ETA history foreign key.
		skipped := []string{}
		for {
			if len(skipped) >= 8 {
				return nil
			}
			elastic := policy != nil && policy.Elastic.Enabled
			if elastic {
				if _, err = tx.Exec(ctx, "SAVEPOINT placement"); err != nil {
					return err
				}
			}
			err = tx.QueryRow(ctx, `SELECT id,state,adapter,operation_config,batch_checkpoints,max_attempts,min_cpu,min_ram_mib FROM jobs j
   WHERE state IN ('queued','running') AND id<>ALL($4::uuid[])
    AND (operation_config IS NULL OR $2) AND (NOT batch_checkpoints OR $3)
    AND EXISTS(SELECT 1 FROM workers w JOIN worker_health h ON h.id=w.id
      JOIN worker_pressure p ON p.id=w.id
      WHERE w.id=$1 AND w.dataset_execution AND h.health='ONLINE' AND NOT p.overloaded
      AND least(w.memory_mib,coalesce((w.hardware_profile->'limits'->>'memory_mib')::int,w.memory_mib),
       coalesce((w.hardware_profile->>'ram_available_bytes')::float8/1048576,w.memory_mib))>=j.min_ram_mib
      AND coalesce((w.hardware_profile->>'logical_cores')::float8,w.cpu_slots)*
       (1-coalesce((w.hardware_profile->>'cpu_utilization_percent')::float8,0)/100)>=j.min_cpu/100.0)
    AND NOT EXISTS(SELECT 1 FROM tasks WHERE worker_id=$1 AND state IN ('leased','running'))
    AND EXISTS(SELECT 1 FROM tasks WHERE job_id=j.id AND (state='pending' OR (state='retrying' AND retry_at<=clock_timestamp())))
   ORDER BY priority DESC,created_at,id LIMIT 1 FOR NO KEY UPDATE SKIP LOCKED`, worker, offer.PredefinedOperations, offer.CheckpointVersion == checkpoint.Version, skipped).Scan(&job, &state, &l.Partition.Adapter, &l.Partition.Operation, &batched, &maxAttempts, &minCPU, &minRAM)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			// The parent selection's snapshot may predate another claim that
			// committed just before we locked the parent. Re-read eligibility
			// under the lock for both queue paths before changing any job state.
			var bytes int64
			var pending bool
			err = tx.QueryRow(ctx, `SELECT id,coalesce(input_bytes,16777216),state='pending' FROM tasks WHERE job_id=$1
			AND (state='pending' OR (state='retrying' AND retry_at<=clock_timestamp()))
			ORDER BY attempts,id LIMIT 1`, job).Scan(&l.TaskID, &bytes, &pending)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			if policy != nil {
				decision, err = selectWorker(ctx, tx, *policy, job, worker, &l, scheduler.Task{CPU: float64(minCPU) / 100, RAM: minRAM, Bytes: float64(bytes)}, batched, pending)
				if err != nil {
					return err
				}
				if decision == nil {
					if !elastic {
						return nil
					}
					if _, err = tx.Exec(ctx, "ROLLBACK TO SAVEPOINT placement; RELEASE SAVEPOINT placement"); err != nil {
						return err
					}
					skipped = append(skipped, job)
					continue
				}
			}
			break
		}
		if state == execution.Queued {
			if _, err := tx.Exec(ctx, "UPDATE jobs SET state='running' WHERE id=$1", job); err != nil {
				return err
			}
		}
		err = tx.QueryRow(ctx, `UPDATE tasks SET state='leased',attempts=attempts+1,retry_at=NULL,attempt_id=gen_random_uuid(),
   worker_id=$2,lease_id=gen_random_uuid(),expires_at=clock_timestamp()+make_interval(secs=>$3)
   WHERE job_id=$1 AND (state='pending' OR (state='retrying' AND retry_at<=clock_timestamp()))
   AND id=$4
   RETURNING id,lease_id,input_key,attempt_id,attempts`, job, worker, seconds, l.TaskID).Scan(&l.TaskID, &l.ID, &l.Partition.Input, &l.AttemptID, &ordinal)
		if errors.Is(err, pgx.ErrNoRows) {
			// A vanished selection must roll back the entire plan.
			return execution.ErrStale
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO task_attempts(id,task_id,ordinal,worker_id,lease_id,expires_at,scheduling_decision,owner_session)
        SELECT attempt_id,id,attempts,worker_id,lease_id,expires_at,$2::jsonb,$3 FROM tasks WHERE id=$1`, l.TaskID, decision, offer.SessionID)
		if err != nil {
			return err
		}
		if batched {
			if err := restoreProgress(ctx, tx, &l); err != nil {
				return err
			}
		}
		if ordinal > 1 {
			l.Redistributed = true
			if err := recoveryEvent(ctx, tx, l.TaskID, "reassigned", "eligible_poll"); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, "UPDATE workers SET last_assigned_at=clock_timestamp(),waiting_since=NULL WHERE id=$1", worker)
		if err == nil {
			l.FencingToken = uint32(ordinal)
			l.RetryAvailable = ordinal < maxAttempts
			result = &l
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

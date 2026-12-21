// Package postgres owns all authoritative mutations. Every operation on an
// existing task locks its parent first so sibling reports cannot race rollup.
package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"grid.local/grid/internal/application"
	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/project"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/sciencejob"
	"grid.local/grid/internal/workload/videojob"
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
		spec, err := specification(parts[0].Adapter, "", "", keys, workload.ExecutionConfig{}, policy, false)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(spec)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO jobs(adapter,priority,max_attempts,retry_seconds,id,min_cpu,min_ram_mib,workload_spec)
 VALUES($1,$2,coalesce(nullif($3::integer,0),3),coalesce(nullif($4::integer,0),1),$5,$6,$7,$8)`, parts[0].Adapter, policy.Priority, policy.MaxAttempts, policy.RetrySeconds, id, max(10, policy.MinCPU), max(64, policy.MinRAM), raw); err != nil {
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
		// Recheck the exact grant inside every claim, including long-poll retries.
		if offer.ReviewID != "" {
			var granted bool
			err := tx.QueryRow(ctx, `SELECT true FROM workload_reviews r JOIN worker_credentials c USING(worker_id)
    WHERE r.id=$1 AND r.digest=$2 AND r.worker_id=$3 AND r.status='approved' AND r.fingerprint=c.fingerprint
    FOR SHARE OF r`, offer.ReviewID, offer.ProjectSHA256, worker).Scan(&granted)
			if errors.Is(err, pgx.ErrNoRows) {
				offer.ProjectSHA256 = ""
			} else if err != nil {
				return err
			}
		} else if offer.CheckRetirement {
			if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock_shared(40721322)"); err != nil {
				return err
			}
			var retired bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM workload_reviews WHERE status='retired' AND digest=$1)", offer.ProjectSHA256).Scan(&retired); err != nil {
				return err
			}
			if retired {
				offer.ProjectSHA256 = ""
			}
		}
		// Lock the registration before the parent so replacement, departure
		// and concurrent polls cannot slip between validation and claim.
		pollWindow := 5.0
		if policy != nil {
			pollWindow = policy.PollWindow.Seconds()
		}
		tag, err := tx.Exec(ctx, `UPDATE workers w SET last_seen=clock_timestamp(),last_poll_at=clock_timestamp(),predefined_operations=$6,checkpoint_version=$7,project_sha256=$8,
		 waiting_since=CASE WHEN EXISTS(SELECT 1 FROM tasks t WHERE t.worker_id=w.id AND t.state IN ('leased','running')) THEN NULL
		 WHEN last_poll_at>=clock_timestamp()-make_interval(secs=>$5) THEN coalesce(waiting_since,clock_timestamp())
		 ELSE clock_timestamp() END
         WHERE id=$1 AND session_id=$2 AND cpu_slots=$3 AND memory_mib=$4
         AND unregistered_at IS NULL`, worker, offer.SessionID, offer.CPU, offer.MemoryMiB, pollWindow, offer.PredefinedOperations, int(offer.CheckpointVersion), offer.ProjectSHA256)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return execution.ErrSession
		}
		var job, kind string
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
		approved := offer.ProjectSHA256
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
			err = tx.QueryRow(ctx, `SELECT id,state,adapter,operation_config,project_sha256,batch_checkpoints,`+attemptLimit+`,min_cpu,min_ram_mib,application_kind FROM jobs j
   WHERE state IN ('queued','running') AND id<>ALL($4::uuid[])
    AND (j.project_sha256='' OR j.project_sha256=$5) AND (operation_config IS NULL OR $2) AND (NOT batch_checkpoints OR $3)
    AND EXISTS(SELECT 1 FROM workers w JOIN worker_health h ON h.id=w.id
      JOIN worker_pressure p ON p.id=w.id
      WHERE w.id=$1 AND w.dataset_execution AND h.health='ONLINE' AND NOT p.overloaded
      AND least(w.memory_mib,coalesce((w.hardware_profile->'limits'->>'memory_mib')::int,w.memory_mib),
       coalesce((w.hardware_profile->>'ram_available_bytes')::float8/1048576,w.memory_mib))>=j.min_ram_mib
      AND coalesce((w.hardware_profile->>'logical_cores')::float8,w.cpu_slots)*
       (1-coalesce((w.hardware_profile->>'cpu_utilization_percent')::float8,0)/100)>=j.min_cpu/100.0)
    AND NOT EXISTS(SELECT 1 FROM tasks WHERE worker_id=$1 AND state IN ('leased','running'))
    AND EXISTS(SELECT 1 FROM tasks WHERE job_id=j.id AND (dag_parents IS NULL OR grid_ready(job_id,dag_parents)) AND (state='pending' OR (state='retrying' AND retry_at<=clock_timestamp())))
   ORDER BY priority DESC,created_at,id LIMIT 1 FOR NO KEY UPDATE SKIP LOCKED`, worker, offer.PredefinedOperations, offer.CheckpointVersion == checkpoint.Version, skipped, approved).Scan(&job, &state, &l.Partition.Adapter, &l.Partition.Operation, &l.ProjectSHA256, &batched, &maxAttempts, &minCPU, &minRAM, &kind)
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
			err = tx.QueryRow(ctx, `SELECT id,coalesce(input_bytes,16777216),state='pending' FROM tasks WHERE job_id=$1 AND (dag_parents IS NULL OR grid_ready(job_id,dag_parents))
			AND (state='pending' OR (state='retrying' AND retry_at<=clock_timestamp()))
			ORDER BY attempts,id LIMIT 1`, job).Scan(&l.TaskID, &bytes, &pending)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			profiled := l.ProjectSHA256 != "" && l.Partition.Adapter != project.Runtime
			if policy != nil || profiled {
				effective := scheduler.Defaults()
				if policy != nil {
					effective = *policy
				}
				decision, err = selectWorker(ctx, tx, effective, job, worker, kind, &l, scheduler.Task{CPU: float64(minCPU) / 100, RAM: minRAM, Bytes: float64(bytes)}, batched, pending)
				if err != nil {
					return err
				}
				if decision == nil {
					if profiled {
						// Preserve a nonbinding preference and try unrelated work.
						// Only one approval can be offered per poll. Skip every job
						// with this digest, including when more than eight are queued.
						approved = ""
						if elastic {
							if _, err = tx.Exec(ctx, "RELEASE SAVEPOINT placement"); err != nil {
								return err
							}
						}
						continue
					}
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
		var manifest []byte
		if kind == application.SumKind {
			manifest, err = joinManifest(ctx, tx, job, l.TaskID, kind)
			// A broken immutable dependency cannot be repaired by another
			// worker. Do not let it permanently block the head of the queue.
			if errors.Is(err, workload.ErrInvalid) {
				slog.Warn("application dependency invalid", "job_id", job, "task_id", l.TaskID)
				return terminate(ctx, tx, job, execution.Failed)
			}
			if err != nil {
				return err
			}
		}
		if runtimeGraph(kind) {
			l.ApplicationNode, err = runtimeNode(ctx, tx, job, l.TaskID)
			if err != nil {
				return err
			}
		}
		if kind == videojob.GraphKind {
			l.VideoShard, err = videoShard(ctx, tx, job, l.TaskID)
			if err != nil {
				return err
			}
			if l.VideoShard != nil && l.VideoShard.Assembly() {
				if err = verifyVideoSegments(ctx, tx, job, *l.VideoShard, nil); errors.Is(err, workload.ErrInvalid) {
					slog.Warn("video segments invalid", "job_id", job, "task_id", l.TaskID)
					return terminate(ctx, tx, job, execution.Failed)
				} else if err != nil {
					return err
				}
			}
		}
		err = tx.QueryRow(ctx, `UPDATE tasks SET input_manifest=coalesce($5::jsonb,input_manifest),
 input_bytes=coalesce(($5::jsonb->>'size_bytes')::bigint,input_bytes), state='leased',attempts=attempts+1,retry_at=NULL,attempt_id=gen_random_uuid(),
   worker_id=$2,lease_id=gen_random_uuid(),expires_at=clock_timestamp()+make_interval(secs=>$3)
   WHERE job_id=$1 AND (state='pending' OR (state='retrying' AND retry_at<=clock_timestamp()))
   AND id=$4 AND (dag_parents IS NULL OR grid_ready(job_id,dag_parents))
   RETURNING id,lease_id,input_key,attempt_id,attempts,least(node_attempts,$6::int)`, job, worker, seconds, l.TaskID, manifest, maxAttempts).Scan(&l.TaskID, &l.ID, &l.Partition.Input, &l.AttemptID, &ordinal, &maxAttempts)
		if errors.Is(err, pgx.ErrNoRows) {
			// A vanished selection must roll back the entire plan.
			return execution.ErrStale
		}
		if err != nil {
			return err
		}
		if kind == videojob.GraphKind {
			l.Partition.Input, err = videoInput(l.Partition.Operation)
			if err != nil {
				return err
			}
		}
		if l.ApplicationNode != nil {
			l.Partition.Input = l.ProjectSHA256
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
			if l.Partition.Adapter == sciencejob.Name {
				if err := restoreSimulation(ctx, tx, &l); err != nil {
					return err
				}
			}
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

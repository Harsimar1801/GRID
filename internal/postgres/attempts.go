package postgres

import (
	"bytes"
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/transport"
	"grid.local/grid/internal/workload/buildjob"
	"grid.local/grid/internal/workload/javajob"
	"grid.local/grid/internal/workload/nativejob"
	"grid.local/grid/internal/workload/predefined"
	"grid.local/grid/internal/workload/pythonjob"
	"grid.local/grid/internal/workload/sciencejob"
	"grid.local/grid/internal/workload/videojob"
)

// Order locks like claims: credential, registration, parent, task, attempt.
// No worker-supplied clock or claimed owner is authoritative.
func (s Store) Record(ctx context.Context, r checkpoint.Report) error {
	if r.AttemptID == "" || r.FencingToken == 0 || r.FencingToken > 10 {
		return execution.ErrStale
	}
	return s.workerTx(ctx, false, func(tx pgx.Tx) error {
		principal, _ := transport.Worker(ctx)
		var job string
		err := tx.QueryRow(ctx, `SELECT t.job_id FROM task_attempts a JOIN workers w ON w.id=a.worker_id
 JOIN tasks t ON t.id=a.task_id
 WHERE a.id=$1 AND a.task_id=$2 AND a.lease_id=$3 AND a.ordinal=$4
 AND ($5='' OR w.id=$5) AND w.session_id=a.owner_session AND w.unregistered_at IS NULL
 FOR SHARE OF w`, r.AttemptID, r.TaskID, r.LeaseID, r.FencingToken, principal.ID).Scan(&job)
		if errors.Is(err, pgx.ErrNoRows) {
			return execution.ErrStale
		}
		if err != nil {
			return err
		}
		var config, manifest []byte
		var adapter, applicationKind string
		var batched bool
		var size, records int64
		if err = tx.QueryRow(ctx, `SELECT operation_config,adapter,application_kind FROM jobs WHERE id=$1 FOR NO KEY UPDATE`, job).Scan(&config, &adapter, &applicationKind); err != nil {
			return err
		}

		// Take a fresh snapshot after any wait for a competing commit or recovery.
		var previous *string
		var value *int64
		var structured, finalDigest, cursor, receipt []byte
		var started, live bool
		var classification, attempt string
		err = tx.QueryRow(ctx, `SELECT CASE WHEN $2 THEN t.input_manifest END,coalesce(t.input_manifest ? 'batch_ends',false),
 coalesce(t.input_bytes,0),coalesce((t.input_manifest->>'records')::bigint,0),
 a.id,a.outcome,a.result,a.started_at IS NOT NULL,a.structured_result,coalesce(a.failure_class,''),
 a.final_batch_digest,a.checkpoint_digest,(SELECT digest FROM result_receipts WHERE attempt_id=a.id),
 (t.state IN ('leased','running') AND (t.state='running')=(a.started_at IS NOT NULL)
 AND t.attempt_id=a.id AND t.attempts=a.ordinal AND t.lease_id=a.lease_id
 AND (NOT $2 OR t.input_key=(t.input_manifest->>'id')) AND t.worker_id=a.worker_id AND t.expires_at=a.expires_at AND t.expires_at>clock_timestamp()) IS TRUE
 FROM tasks t JOIN task_attempts a ON a.task_id=t.id WHERE a.id=$1 FOR NO KEY UPDATE OF t,a`, r.AttemptID, r.Batch != nil).
			Scan(&manifest, &batched, &size, &records, &attempt, &previous, &value, &started, &structured, &classification, &finalDigest, &cursor, &receipt, &live)
		if err != nil {
			return err
		}
		if previous != nil && *previous == "success" && config != nil && !verified(structured, receipt) {
			return execution.ErrStale
		}
		if previous == nil && !live {
			return execution.ErrStale
		}
		if r.Stage != "" || r.Simulation != nil {
			if !started || previous != nil || !live || r.Monitor != nil || r.Started || r.Checkpoint || r.Retryable || r.Value != nil || r.Structured != nil || r.Batch != nil || r.VideoPercent != 0 || r.FailureClass != "" || r.ArtifactBatch != "" {
				return execution.ErrStale
			}
			if r.Simulation != nil {
				if adapter != sciencejob.Name || r.Stage != "" {
					return execution.ErrStale
				}
				a, parseErr := scienceNodeApproval(ctx, tx, job, r.TaskID, applicationKind, config)
				if parseErr != nil || a == nil {
					return execution.ErrStale
				}
				err = saveSimulation(ctx, tx, a, r)
			} else {
				err = enterStage(ctx, tx, adapter, r)
			}
		} else if r.Monitor != nil {
			if !started || previous != nil || !live {
				return execution.ErrStale
			}
			err = recordExecution(ctx, tx, r, adapter, config)
		} else if r.VideoPercent != 0 {
			if adapter != videojob.Name || !started || previous != nil || r.VideoPercent < 1 || r.VideoPercent > 99 || r.Batch != nil || r.Value != nil || r.Started || r.Checkpoint || r.Structured != nil || r.FailureClass != "" || r.Retryable {
				return execution.ErrStale
			}
			_, err = tx.Exec(ctx, "UPDATE task_attempts SET video_percent=$2 WHERE id=$1 AND coalesce(video_percent,0)<$2", attempt, r.VideoPercent)
		} else if r.Batch != nil {
			if !started || adapter == videojob.Name || adapter == sciencejob.Name {
				return execution.ErrStale
			}
			err = recordBatch(ctx, tx, job, attempt, config, manifest, r, previous != nil, finalDigest, cursor)
		} else if previous != nil {
			// Exact receipt replay is read-only except for promotion of an
			// already durable, independently verified whole-partition result.
			if r.Started || batched && r.Value != nil || classification != r.FailureClass || *previous != outcome(r, false) ||
				!bytes.Equal(structured, r.Structured) || (value == nil) != (r.Value == nil) || value != nil && *value != *r.Value {
				return execution.ErrStale
			}
			if r.Value != nil && !r.Checkpoint {
				return finalize(ctx, tx, job, r.TaskID, true)
			}
			return nil
		} else if r.Started {
			if !started {
				if _, err = tx.Exec(ctx, `UPDATE tasks SET state='running' WHERE id=$1`, r.TaskID); err != nil {
					return err
				}
				_, err = tx.Exec(ctx, `UPDATE task_attempts SET started_at=clock_timestamp() WHERE id=$1`, attempt)
			}
		} else {
			if r.Value != nil && (batched || (config == nil) != (r.Structured == nil)) {
				return execution.ErrStale
			}
			if r.Structured != nil && adapter == sciencejob.Name {
				p, err := scienceNodeApproval(ctx, tx, job, r.TaskID, applicationKind, config)
				if !started || r.Checkpoint || err != nil {
					return execution.ErrStale
				}
				if p != nil {
					result, err := p.Verify(r.Structured)
					if err != nil {
						return execution.ErrStale
					}
					if p.Operation.MonteCarlo != nil {
						prev, err := simulationCursor(ctx, tx, p, r)
						if err != nil {
							return err
						}
						if prev.Samples > 0 && !p.ValidTail(prev, result.Values[1]) || prev.Samples == 0 && !p.VerifyHits(result.Values[1]) {
							return execution.ErrStale
						}
					}
				}
			} else if r.Structured != nil && adapter == videojob.Name {
				p, err := videojob.Parse(config)
				if !started || r.Checkpoint || err != nil || applicationKind == videojob.GraphKind && r.ArtifactBatch == "" {
					return execution.ErrStale
				}
				if _, err = p.Verify(r.Structured); err != nil {
					return execution.ErrStale
				}
			} else if r.Structured != nil && adapter == buildjob.Name {
				p, err := buildjob.Parse(config)
				if !started || err != nil {
					return execution.ErrStale
				}
				if result, err := p.Verify(r.Structured); err != nil || r.Checkpoint && result.Artifact == nil {
					return execution.ErrStale
				}
			} else if r.Structured != nil && adapter == javajob.Name && !runtimeGraph(applicationKind) {
				if _, err := javajob.ParseResult(r.Structured); !started || r.Checkpoint || err != nil {
					return execution.ErrStale
				}
			} else if r.Structured != nil && runtimeGraph(applicationKind) {
				if !started || r.Checkpoint {
					return execution.ErrStale
				}
			} else if r.Structured != nil && nativejob.Supports(adapter) {
				report, err := nativejob.ParseResult(r.Structured)
				if !started || r.Checkpoint || err != nil || report.Adapter != adapter {
					return execution.ErrStale
				}
			} else if r.Structured != nil && adapter == pythonjob.Name {
				if _, err := pythonjob.ParseResult(r.Structured); !started || r.Checkpoint || err != nil {
					return execution.ErrStale
				}
			} else if r.Structured != nil {
				operation, configErr := predefined.Decode(config)
				result, resultErr := predefined.ParseResult(r.Structured)
				if configErr != nil || resultErr != nil || operation.Kind != result.Kind || result.Metrics.InputBytes != size || result.Metrics.RecordsIn != records {
					return execution.ErrStale
				}
			}
			if r.ArtifactBatch != "" {
				if adapter != videojob.Name || r.Structured == nil || r.Checkpoint || r.ArtifactRetention <= 0 {
					return execution.ErrStale
				}
				if err = activateArtifacts(ctx, tx, r.ArtifactBatch, r.TaskID, r.AttemptID, r.ArtifactRetention); err != nil {
					return err
				}
			}
			err = resolve(ctx, tx, job, r, false)
		}
		if err != nil || previous != nil {
			return err
		}
		// A lock wait, reducer or receipt trigger may have crossed the deadline.
		// Abort all tentative writes together before handing off to COMMIT.
		var valid bool
		err = tx.QueryRow(ctx, `SELECT expires_at>clock_timestamp() FROM task_attempts WHERE id=$1`, attempt).Scan(&valid)
		if err == nil && !valid {
			return execution.ErrStale
		}
		return err
	})
}

func outcome(r checkpoint.Report, expired bool) string {
	switch {
	case expired:
		return "expired"
	case r.Value != nil:
		return "success"
	case r.Retryable:
		return "retryable"
	default:
		return "permanent"
	}
}

func resolve(ctx context.Context, tx pgx.Tx, job string, r checkpoint.Report, expired bool) error {
	// Both whole reports and the final cumulative batch cross this boundary.
	// The locked parent serializes the first CSV header against sibling commits.
	if r.Structured != nil {
		if err := validateReceipt(ctx, tx, job, r.TaskID, r.Structured); err != nil {
			return err
		}
	}
	var state execution.State
	err := tx.QueryRow(ctx, `UPDATE tasks t SET
 state=CASE WHEN $3::bigint IS NOT NULL THEN 'checkpointed'::task_state
   WHEN $4 AND t.attempts<least(t.node_attempts,`+attemptLimit+`) THEN 'retrying'::task_state ELSE 'failed'::task_state END,
 retry_at=CASE WHEN $3 IS NULL AND $4 AND t.attempts<least(t.node_attempts,`+attemptLimit+`)
   THEN clock_timestamp()+make_interval(secs=>least(3600,j.retry_seconds*(1<<(t.attempts-1)))) END,
 result=$3,worker_id=NULL,lease_id=NULL,expires_at=NULL
 FROM jobs j WHERE j.id=t.job_id AND j.state='running' AND t.id=$1 AND t.lease_id=$2
 AND t.state IN ('leased','running') AND (t.expires_at<=clock_timestamp())=$5
 AND EXISTS(SELECT 1 FROM task_attempts a WHERE a.id=t.attempt_id AND a.task_id=t.id AND a.ordinal=t.attempts
 AND a.lease_id=t.lease_id AND a.worker_id=t.worker_id AND a.expires_at=t.expires_at AND a.ended_at IS NULL)
 RETURNING t.state`, r.TaskID, r.LeaseID, r.Value, r.Retryable, expired).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		return execution.ErrStale
	}
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE task_attempts SET ended_at=clock_timestamp(),outcome=$2,result=$3,structured_result=$4,failure_class=nullif($5,''),final_batch_digest=$6
  WHERE lease_id=$1 AND ended_at IS NULL`, r.LeaseID, outcome(r, expired), r.Value, r.Structured, r.FailureClass, r.FinalBatchDigest)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return execution.ErrStale
	}
	if r.Value == nil {
		event := "retry_queued"
		if state == execution.Failed {
			event = "retry_exhausted"
			if !r.Retryable {
				event = "permanent_failure"
			}
		}
		reason := r.FailureClass
		if reason == "" {
			reason = outcome(r, expired)
		}
		if err := recoveryEvent(ctx, tx, r.TaskID, event, reason); err != nil {
			return err
		}
	}
	switch state {
	case execution.Failed:
		return terminate(ctx, tx, job, execution.Failed)
	case execution.Checkpointed:
		if !r.Checkpoint {
			return finalize(ctx, tx, job, r.TaskID, false)
		}
	}
	return nil
}

func finalize(ctx context.Context, tx pgx.Tx, job, task string, restored bool) error {
	tag, err := tx.Exec(ctx, `UPDATE tasks SET state='completed' WHERE id=$1 AND state='checkpointed'`, task)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	if err := rollup(ctx, tx, job); err != nil {
		return err
	}
	if restored {
		return recoveryEvent(ctx, tx, task, "checkpoint_restored", "verified_receipt")
	}
	return recoveryEvent(ctx, tx, task, "recovered", "result_committed")
}

func rollup(ctx context.Context, tx pgx.Tx, job string) error {
	_, err := tx.Exec(ctx, `UPDATE jobs SET state=CASE WHEN EXISTS(
 SELECT 1 FROM tasks WHERE job_id=$1 AND state='cancelled')
 THEN 'cancelled'::execution_state ELSE 'succeeded'::execution_state END
 WHERE id=$1 AND state IN ('queued','running')
 AND NOT EXISTS(SELECT 1 FROM tasks WHERE job_id=$1 AND state NOT IN ('completed','cancelled'))`, job)
	return err
}

// The caller holds the parent lock. Preserve already committed checkpoints.
func terminate(ctx context.Context, tx pgx.Tx, job string, state execution.State) error {
	reason := "aborted"
	if state == execution.Cancelled {
		reason = "cancelled"
	}
	if _, err := tx.Exec(ctx, `UPDATE task_attempts a SET outcome=$2,ended_at=clock_timestamp()
 FROM tasks t WHERE t.job_id=$1 AND a.id=t.attempt_id AND a.ended_at IS NULL`, job, reason); err != nil {
		return err
	}
	// A damaged receipt must not block cancellation or prevent other jobs
	// from recovering. Leave the affected checkpoint untouched for inspection.
	if _, err := tx.Exec(ctx, `INSERT INTO recovery_events(job_id,task_id,attempt_id,worker_id,ordinal,event,reason)
 SELECT c.job_id,c.task_id,a.id,a.worker_id,a.ordinal,'integrity_blocked','receipt_mismatch'
 FROM recovery_candidates c JOIN task_attempts a ON a.id=c.attempt_id
 WHERE c.job_id=$1 AND c.state='checkpointed' AND NOT c.verified
 ON CONFLICT(attempt_id,event) DO NOTHING`, job); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE tasks SET state=CASE WHEN state='checkpointed' THEN 'completed'::task_state ELSE $2::task_state END,
 retry_at=NULL,worker_id=NULL,lease_id=NULL,expires_at=NULL
 WHERE job_id=$1 AND (state IN ('pending','leased','running','retrying')
 OR (state='checkpointed' AND EXISTS(SELECT FROM recovery_candidates c WHERE c.task_id=tasks.id AND c.verified)))`, job, state); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE jobs SET state=$2 WHERE id=$1`, job, state)
	return err
}

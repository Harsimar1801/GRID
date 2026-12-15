package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/execution"
)

// ObserveRecovery records affected work without granting or revoking ownership.
// Lock only parents, in stable order, and leave contested jobs for the next pass.
func (s Store) ObserveRecovery(ctx context.Context) error {
	_, err := s.Pool.Exec(ctx, `WITH affected AS (
 SELECT c.job_id,c.task_id,c.attempt_id,a.worker_id,a.ordinal,
 CASE WHEN c.verified THEN 'lease_retained' ELSE 'integrity_blocked' END AS event,
 CASE WHEN NOT c.verified THEN 'receipt_mismatch' ELSE h.reason END AS reason
 FROM recovery_candidates c JOIN jobs j ON j.id=c.job_id
 JOIN task_attempts a ON a.id=c.attempt_id JOIN worker_health h ON h.id=a.worker_id
 WHERE (NOT c.verified OR (c.expires_at>statement_timestamp() AND h.health IN ('SUSPECTED','OFFLINE')))
 AND NOT EXISTS (SELECT FROM recovery_events e WHERE e.attempt_id=c.attempt_id
 AND e.event=CASE WHEN c.verified THEN 'lease_retained' ELSE 'integrity_blocked' END)
 ORDER BY j.id,c.task_id LIMIT 64 FOR NO KEY UPDATE OF j SKIP LOCKED
 )
 INSERT INTO recovery_events(job_id,task_id,attempt_id,worker_id,ordinal,event,reason)
 SELECT * FROM affected ON CONFLICT(attempt_id,event) DO NOTHING`)
	return err
}

// ReapOne serializes with final reports, cancellation and other sweepers.
// Use the same retry budget and delay as an explicit retryable failure.
func (s Store) ReapOne(ctx context.Context) (bool, error) {
	var changed bool
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var job, task string
		var lease *string
		err := tx.QueryRow(ctx, `SELECT j.id,c.task_id,c.lease_id FROM recovery_candidates c
 JOIN jobs j ON j.id=c.job_id
 WHERE c.verified AND (c.state='checkpointed' OR c.expires_at<=statement_timestamp())
 ORDER BY coalesce(c.expires_at,c.updated_at),c.task_id
 LIMIT 1 FOR NO KEY UPDATE OF j SKIP LOCKED`).Scan(&job, &task, &lease)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		changed = true
		if lease == nil {
			return finalize(ctx, tx, job, task, true)
		}
		return resolve(ctx, tx, job, checkpoint.Report{TaskID: task, LeaseID: *lease, Retryable: true}, true)
	})
	// Another transaction may have resolved the attempt between the
	// statement snapshot and the parent lock. Its receipt wins.
	if errors.Is(err, execution.ErrStale) {
		return false, nil
	}
	return changed && err == nil, err
}

// The parent lock orders all events for a job. Use the winning attempt and
// database timestamps, never owner details supplied by a caller.
func recoveryEvent(ctx context.Context, tx pgx.Tx, task, event, reason string) error {
	_, err := tx.Exec(ctx, `INSERT INTO recovery_events(job_id,task_id,attempt_id,worker_id,ordinal,event,reason,retry_at)
 SELECT t.job_id,t.id,a.id,a.worker_id,a.ordinal,$2,
 CASE WHEN $3='expired' THEN CASE
   WHEN EXISTS(SELECT FROM worker_health WHERE id=a.worker_id AND health IN ('OFFLINE','SUSPECTED')) THEN 'worker_unavailable'
   WHEN a.started_at IS NULL THEN 'start_timeout' ELSE 'lease_timeout' END
 ELSE $3 END,t.retry_at
 FROM tasks t JOIN task_attempts a ON a.id=t.attempt_id WHERE t.id=$1
 AND ($2<>'recovered' OR a.ordinal>1 OR EXISTS(
   SELECT FROM recovery_events WHERE attempt_id=a.id AND event='lease_retained'))
 ON CONFLICT(attempt_id,event) DO NOTHING`, task, event, reason)
	return err
}

func (s Store) RecoveryEvents(ctx context.Context, job string, after int64) ([]execution.RecoveryEvent, error) {
	var exists bool
	if err := s.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM jobs WHERE id=$1)", job).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, execution.ErrMissing
	}
	rows, err := s.Pool.Query(ctx, `SELECT id,job_id,task_id,attempt_id,worker_id,ordinal,event,reason,retry_at,observed_at
 FROM recovery_events WHERE job_id=$1 AND id>$2 ORDER BY id LIMIT 100`, job, after)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[execution.RecoveryEvent])
}

package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/execution"
)

// Cancel takes the same parent lock as reports and recovery. Successful
// partitions remain immutable. An identical cancellation is safe to retry.
func (s Store) Cancel(ctx context.Context, id string) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var state execution.State
		err := tx.QueryRow(ctx, "SELECT state FROM jobs WHERE id=$1 FOR UPDATE", id).Scan(&state)
		if errors.Is(err, pgx.ErrNoRows) {
			return execution.ErrMissing
		}
		if err != nil {
			return err
		}
		if state == execution.Cancelled {
			return nil
		}
		if !execution.CanTransition(state, execution.Cancelled, false) {
			return execution.ErrTerminal
		}
		var unfinished bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tasks WHERE job_id=$1 AND state NOT IN ('checkpointed','completed'))`, id).Scan(&unfinished); err != nil {
			return err
		}
		if !unfinished {
			return execution.ErrTerminal
		}
		return terminate(ctx, tx, id, execution.Cancelled)
	})
}

func (s Store) CancelTask(ctx context.Context, id string) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var job string
		err := tx.QueryRow(ctx, `SELECT j.id FROM jobs j JOIN tasks t ON t.job_id=j.id WHERE t.id=$1 FOR UPDATE OF j`, id).Scan(&job)
		if errors.Is(err, pgx.ErrNoRows) {
			return execution.ErrTaskMissing
		}
		if err != nil {
			return err
		}
		var state execution.State
		if err := tx.QueryRow(ctx, "SELECT state FROM tasks WHERE id=$1 FOR UPDATE", id).Scan(&state); err != nil {
			return err
		}
		if state == execution.Cancelled {
			return nil
		}
		if !execution.CanTransition(state, execution.Cancelled, true) {
			return execution.ErrTaskTerminal
		}
		if _, err := tx.Exec(ctx, `UPDATE task_attempts SET outcome='cancelled',ended_at=clock_timestamp() WHERE task_id=$1 AND ended_at IS NULL`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tasks SET state='cancelled',worker_id=NULL,lease_id=NULL,expires_at=NULL,retry_at=NULL WHERE id=$1`, id); err != nil {
			return err
		}
		// Descendants cannot be live until this node commits. Leave
		// unrelated branches free to finish, as for independent tasks.
		if _, err := tx.Exec(ctx, `WITH RECURSIVE blocked(ord) AS (
 SELECT input_ordinal FROM tasks WHERE id=$1 AND dag_parents IS NOT NULL
 UNION SELECT t.input_ordinal FROM tasks t JOIN blocked b ON b.ord=ANY(t.dag_parents)
 WHERE t.job_id=$2)
 UPDATE tasks SET state='cancelled' WHERE job_id=$2 AND state='pending'
 AND input_ordinal IN (SELECT ord FROM blocked)`, id, job); err != nil {
			return err
		}
		return rollup(ctx, tx, job)
	})
}

const taskFields = `SELECT CASE WHEN j.project_sha256<>'' AND j.adapter<>'grid.cpu.v1' THEN
 (SELECT jsonb_agg(jsonb_build_object('attempt',x.ordinal,'stage',s.stage,'at',s.entered_at) ORDER BY x.ordinal,s.position)
 FROM task_attempts x JOIN runtime_stages s ON s.attempt_id=x.id WHERE x.task_id=t.id) END,
 CASE WHEN j.adapter='grid.video.v1' AND t.state='completed' THEN 100 WHEN t.state='running' THEN a.video_percent END,a.scheduling_decision,t.attempt_id,t.retry_at,j.priority,least(t.node_attempts,` + attemptLimit + `),j.retry_seconds,
 t.id,t.job_id,t.state,t.attempts,t.worker_id,t.expires_at,t.result FROM tasks t JOIN jobs j ON j.id=t.job_id
 LEFT JOIN task_attempts a ON a.id=t.attempt_id `

func (s Store) Tasks(ctx context.Context, id string) ([]execution.Task, error) {
	rows, err := s.Pool.Query(ctx, taskFields+"WHERE t.job_id=$1 ORDER BY t.input_ordinal,t.id", id)
	if err != nil {
		return nil, err
	}
	tasks, err := pgx.CollectRows(rows, pgx.RowToStructByPos[execution.Task])
	// Submission commits the parent with at least one child.
	if err == nil && len(tasks) == 0 {
		return nil, execution.ErrMissing
	}
	return tasks, err
}

func (s Store) Task(ctx context.Context, id string) (execution.Task, error) {
	var t execution.Task
	err := s.Pool.QueryRow(ctx, taskFields+"WHERE t.id=$1", id).Scan(&t.RuntimeStages, &t.VideoPercent, &t.SchedulingDecision, &t.AttemptID, &t.RetryAt, &t.Priority, &t.MaxAttempts, &t.RetrySeconds, &t.ID, &t.JobID, &t.State, &t.Attempts, &t.WorkerID, &t.ExpiresAt, &t.Lines)
	if errors.Is(err, pgx.ErrNoRows) {
		err = execution.ErrTaskMissing
	}
	return t, err
}

package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/monitor"
	"grid.local/grid/internal/workload/pythonjob"
)

// Called only inside Record, with the current credential, registration,
// parent, running task and attempt locked. Never extend a lease here.
func recordExecution(ctx context.Context, tx pgx.Tx, r checkpoint.Report, adapter string, config []byte) error {
	u := r.Monitor
	if !u.Valid() || r.Batch != nil || r.Started || r.Value != nil || r.Structured != nil || r.Retryable || r.FailureClass != "" || r.VideoPercent != 0 || r.Checkpoint {
		return execution.ErrStale
	}
	var args []string
	if adapter == pythonjob.Name {
		a, e := pythonjob.Parse(config)
		if e != nil {
			return execution.ErrStale
		}
		args = a.Args
	}
	samples := append([]monitor.Sample(nil), u.Samples...)
	for i, s := range samples {
		if s.Kind == "stdout" || s.Kind == "stderr" {
			samples[i].Text = monitor.Redact(s.Text, args...)
		}
	}
	raw, err := json.Marshal(samples)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(raw)
	var last int
	var prev []byte
	err = tx.QueryRow(ctx, `SELECT CASE WHEN last_attempt=$2 THEN last_batch ELSE 0 END,last_digest
 FROM execution_streams WHERE task_id=$1 FOR UPDATE`, r.TaskID, r.AttemptID).Scan(&last, &prev)
	if errors.Is(err, pgx.ErrNoRows) {
		return execution.ErrStale
	}
	if err != nil {
		return err
	}
	if int(u.Sequence) == last && bytes.Equal(digest[:], prev) {
		return nil
	}
	if int(u.Sequence) != last+1 {
		return execution.ErrStale
	}
	if _, err = tx.Exec(ctx, "UPDATE execution_streams SET last_attempt=$2,last_batch=$3,last_digest=$4 WHERE task_id=$1", r.TaskID, r.AttemptID, u.Sequence, digest[:]); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "SELECT append_execution($1,$2,$3::jsonb)", r.TaskID, r.FencingToken, raw)
	return err
}

// Read the current head and page from one statement snapshot. Never let a
// supplied task ID select a stream outside the requested job.
func (s Store) ExecutionPage(ctx context.Context, job, task string, after int64) (monitor.Page, error) {
	var p monitor.Page
	var raw []byte
	err := s.Pool.QueryRow(ctx, `SELECT t.state,s.head,coalesce((SELECT jsonb_agg(body || jsonb_build_object('seq',seq,'attempt',ordinal,'at',observed_at) ORDER BY seq)
 FROM (SELECT seq,body,ordinal,observed_at FROM execution_events
 WHERE task_id=t.id AND seq>$3 AND observed_at>statement_timestamp()-interval '24 hours'
 ORDER BY seq LIMIT $4) e),'[]'::jsonb)
 FROM tasks t JOIN execution_streams s ON s.task_id=t.id WHERE t.job_id=$1 AND t.id=$2`, job, task, after, monitor.PageSize).Scan(&p.State, &p.Head, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, execution.ErrTaskMissing
	}
	if err == nil {
		err = json.Unmarshal(raw, &p.Rows)
	}
	return p, err
}

func (s Store) trimExecution(ctx context.Context) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM execution_events WHERE (task_id,seq) IN
 (SELECT task_id,seq FROM execution_events WHERE observed_at<=statement_timestamp()-interval '24 hours'
 ORDER BY observed_at LIMIT 4096 FOR UPDATE SKIP LOCKED)`)
	return err
}

func (s Store) MonitorExecutionRetention(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for ctx.Err() == nil {
		check, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := s.trimExecution(check)
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.Warn("execution event retention delayed")
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

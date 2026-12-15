package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"grid.local/grid/internal/eta"
	"grid.local/grid/internal/execution"
)

func (s Store) ETA(ctx context.Context, id string, poll time.Duration) (eta.Estimate, error) {
	var result eta.Estimate
	err := pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		snap, err := etaSnapshot(ctx, tx, id, poll)
		if err != nil {
			return err
		}
		for _, e := range snap.Predict() {
			if strings.EqualFold(e.JobID, id) {
				result = e
				return nil
			}
		}
		return execution.ErrMissing
	})
	return result, err
}

func (s Store) ETAHistory(ctx context.Context, id string, after int64) ([]eta.Sample, error) {
	if _, err := s.Inspect(ctx, id); err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, "SELECT id,sample FROM eta_history WHERE job_id=$1 AND id>$2 ORDER BY id LIMIT 100", id, after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []eta.Sample{}
	for rows.Next() {
		var entry eta.Sample
		if err := rows.Scan(&entry.ID, &entry.Estimate); err != nil {
			return nil, err
		}
		result = append(result, entry)
	}
	return result, rows.Err()
}

// Only successful on-demand builds supply feedback. Bound the delay
// and return the artifact even when recording fails.
func (s Store) RecordAggregation(ctx context.Context, id, kind string, d time.Duration) {
	if d <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer cancel()
	_, err := s.Pool.Exec(ctx, `INSERT INTO eta_aggregation(job_id,kind,input_bytes,partitions,seconds)
 SELECT job_id,$2,sum(input_bytes),count(*),$3 FROM tasks WHERE job_id=$1 GROUP BY job_id
 ON CONFLICT(job_id) DO NOTHING`, id, kind, d.Seconds())
	if err != nil && ctx.Err() == nil {
		slog.Debug("aggregation timing unavailable", "job_id", id)
	}
}

func (s Store) sampleETA(ctx context.Context, poll time.Duration) error {
	// A concurrent job transition can invalidate the repeatable-read
	// snapshot during the history FK check. Retry with a fresh snapshot.
	err := s.writeETA(ctx, poll)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "40001" && ctx.Err() == nil {
		return s.writeETA(ctx, poll)
	}
	return err
}

func (s Store) writeETA(ctx context.Context, poll time.Duration) error {
	return pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		var acquired bool
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended(current_schema()||'.eta',0))`).Scan(&acquired); err != nil || !acquired {
			return err
		}
		snap, err := etaSnapshot(ctx, tx, "", poll)
		if err != nil || len(snap.Jobs) == 0 {
			return err
		}
		batch := &pgx.Batch{}
		for _, e := range snap.Predict() {
			raw, err := json.Marshal(e)
			if err != nil {
				return err
			}
			batch.Queue("INSERT INTO eta_history(job_id,sample) VALUES($1,$2::jsonb)", e.JobID, raw)
			batch.Queue(`DELETE FROM eta_history WHERE job_id=$1 AND id<=
    (SELECT id FROM eta_history WHERE job_id=$1 ORDER BY id DESC OFFSET 360 LIMIT 1)`, e.JobID)
			if e.State != "running" && e.State != "queued" {
				batch.Queue("DELETE FROM eta_watch WHERE job_id=$1", e.JobID)
			}
		}
		return tx.SendBatch(ctx, batch).Close()
	})
}

func (s Store) MonitorETA(ctx context.Context, poll time.Duration, refresh <-chan struct{}) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		step, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := s.sampleETA(step, poll)
		cancel()
		if err != nil && ctx.Err() == nil {
			var pg *pgconn.PgError
			code := "unavailable"
			if errors.As(err, &pg) {
				code = pg.Code
			}
			slog.Warn("ETA snapshot unavailable", "code", code)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-refresh:
			// Coalesce a burst of committed reassignments.
			select {
			case <-ctx.Done():
				return
			case <-time.After(250 * time.Millisecond):
			}
			select {
			case <-refresh:
			default:
			}
		}
	}
}

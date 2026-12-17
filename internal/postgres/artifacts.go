package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/artifact"
	"grid.local/grid/internal/execution"
)

func (s Store) ArtifactTask(ctx context.Context, job, task string) (artifact.Task, error) {
	var t artifact.Task
	var digest []byte
	var state string
	err := s.Pool.QueryRow(ctx, `SELECT j.id,a.id,j.adapter,a.structured_result,r.digest,j.operation_config,t.state
 FROM tasks t JOIN jobs j ON j.id=t.job_id JOIN task_attempts a ON a.id=t.attempt_id
 LEFT JOIN result_receipts r ON r.attempt_id=a.id
 WHERE t.id=$1 AND ($2='' OR j.id=nullif($2,'')::uuid) AND t.state IN ('completed','failed','cancelled')
 AND j.project_sha256<>'' AND j.adapter<>'grid.cpu.v1'`, task, job).Scan(&t.Job, &t.Attempt, &t.Adapter, &t.Result, &digest, &t.Config, &state)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, execution.ErrTaskMissing
	}
	if err == nil && state == "completed" && !verified(t.Result, digest) {
		err = artifact.ErrIntegrity
	}
	if err == nil && state != "completed" {
		t.Result = nil
	}
	return t, err
}

func (s Store) ArtifactManifest(ctx context.Context, job, task string) (artifact.Manifest, string, error) {
	m := artifact.Manifest{Version: 1}
	var id string
	var raw []byte
	var active bool
	err := s.Pool.QueryRow(ctx, `SELECT t.job_id,p.task_id,p.attempt_id,p.id,p.expires_at,p.entries,p.expires_at>statement_timestamp()
 FROM artifact_publications p JOIN tasks t ON t.id=p.task_id AND t.attempt_id=p.attempt_id
 WHERE t.id=$1 AND ($2='' OR t.job_id=nullif($2,'')::uuid) AND t.state IN ('completed','failed','cancelled')
 AND p.expires_at IS NOT NULL`, task, job).Scan(&m.Job, &m.Task, &m.Attempt, &id, &m.ExpiresAt, &raw, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return m, "", execution.ErrTaskMissing
	}
	if err != nil {
		return m, "", err
	}
	if !active {
		return m, "", artifact.ErrExpired
	}
	return m, id, json.Unmarshal(raw, &m.Entries)
}

func (s Store) ReserveArtifacts(ctx context.Context, task, attempt string, entries []artifact.Entry, quota int64) (string, error) {
	if len(entries) == 0 || len(entries) > 32 {
		return "", artifact.ErrIntegrity
	}
	var size int64
	ids := make(map[string]bool, len(entries))
	for _, e := range entries {
		if !e.Valid() || ids[e.ID] {
			return "", artifact.ErrIntegrity
		}
		ids[e.ID] = true
		size += e.Size
	}
	if size > 68157440 {
		return "", artifact.ErrQuota
	}
	raw, err := json.Marshal(entries)
	if err != nil {
		return "", err
	}
	id := uuid.NewString()
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		// One quota for the configured PostgreSQL schema and its object prefix.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext(current_schema()), 409239)"); err != nil {
			return err
		}
		var used int64
		if err := tx.QueryRow(ctx, "SELECT coalesce(sum(bytes),0)::bigint FROM artifact_publications WHERE NOT purged AND bytes>0").Scan(&used); err != nil {
			return err
		}
		if size > quota || used > quota-size {
			return artifact.ErrQuota
		}
		tag, err := tx.Exec(ctx, `INSERT INTO artifact_publications(id,task_id,attempt_id,entries,bytes)
 SELECT $1,$2,a.id,$4::jsonb,$5 FROM task_attempts a WHERE a.id=$3 AND a.task_id=$2`, id, task, attempt, raw, size)
		if err == nil && tag.RowsAffected() != 1 {
			return execution.ErrStale
		}
		return err
	})
	return id, err
}

func activateArtifacts(ctx context.Context, tx pgx.Tx, id, task, attempt string, retain time.Duration) error {
	tag, err := tx.Exec(ctx, `UPDATE artifact_publications p SET expires_at=clock_timestamp()+make_interval(secs=>$4)
 WHERE p.id=$1 AND p.task_id=$2 AND p.attempt_id=$3 AND p.expires_at IS NULL AND p.staging_until>clock_timestamp()
 AND NOT EXISTS(SELECT FROM artifact_publications q WHERE q.task_id=$2 AND q.expires_at IS NOT NULL)`, id, task, attempt, retain.Seconds())
	if err == nil && tag.RowsAffected() != 1 {
		return artifact.ErrConcurrent
	}
	return err
}

func (s Store) PublishArtifacts(ctx context.Context, id, task, attempt string, retain time.Duration) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var job string
		err := tx.QueryRow(ctx, `SELECT j.id FROM jobs j JOIN tasks t ON t.job_id=j.id
 WHERE t.id=$1 AND t.attempt_id=$2 AND t.state IN ('completed','failed','cancelled') FOR NO KEY UPDATE OF j`, task, attempt).Scan(&job)
		if err != nil {
			return err
		}
		return activateArtifacts(ctx, tx, id, task, attempt, retain)
	})
}

func (s Store) AbandonArtifacts(ctx context.Context, id string) error {
	_, err := s.Pool.Exec(ctx, "UPDATE artifact_publications SET staging_until=least(staging_until,clock_timestamp()+interval '1 minute') WHERE id=$1 AND expires_at IS NULL", id)
	return err
}

func (s Store) ArtifactLogs(ctx context.Context, task string) ([]byte, error) {
	var raw []byte
	err := s.Pool.QueryRow(ctx, `SELECT coalesce(jsonb_agg(body || jsonb_build_object('seq',seq,'attempt',ordinal,'at',observed_at) ORDER BY seq),'[]'::jsonb)
 FROM execution_events WHERE task_id=$1 AND observed_at>statement_timestamp()-interval '24 hours'`, task).Scan(&raw)
	return raw, err
}

func (s Store) PurgeArtifacts(ctx context.Context, objects artifact.Objects) (bool, error) {
	purged := false
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var id string
		var raw []byte
		var published bool
		err := tx.QueryRow(ctx, `SELECT id,entries,expires_at IS NOT NULL FROM artifact_publications
 WHERE NOT purged AND coalesce(expires_at,staging_until)<=statement_timestamp()
 ORDER BY coalesce(expires_at,staging_until) LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&id, &raw, &published)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var entries []artifact.Entry
		if err = json.Unmarshal(raw, &entries); err != nil {
			return err
		}
		for _, e := range entries {
			key := artifact.Key(id, e.ID)
			if err = objects.AbortUpload(ctx, key); err != nil {
				return err
			}
			if err = objects.Delete(ctx, key); err != nil {
				return err
			}
		}
		query := "DELETE FROM artifact_publications WHERE id=$1"
		if published {
			query = "UPDATE artifact_publications SET bytes=0,purged=true WHERE id=$1"
		}
		_, err = tx.Exec(ctx, query, id)
		purged = err == nil
		return err
	})
	return purged, err
}

func (s Store) MonitorArtifacts(ctx context.Context, objects artifact.Objects) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for ctx.Err() == nil {
		sweep, stop := context.WithTimeout(ctx, 30*time.Second)
		for range 32 {
			purged, err := s.PurgeArtifacts(sweep, objects)
			if err != nil && ctx.Err() == nil {
				slog.Warn("artifact cleanup delayed")
			}
			if err != nil || !purged {
				break
			}
		}
		stop()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

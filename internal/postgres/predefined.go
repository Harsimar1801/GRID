package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"

	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/ingest"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/predefined"
)

func (s Store) SubmitOperation(ctx context.Context, m partition.Manifest, config []byte, policy execution.Policy) (string, error) {
	if len(m.Parts) == 0 || len(m.Parts) > predefined.MaxPartitions || !policy.Valid() {
		return "", workload.ErrInvalid
	}
	batched := false
	for _, part := range m.Parts {
		if len(part.BatchEnds) > 0 {
			batched = true
			break
		}
	}
	var job string
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var replay bool
		var err error
		job, replay, err = reserveSubmission(ctx, tx, policy, struct {
			Manifest partition.Manifest
			Config   []byte
		}{m, config})
		if err != nil || replay {
			return err
		}
		var found string
		err = tx.QueryRow(ctx, "SELECT id FROM datasets WHERE id=$1 AND state='ready' FOR UPDATE", m.DatasetID).Scan(&found)
		if errors.Is(err, pgx.ErrNoRows) {
			return ingest.ErrMissing
		}
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `INSERT INTO jobs(adapter,dataset_id,operation_config,priority,max_attempts,retry_seconds,batch_checkpoints,id,min_cpu,min_ram_mib)
 VALUES($1,$2,$3,$4,coalesce(nullif($5,0),3),coalesce(nullif($6,0),1),$7,$8,$9,$10) RETURNING id`,
			predefined.Name, m.DatasetID, config, policy.Priority, policy.MaxAttempts, policy.RetrySeconds, batched, job, max(10, policy.MinCPU), max(64, policy.MinRAM)).Scan(&job)
		if err != nil {
			return err
		}
		ids := make([]string, len(m.Parts))
		for i, p := range m.Parts {
			ids[i] = p.ID
		}
		if _, err = tx.Exec(ctx, "INSERT INTO result_manifests VALUES ($1,$2)", job, ids); err != nil {
			return err
		}
		batch := &pgx.Batch{}
		for i, p := range m.Parts {
			if p.Size > 256<<20 {
				return workload.ErrInvalid
			}
			body, err := json.Marshal(p)
			if err != nil {
				return err
			}
			batch.Queue(`INSERT INTO tasks(job_id,input_key,input_manifest,input_ordinal,input_bytes)
 VALUES($1,$2,$3::jsonb,$4,$5)`, job, p.ID, body, i, p.Size)
		}
		return tx.SendBatch(ctx, batch).Close()
	})
	return job, err
}

// Run the same artifact checks as download before a receipt becomes immutable.
// At most two bounded envelopes are visited, regardless of job size.
func validateReceipt(ctx context.Context, tx pgx.Tx, job string, raw []byte) error {
	var config []byte
	// Compare the pinned order with the actual task keys while holding the
	// parent lock. This reads metadata only, never all partition payloads.
	var matches bool
	if err := tx.QueryRow(ctx, `SELECT j.operation_config,
 EXISTS (SELECT FROM result_manifests m WHERE m.job_id=j.id
 AND m.partitions=ARRAY(SELECT t.input_key FROM tasks t WHERE t.job_id=j.id ORDER BY t.input_ordinal))
 FROM jobs j WHERE j.id=$1`, job).Scan(&config, &matches); err != nil {
		return err
	}
	if !matches {
		return workload.ErrInvalid
	}
	c, err := predefined.Decode(config)
	if err != nil {
		return err
	}
	return predefined.WriteArtifact(ctx, c, func(visit func(predefined.Result) error) error {
		check := func(b []byte) error {
			result, err := predefined.ParseResult(b)
			if err != nil {
				return err
			}
			return visit(result)
		}
		if c.Format() == "csv" && c.Kind != "csv.aggregate" && c.Kind != "csv.group" {
			var sibling, digest []byte
			err := tx.QueryRow(ctx, `SELECT a.structured_result,r.digest FROM tasks t JOIN task_attempts a ON a.id=t.attempt_id
 LEFT JOIN result_receipts r ON r.attempt_id=a.id
 WHERE t.job_id=$1 AND a.outcome='success' ORDER BY t.input_ordinal LIMIT 1`, job).Scan(&sibling, &digest)
			if err == nil {
				if !verified(sibling, digest) {
					return workload.ErrInvalid
				}
				if err = check(sibling); err != nil {
					return err
				}
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		return check(raw)
	}, io.Discard)
}

func verified(raw, digest []byte) bool {
	sum := sha256.Sum256(raw)
	return len(raw) > 0 && bytes.Equal(sum[:], digest)
}

func (s Store) PartitionResult(ctx context.Context, id string) ([]byte, error) {
	var result, digest []byte
	err := s.Pool.QueryRow(ctx, `SELECT a.structured_result,r.digest FROM tasks t JOIN task_attempts a ON a.id=t.attempt_id
 LEFT JOIN result_receipts r ON r.attempt_id=a.id
 WHERE t.id=$1 AND t.state='completed' AND a.structured_result IS NOT NULL`, id).Scan(&result, &digest)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, execution.ErrTaskMissing
	}
	if err != nil {
		return nil, err
	}
	if !verified(result, digest) {
		return nil, workload.ErrInvalid
	}
	return result, nil
}

func (s Store) OperationResults(ctx context.Context, id string) (predefined.Config, predefined.Stream, error) {
	var cfg predefined.Config
	var raw []byte
	var state execution.State
	var ids []string
	err := s.Pool.QueryRow(ctx, `SELECT operation_config,state,m.partitions FROM jobs j
 LEFT JOIN result_manifests m ON m.job_id=j.id WHERE j.id=$1`, id).Scan(&raw, &state, &ids)
	if errors.Is(err, pgx.ErrNoRows) {
		return cfg, nil, execution.ErrMissing
	}
	if err != nil {
		return cfg, nil, err
	}
	if raw == nil || state != execution.Succeeded {
		return cfg, nil, execution.ErrTerminal
	}
	cfg, err = predefined.Decode(raw)
	if err != nil || len(ids) == 0 || len(ids) > predefined.MaxPartitions {
		return cfg, nil, workload.ErrInvalid
	}
	// Terminal execution rows are immutable. Read all committed outputs in one
	// statement snapshot and release the connection before final merging.
	return cfg, func(visit func(predefined.Result) error) error {
		rows, err := s.Pool.Query(ctx, `SELECT t.input_ordinal,t.input_key,t.input_manifest,a.structured_result,r.digest
 FROM tasks t LEFT JOIN task_attempts a ON a.id=t.attempt_id AND t.state='completed' AND a.outcome='success'
 LEFT JOIN result_receipts r ON r.attempt_id=a.id
 WHERE t.job_id=$1 ORDER BY t.input_ordinal`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		seen := map[string]bool{}
		var first int64
		for rows.Next() {
			var ordinal int
			var key string
			var manifest, body, digest []byte
			if err := rows.Scan(&ordinal, &key, &manifest, &body, &digest); err != nil {
				return err
			}
			var p partition.Part
			if ordinal != len(seen) || ordinal >= len(ids) || ids[ordinal] != key || seen[key] || !verified(body, digest) ||
				json.Unmarshal(manifest, &p) != nil || p.ID != key || p.First != first {
				return workload.ErrInvalid
			}
			result, err := predefined.ParseResult(body)
			if err != nil || result.Kind != cfg.Kind || result.Metrics.RecordsIn != p.Records || result.Metrics.InputBytes != p.Size {
				return workload.ErrInvalid
			}
			if err := visit(result); err != nil {
				return err
			}
			seen[key] = true
			first += p.Records
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(seen) != len(ids) {
			return workload.ErrInvalid
		}
		return nil
	}, nil
}

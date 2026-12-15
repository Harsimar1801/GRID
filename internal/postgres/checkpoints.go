package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/predefined"
)

// Each generation is self-contained. A missing or damaged predecessor
// cannot invalidate a later verified prefix. Database errors must propagate.
func latestProgress(ctx context.Context, tx pgx.Tx, task string, p partition.Part, config []byte) (checkpoint.Snapshot, error) {
	rows, err := tx.Query(ctx, `SELECT attempt_id,version,completed_batches,completed_records,input_offset,manifest,checksum,partial_output,created_at
 FROM batch_checkpoints WHERE task_id=$1 ORDER BY generation DESC LIMIT 3`, task)
	if err != nil {
		return checkpoint.Snapshot{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var attempt string
		var version, n int
		var records, offset int64
		var raw, digest, output []byte
		var published time.Time
		if err := rows.Scan(&attempt, &version, &n, &records, &offset, &raw, &digest, &output, &published); err != nil {
			return checkpoint.Snapshot{}, err
		}
		s, ok := checkpoint.Decode(raw, digest, output)
		if ok && version == s.Version && n == s.Batches && records == s.Records && offset == s.Offset && s.Valid(task, attempt, p, config) {
			s.Published = published
			return s, nil
		}
	}
	return checkpoint.Snapshot{}, rows.Err()
}

// Called inside the claim transaction. Only the pinned byte boundaries and
// cursor travel to the worker. The partial result stays on the controller.
func restoreProgress(ctx context.Context, tx pgx.Tx, l *execution.Lease) error {
	var raw []byte
	if err := tx.QueryRow(ctx, "SELECT input_manifest FROM tasks WHERE id=$1", l.TaskID).Scan(&raw); err != nil {
		return err
	}
	var p partition.Part
	if json.Unmarshal(raw, &p) != nil || p.ID != l.Partition.Input {
		return workload.ErrInvalid
	}
	if len(p.BatchEnds) == 0 {
		return nil
	}
	if !checkpoint.ValidPlan(p) {
		return workload.ErrInvalid
	}
	start := time.Now()
	s, err := latestProgress(ctx, tx, l.TaskID, p, l.Partition.Operation)
	if err != nil {
		return err
	}
	l.BatchPlan = &checkpoint.Plan{Ends: p.BatchEnds, HeaderBytes: p.HeaderBytes, Completed: s.Batches}
	if s.Batches > 0 {
		_, digest := s.Encode()
		_, err = tx.Exec(ctx, `UPDATE task_attempts SET restored_bytes=$2,restored_batches=$3,restore_seconds=$4,checkpoint_digest=$5 WHERE id=$1`, l.AttemptID, s.Offset, s.Batches, time.Since(start).Seconds(), digest)
		return err
	}
	return nil
}

// Record has authenticated and locked the attempt. Verify the pinned prefix
// and recheck its deadline at publication, after merging.
func recordBatch(ctx context.Context, tx pgx.Tx, job, attempt string, config, raw []byte, r checkpoint.Report, closed bool, committed, cursor []byte) error {
	var p partition.Part
	c, err := predefined.Decode(config)
	if err != nil || json.Unmarshal(raw, &p) != nil || !r.Batch.ValidFor(c, p) {
		return workload.ErrInvalid
	}
	b := *r.Batch
	hash := sha256.Sum256(b.Output)
	final := b.Ordinal == len(p.BatchEnds)
	if closed {
		if final && bytes.Equal(committed, hash[:]) {
			return nil
		}
		return execution.ErrStale
	}
	prev, err := latestProgress(ctx, tx, r.TaskID, p, config)
	if err != nil {
		return err
	}
	// Only a new claim may select a fallback. Never merge a running
	// attempt against a different prefix after damage or deletion.
	var expected []byte
	if prev.Batches > 0 {
		_, expected = prev.Encode()
	}
	if !bytes.Equal(cursor, expected) {
		return execution.ErrStale
	}
	if prev.Batches == b.Ordinal && prev.Attempt == attempt && prev.LastBatchSHA256 == hash {
		return nil
	}
	if prev.Batches+1 != b.Ordinal {
		return execution.ErrStale
	}
	output, err := predefined.MergeBatch(ctx, c, prev.Output, b.Output, p.HeaderBytes)
	if err != nil {
		return err
	}
	s, err := checkpoint.NewSnapshot(r.TaskID, attempt, p, config, b, output)
	if err != nil || s.Offset != p.BatchEnds[b.Ordinal-1] || s.Records != min(int64(b.Ordinal)*p.BatchRecords, p.Records) {
		return workload.ErrInvalid
	}
	if final {
		zero := int64(0)
		r.Value, r.Structured, r.FinalBatchDigest = &zero, output, hash[:]
		return resolve(ctx, tx, job, r, false)
	}
	manifest, digest := s.Encode()
	tag, err := tx.Exec(ctx, `INSERT INTO batch_checkpoints(task_id,attempt_id,version,completed_batches,completed_records,input_offset,manifest,partial_output,checksum)
 SELECT id,attempt_id,$3,$4,$5,$6,$7,$8,$9 FROM tasks
 WHERE id=$1 AND attempt_id=$2 AND input_key=$10 AND state='running' AND expires_at>clock_timestamp()`,
		r.TaskID, attempt, s.Version, s.Batches, s.Records, s.Offset, manifest, output, digest, p.ID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return execution.ErrStale
	}
	if _, err = tx.Exec(ctx, `UPDATE task_attempts SET checkpoint_digest=$2 WHERE id=$1`, attempt, digest); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `DELETE FROM batch_checkpoints WHERE generation IN
 (SELECT generation FROM batch_checkpoints WHERE task_id=$1 ORDER BY generation DESC OFFSET 3)`, r.TaskID)
	return err
}

// Cleanup never touches a running or retrying task, even if it has waited
// for a compatible worker longer than the retention period.
func (s Store) PruneCheckpoints(ctx context.Context, retention time.Duration) (int64, error) {
	if retention <= 0 {
		return 0, errors.New("invalid checkpoint retention")
	}
	tag, err := s.Pool.Exec(ctx, `DELETE FROM batch_checkpoints WHERE generation IN (
 SELECT b.generation FROM batch_checkpoints b JOIN tasks t ON t.id=b.task_id
 WHERE t.state IN ('completed','cancelled','failed') AND t.updated_at<=statement_timestamp()-make_interval(secs=>$1)
 ORDER BY b.created_at LIMIT 512 FOR UPDATE OF b SKIP LOCKED)`, retention.Seconds())
	return tag.RowsAffected(), err
}

func (s Store) MonitorCheckpoints(ctx context.Context, retention time.Duration) {
	if retention == 0 {
		retention = 24 * time.Hour
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for ctx.Err() == nil {
		step, cancel := context.WithTimeout(ctx, 5*time.Second)
		n, err := s.PruneCheckpoints(step, retention)
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.Warn("checkpoint cleanup failed")
		} else if n > 0 {
			slog.Info("checkpoints removed", "generations", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s Store) Checkpoint(ctx context.Context, task string) (*checkpoint.Progress, error) {
	var progress *checkpoint.Progress
	err := pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var raw, config []byte
		err := tx.QueryRow(ctx, `SELECT t.input_manifest,j.operation_config FROM tasks t JOIN jobs j ON j.id=t.job_id WHERE t.id=$1`, task).Scan(&raw, &config)
		if errors.Is(err, pgx.ErrNoRows) {
			return execution.ErrTaskMissing
		}
		if err != nil || raw == nil {
			return err
		}
		var p partition.Part
		if err := json.Unmarshal(raw, &p); err != nil {
			return err
		}
		if len(p.BatchEnds) == 0 {
			return nil
		}
		snapshot, err := latestProgress(ctx, tx, task, p, config)
		if err != nil || snapshot.Batches == 0 {
			return err
		}
		_, digest := snapshot.Encode()
		progress = &checkpoint.Progress{Version: snapshot.Version, CompletedBatches: snapshot.Batches, CompletedRecords: snapshot.Records,
			InputOffset: snapshot.Offset, OutputBytes: snapshot.OutputBytes, OutputRecords: snapshot.OutputRecords,
			OutputSHA256: hex.EncodeToString(snapshot.OutputSHA256[:]), Checksum: hex.EncodeToString(digest)}
		return nil
	})
	return progress, err
}

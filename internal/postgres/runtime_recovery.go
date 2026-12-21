package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/workload/buildjob"
	"grid.local/grid/internal/workload/javajob"
	"grid.local/grid/internal/workload/nativejob"
	"grid.local/grid/internal/workload/pythonjob"
	"grid.local/grid/internal/workload/renderjob"
	"grid.local/grid/internal/workload/sciencejob"
	"grid.local/grid/internal/workload/videojob"
)

// These writes run inside Record after checking the full attempt proof.
// Stages describe observed boundaries. Only verified outputs can skip work.
func enterStage(ctx context.Context, tx pgx.Tx, adapter string, r checkpoint.Report) error {
	compiled := nativejob.Supports(adapter) || adapter == javajob.Name
	build := adapter == buildjob.Name
	if !compiled && !build && adapter != pythonjob.Name && adapter != sciencejob.Name && adapter != videojob.Name && adapter != renderjob.Name {
		return execution.ErrStale
	}
	position := 0
	switch r.Stage {
	case "input":
		position = 2
	case "compile":
		if compiled {
			position = 3
		}
	case "build":
		if build {
			position = 3
		}
	case "run":
		if !build {
			position = 4
		}
	case "publish":
		position = 5
	}
	if position == 0 {
		return execution.ErrStale
	}
	var last int
	if err := tx.QueryRow(ctx, "SELECT coalesce(max(position),0) FROM runtime_stages WHERE attempt_id=$1", r.AttemptID).Scan(&last); err != nil {
		return err
	}
	if last == position {
		return nil
	}
	if last > position {
		return execution.ErrStale
	}
	_, err := tx.Exec(ctx, "INSERT INTO runtime_stages(attempt_id,position,stage) VALUES($1,$2,$3)", r.AttemptID, position, r.Stage)
	return err
}

func simulationDigest(task, attempt, approval string, p checkpoint.Simulation) []byte {
	d := sha256.Sum256([]byte(fmt.Sprintf("GRID simulation/%d/%s/%s/%s/%d/%d", p.Version, task, attempt, approval, p.Samples, p.Hits)))
	return d[:]
}

func insertSimulation(ctx context.Context, tx pgx.Tx, task, attempt, approval string, p checkpoint.Simulation, restored bool) error {
	_, err := tx.Exec(ctx, `INSERT INTO simulation_checkpoints(task_id,attempt_id,version,samples,hits,checksum,restored) VALUES($1,$2,$3,$4,$5,$6,$7)`, task, attempt, p.Version, p.Samples, p.Hits, simulationDigest(task, attempt, approval, p), restored)
	return err
}

func saveSimulation(ctx context.Context, tx pgx.Tx, a *sciencejob.Approval, r checkpoint.Report) error {
	if !a.Compatible(*r.Simulation) {
		return execution.ErrStale
	}
	prev, err := simulationCursor(ctx, tx, a, r)
	if err != nil || prev == *r.Simulation {
		return err
	}
	if !a.ValidAdvance(prev, *r.Simulation) {
		return execution.ErrStale
	}
	return insertSimulation(ctx, tx, r.TaskID, r.AttemptID, a.ID(), *r.Simulation, false)
}

func simulationCursor(ctx context.Context, tx pgx.Tx, a *sciencejob.Approval, r checkpoint.Report) (checkpoint.Simulation, error) {
	var prev checkpoint.Simulation
	var digest []byte
	err := tx.QueryRow(ctx, `SELECT version,samples,hits,checksum FROM simulation_checkpoints WHERE attempt_id=$1 ORDER BY samples DESC LIMIT 1`, r.AttemptID).Scan(&prev.Version, &prev.Samples, &prev.Hits, &digest)
	if errors.Is(err, pgx.ErrNoRows) {
		return prev, nil
	}
	if err == nil && (!a.Compatible(prev) || !bytes.Equal(digest, simulationDigest(r.TaskID, r.AttemptID, a.ID(), prev))) {
		return prev, execution.ErrStale
	}
	return prev, err
}

// Pin the latest compatible, intact prefix during claim. Never switch
// generations halfway through a replacement attempt.
func restoreSimulation(ctx context.Context, tx pgx.Tx, l *execution.Lease) error {
	a, err := sciencejob.Parse(l.Partition.Operation)
	if err != nil || a.ID() != l.ProjectSHA256 {
		return execution.ErrStale
	}
	if p := l.ApplicationNode; p != nil {
		if p.Ordinal == p.Sources {
			return nil
		}
		a, err = a.Shard(p.Ordinal)
		if err != nil {
			return execution.ErrStale
		}
	}
	if !a.Checkpointable() {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT c.attempt_id,c.version,c.samples,c.hits,c.checksum
 FROM simulation_checkpoints c JOIN task_attempts a ON a.id=c.attempt_id
 WHERE c.task_id=$1 AND NOT c.restored AND a.outcome IN ('expired','retryable')
 ORDER BY c.samples DESC,a.ordinal DESC`, l.TaskID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p checkpoint.Simulation
		var source string
		var digest []byte
		if err := rows.Scan(&source, &p.Version, &p.Samples, &p.Hits, &digest); err != nil {
			return err
		}
		if !a.Compatible(p) || !bytes.Equal(digest, simulationDigest(l.TaskID, source, a.ID(), p)) {
			continue
		}
		l.Simulation = &p
		break
	}
	rows.Close()
	if err := rows.Err(); err != nil || l.Simulation == nil {
		return err
	}
	if err := insertSimulation(ctx, tx, l.TaskID, l.AttemptID, a.ID(), *l.Simulation, true); err != nil {
		return err
	}
	return recoveryEvent(ctx, tx, l.TaskID, "checkpoint_restored", "monte_carlo_prefix")
}

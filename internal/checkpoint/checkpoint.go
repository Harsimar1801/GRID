// Package checkpoint defines resumable batch snapshots and partition commits.
package checkpoint

import (
	"context"
	"time"

	"grid.local/grid/internal/monitor"
)

type Report struct {
	Stage                      string
	Simulation                 *Simulation
	ArtifactBatch              string
	ArtifactRetention          time.Duration
	Monitor                    *monitor.Update
	VideoPercent               int
	TaskID, LeaseID, AttemptID string
	FencingToken               uint32
	// Whole-partition reports carry a value, including zero. Start, batch
	// and failure reports leave it nil.
	Value            *int64
	Retryable        bool
	FailureClass     string
	Started          bool
	Checkpoint       bool
	Structured       []byte
	Batch            *Batch
	FinalBatchDigest []byte
}

// Simulation is a deterministic Monte Carlo prefix, never process state.
type Simulation struct {
	Version, Samples, Hits uint32
}

type Recorder interface {
	Record(context.Context, Report) error
}

// Package checkpoint defines resumable batch snapshots and partition commits.
package checkpoint

import "context"

type Report struct {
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

type Recorder interface {
	Record(context.Context, Report) error
}

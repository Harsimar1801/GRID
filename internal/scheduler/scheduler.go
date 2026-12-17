// Package scheduler admits worker offers and delegates atomic selection to the queue.
package scheduler

import (
	"context"
	"regexp"

	"grid.local/grid/internal/execution"
)

type Offer struct {
	// Set only by the authenticated controller, never by a worker.
	ReviewID             string
	CheckRetirement      bool
	ProjectSHA256        string
	WorkerID             string
	SessionID            string
	CPU, MemoryMiB       uint32
	DatasetExecution     *bool
	PredefinedOperations bool
	CheckpointVersion    uint32
}

var workerName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)

func ValidID(id string) bool { return workerName.MatchString(id) }

// Each process offers a single execution slot with a bounded Go heap target.
func (o Offer) Valid() bool {
	return ValidID(o.WorkerID) && o.CPU == 1 && o.MemoryMiB >= 64 && o.MemoryMiB <= 4096
}

type Queue interface {
	Acquire(context.Context, Offer, int) (*execution.Lease, error)
}

type Scheduler struct {
	Queue        Queue
	LeaseSeconds int
}

func (s Scheduler) Claim(ctx context.Context, o Offer) (*execution.Lease, error) {
	if !o.Valid() {
		return nil, nil
	}
	return s.Queue.Acquire(ctx, o, s.LeaseSeconds)
}

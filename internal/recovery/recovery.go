// Package recovery reconciles unavailable workers, committed checkpoints
// and expired leases against the authoritative queue.
package recovery

import (
	"context"
	"log/slog"
	"time"
)

type Store interface {
	ObserveRecovery(context.Context) error
	ReapOne(context.Context) (bool, error)
}

func Run(ctx context.Context, s Store, wake func()) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if count := sweep(ctx, s); count > 0 {
			slog.Info("recovery sweep committed", "tasks", count)
			wake()
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Bound stalled database requests independently. Losing an observation
// should never prevent lease reconciliation when the database recovers.
func sweep(ctx context.Context, s Store) int {
	step, cancel := context.WithTimeout(ctx, 5*time.Second)
	err := s.ObserveRecovery(step)
	cancel()
	if err != nil && ctx.Err() == nil {
		slog.Warn("recovery observation failed")
	}
	count := 0
	for count < 64 && ctx.Err() == nil {
		step, cancel := context.WithTimeout(ctx, 5*time.Second)
		changed, err := s.ReapOne(step)
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.Error("recovery sweep failed")
		}
		if err != nil || !changed {
			break
		}
		count++
	}
	return count
}

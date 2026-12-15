package controller

import (
	"context"
	"github.com/google/uuid"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/scheduler"
	"testing"
	"time"
)

type hintQueue struct {
	calls int
	hints *Changes
	ready bool
}

func (q *hintQueue) Acquire(ctx context.Context, o scheduler.Offer, _ int) (*execution.Lease, error) {
	q.calls++
	if q.calls == 1 {
		if q.hints != nil {
			q.hints.Publish()
			q.hints.Publish()
		}
		return nil, nil
	}
	if q.ready {
		return &execution.Lease{TaskID: "database-choice"}, nil
	}
	return nil, nil
}
func TestClaimHintRechecksQueue(t *testing.T) {
	req := &pb.ClaimRequest{WorkerId: "poller", SessionId: uuid.NewString(), CpuSlots: 1, MemoryMib: 64, SupportsFencing: true}
	for _, ready := range []bool{false, true} {
		q := &hintQueue{hints: &Changes{}, ready: ready}
		s := Server{ReadyHints: q.hints, Scheduler: scheduler.Scheduler{Queue: q, LeaseSeconds: 60}}
		got, err := s.Claim(t.Context(), req)
		if err != nil || q.calls != 2 || ready != (got.Assignment != nil) || s.waiting.Load() != 0 {
			t.Fatal(got, err, q.calls)
		}
	}
	q := &hintQueue{ready: true}
	s := Server{ReadyHints: &Changes{}, Scheduler: scheduler.Scheduler{Queue: q, LeaseSeconds: 60}}
	before := time.Now()
	empty, err := s.Claim(t.Context(), req)
	if err != nil || empty.Assignment != nil || time.Since(before) > 3*time.Second {
		t.Fatal("lost hint blocked poll", err)
	}
	got, err := s.Claim(t.Context(), req)
	if err != nil || got.GetAssignment().GetTaskId() != "database-choice" {
		t.Fatal(got, err)
	}
}

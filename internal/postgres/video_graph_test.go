package postgres

import (
	"errors"
	"strings"
	"testing"

	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/workload/videojob"
)

func TestVideoGraphPlanAndReplay(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	p := &videojob.Approval{Placement: runtimeprofile.Placement{AdditionalWorkers: []string{"backup"}}, Worker: "owner", Input: strings.Repeat("a", 64),
		Image: "sha256:" + strings.Repeat("b", 64), Version: "5.1.9", CPU: 100, RAM: 512, Seconds: 30, Distributed: true,
		Operation: videojob.Operation{Kind: videojob.Resize, Width: 160, Height: 90}}
	policy := execution.Policy{IdempotencyKey: "stable-media-choice"}
	job, err := s.SubmitVideoGraph(ctx, p, policy, 200000, 2, "auto")
	if err != nil {
		t.Fatal(err)
	}
	// A replay returns the recorded graph even if capacity has changed.
	replay, err := s.SubmitVideoGraph(ctx, p, policy, 200000, 1, "auto")
	if err != nil || job != replay {
		t.Fatal(replay, err)
	}
	if _, err := s.SubmitVideoGraph(ctx, p, policy, 200000, 2, "parallel"); !errors.Is(err, execution.ErrIdempotency) {
		t.Fatal(err)
	}
	tasks, err := s.Tasks(ctx, job)
	if err != nil || len(tasks) != 3 {
		t.Fatal(tasks, err)
	}
	if _, _, err = s.VideoDependency(ctx, job, tasks[2].ID, 0); !errors.Is(err, execution.ErrStale) {
		t.Fatal("unleased dependency", err)
	}
	if _, err = s.Pool.Exec(ctx, `UPDATE tasks SET state='leased',attempts=1,
  worker_id='worker',lease_id=gen_random_uuid(),attempt_id=gen_random_uuid(),expires_at=now()+interval '1 minute' WHERE id=$1`, tasks[2].ID); err == nil || !strings.Contains(err.Error(), "invalid graph transition") {
		t.Fatal("early assembly bypass", err)
	}
	if _, err = s.Application(ctx, job); err != nil {
		t.Fatal("queued graph progress", err)
	}
}

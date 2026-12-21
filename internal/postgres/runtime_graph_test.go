package postgres

import (
	"errors"
	"strings"
	"testing"

	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/workload/renderjob"
)

func TestRenderGraphDependenciesAndReplay(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	approval := &renderjob.Approval{
		Placement: runtimeprofile.Placement{AdditionalWorkers: []string{"backup"}},
		Worker:    "owner", Image: "sha256:" + strings.Repeat("b", 64), Version: "3.4.1",
		Scene: renderjob.Scene, Frames: 4, Batch: 2, Width: 48, Height: 48,
		Samples: 1, CPU: 100, RAM: 1024, Seconds: 50,
	}
	policy := execution.Policy{IdempotencyKey: "render-replay"}
	job, err := s.SubmitRender(ctx, approval, policy, true)
	if err != nil {
		t.Fatal(err)
	}
	if replay, err := s.SubmitRender(ctx, approval, policy, true); err != nil || replay != job {
		t.Fatal(replay, err)
	}
	if _, err := s.SubmitRender(ctx, approval, policy, false); !errors.Is(err, execution.ErrIdempotency) {
		t.Fatal("single and split workloads reused an idempotency key", err)
	}
	tasks, err := s.Tasks(ctx, job)
	if err != nil || len(tasks) != 3 {
		t.Fatal(tasks, err)
	}
	if _, err := s.RuntimeDependency(ctx, job, tasks[2].ID, 0); !errors.Is(err, execution.ErrStale) {
		t.Fatal("unleased dependency read", err)
	}
	if _, err := s.Pool.Exec(ctx, `UPDATE tasks SET state='leased',attempts=1,
 worker_id='worker',lease_id=gen_random_uuid(),attempt_id=gen_random_uuid(),expires_at=now()+interval '1 minute' WHERE id=$1`, tasks[2].ID); err == nil || !strings.Contains(err.Error(), "invalid graph transition") {
		t.Fatal("archive task leased before its predecessors committed", err)
	}
	if _, err := s.Application(ctx, job); err != nil {
		t.Fatal("cannot inspect pending graph", err)
	}
}

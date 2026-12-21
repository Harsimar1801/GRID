package postgres

import (
	"errors"
	"strings"
	"testing"

	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/nativejob"
	"grid.local/grid/internal/workload/pythonjob"
)

func TestPhase66MigrationAndAdmission(t *testing.T) {
	s := beforeMigration(t, "037")
	ctx := t.Context()
	owner := runtimeprofile.Placement{Architecture: "amd64", AdditionalWorkers: []string{"backup"}}
	old := &nativejob.Approval{Placement: owner, Adapter: nativejob.C, Worker: "owner",
		Package: strings.Repeat("a", 64), Compiler: runtimeprofile.GCC, Image: "sha256:" + strings.Repeat("b", 64),
		Version: "12.2.0", Standard: "c17", Flags: []string{}, CPU: 100, RAM: 512, BuildSeconds: 30, Units: []string{"left.c", "main.c"}}
	id, err := s.SubmitNativeGraph(ctx, old, execution.Policy{})
	if err != nil {
		t.Fatal(err)
	}
	if err = Migrate(ctx, s.Pool); err != nil {
		t.Fatal(err)
	}
	if err = Migrate(ctx, s.Pool); err != nil {
		t.Fatal(err)
	}
	if tasks, err := s.Tasks(ctx, id); err != nil || len(tasks) != 3 {
		t.Fatal(tasks, err)
	}
	a := &pythonjob.Approval{Placement: owner, Worker: "owner", Package: old.Package, Image: old.Image, Version: "3.13.0",
		Args: []string{}, CPU: 100, RAM: 256, Seconds: 25, Parallel: &projectbundle.Parallel{Aggregation: "sum", Tasks: []projectbundle.Task{
			{ID: "left", Attempts: 1}, {ID: "right", Attempts: 2}, {ID: "combine", Needs: []string{"left", "right"}, Attempts: 1},
		}}}
	if _, err = s.SubmitParallelProject(ctx, pythonjob.Name, a.Bytes(), execution.Policy{MaxAttempts: 2}); !errors.Is(err, workload.ErrInvalid) {
		t.Fatal("accepted retries without side effect policy", err)
	}
	policy := execution.Policy{MaxAttempts: 2, SideEffectFree: true, IdempotencyKey: "approved-plan"}
	id, err = s.SubmitParallelProject(ctx, pythonjob.Name, a.Bytes(), policy)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.SubmitParallelProject(ctx, pythonjob.Name, a.Bytes(), policy)
	if err != nil || id != again {
		t.Fatal(again, err)
	}
	tasks, err := s.Tasks(ctx, id)
	if err != nil || len(tasks) != 4 {
		t.Fatal(tasks, err)
	}
	if _, err = s.RuntimeDependency(ctx, id, tasks[2].ID, 0); !errors.Is(err, execution.ErrStale) {
		t.Fatal("unleased child could read dependency", err)
	}
	if _, err = s.Pool.Exec(ctx, `UPDATE tasks SET state='leased',attempts=1,worker_id='worker',
 lease_id=gen_random_uuid(),attempt_id=gen_random_uuid(),expires_at=now()+interval '1 minute' WHERE id=$1`, tasks[2].ID); err == nil {
		t.Fatal("early dependent task lease")
	}
}

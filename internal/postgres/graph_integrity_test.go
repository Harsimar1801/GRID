package postgres

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/pythonjob"
)

func TestPhase67IsolatedGraphReceipts(t *testing.T) {
	ctx := t.Context()
	s := database(t)
	a := &pythonjob.Approval{Worker: "owner", Package: strings.Repeat("a", 64), Image: recoveryBuild().Image, Version: "3.13.0", CPU: 50, RAM: 256, Seconds: 25, Args: []string{}, Parallel: &projectbundle.Parallel{Aggregation: "sum", Tasks: []projectbundle.Task{{ID: "left", Attempts: 1}, {ID: "right", Attempts: 1}, {ID: "last", Needs: []string{"left"}, Attempts: 1}}}}
	submit := func() string {
		job, err := s.SubmitParallelProject(ctx, pythonjob.Name, a.Bytes(), execution.Policy{})
		if err != nil {
			t.Fatal(err)
		}
		return job
	}
	first, other := submit(), submit()
	outsider := runtimeOffer(t, s, "outsider", a.ID())
	reportFixture(t, s, outsider, "python", a.Image, a.Version, false)
	if l, e := s.Acquire(ctx, outsider, 60); e != nil || l != nil {
		t.Fatal("unauthorized claim", e)
	}
	o := runtimeOffer(t, s, "owner", a.ID())
	reportFixture(t, s, o, "python", a.Image, a.Version, false)
	zero := int64(0)
	raw, _ := json.Marshal(pythonjob.Result{Adapter: pythonjob.Name, Stdout: []byte("5"), Stderr: []byte{}, Artifacts: []pythonjob.Artifact{}})
	for range 3 {
		r := startRuntime(t, s, o, 60)
		var i int
		if err := s.Pool.QueryRow(ctx, "SELECT input_ordinal FROM tasks WHERE id=$1 AND job_id=$2", r.TaskID, first).Scan(&i); err != nil {
			t.Fatal(err)
		}
		if i == 2 {
			if _, err := s.RuntimeDependency(ctx, first, r.TaskID, 0); err != nil {
				t.Fatal(err)
			}
			for _, probe := range []struct {
				job   string
				index int
			}{{first, 1}, {first, -1}, {other, 0}} {
				if _, err := s.RuntimeDependency(ctx, probe.job, r.TaskID, probe.index); !errors.Is(err, execution.ErrStale) {
					t.Fatal("undeclared edge", err)
				}
			}
		}
		r.Structured, r.Value = raw, &zero
		if err := s.Record(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	r := startRuntime(t, s, o, 60)
	task, e := s.Task(ctx, r.TaskID)
	var d scheduler.Decision
	if e != nil || json.Unmarshal(task.SchedulingDecision, &d) != nil || d.Runtime == nil || d.Runtime.Edges != 2 || d.Runtime.Samples != 0 || d.InputBytes != 28 {
		t.Fatal("incorrect sink pricing", e, d)
	}
	r.Value = &zero
	r.Structured = []byte(`{"aggregation":"sum","sum":11}`)
	if err := s.Record(ctx, r); !errors.Is(err, workload.ErrInvalid) {
		t.Fatal("wrong sum accepted", err)
	}
	r.Structured = []byte(`{"aggregation":"sum","sum":10}`)
	for range 2 {
		if err := s.Record(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.RuntimeDependency(ctx, first, r.TaskID, 1); !errors.Is(err, execution.ErrStale) {
		t.Fatal("read after commit", err)
	}
	if _, err := s.Application(ctx, first); err != nil {
		t.Fatal(err)
	}
	execFixture(t, s, "UPDATE result_receipts SET digest=sha256('damaged'::bytea) WHERE attempt_id IN (SELECT attempt_id FROM tasks WHERE input_ordinal=0)")
	if _, err := s.Application(ctx, first); !errors.Is(err, workload.ErrInvalid) {
		t.Fatal("corrupt predecessor ignored", err)
	}
}

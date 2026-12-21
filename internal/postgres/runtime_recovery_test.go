package postgres

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/buildjob"
	"grid.local/grid/internal/workload/nativejob"
	"grid.local/grid/internal/workload/sciencejob"
)

func recoveryBuild() *buildjob.Approval {
	return &buildjob.Approval{Placement: runtimeprofile.Placement{AdditionalWorkers: []string{"replacement"}}, Worker: "original", Package: strings.Repeat("b", 64), Image: "sha256:" + strings.Repeat("a", 64), Profile: "node", CPU: 50, RAM: 512, Seconds: 20, Version: "18"}
}

func TestRuntimeRecoveryUpgrade(t *testing.T) {
	ctx := t.Context()
	s := beforeMigration(t, "030")
	// Write a legacy specification at admission, before any transitions.
	a := recoveryBuild()
	var job string
	if e := s.Pool.QueryRow(ctx, `INSERT INTO jobs(adapter,operation_config,project_sha256,min_cpu,min_ram_mib,workload_spec)
 VALUES('grid.build.v1',$1,$2,$3,$4,'{"retry":{"max_attempts":3},"recovery":{"mode":"partition-retry"}}') RETURNING id`, a.Bytes(), a.ID(), a.CPU, a.RAM).Scan(&job); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Pool.Exec(ctx, "INSERT INTO tasks(job_id,input_key,input_bytes) VALUES($1,$2,0)", job, a.Package); e != nil {
		t.Fatal(e)
	}
	r := legacyBuildAttempt(t, s, job, a)
	if _, e := s.Pool.Exec(ctx, `UPDATE tasks SET state='retrying',worker_id=NULL,lease_id=NULL,expires_at=NULL,retry_at=clock_timestamp();
	UPDATE task_attempts SET outcome='retryable',ended_at=clock_timestamp()`); e != nil {
		t.Fatal(e)
	}
	for range 2 {
		if e := Migrate(ctx, s.Pool); e != nil {
			t.Fatal(e)
		}
	}
	check(t, s, job, execution.Failed, 0)
	task, e := s.Task(ctx, r.TaskID)
	if e != nil || task.State != execution.Failed || task.MaxAttempts != 1 {
		t.Fatal(task, e)
	}
	events, e := s.RecoveryEvents(ctx, job, 0)
	if e != nil || len(events) != 1 || events[0].Reason != "retry_not_authorized" {
		t.Fatal(events, e)
	}
}

// Construct the original pre-033 rows, under the historical constraints.
// Today's registration and placement queries require a migrated database.
func legacyBuildAttempt(t *testing.T, s Store, job string, a *buildjob.Approval) checkpoint.Report {
	t.Helper()
	ctx := t.Context()
	o := scheduler.Offer{WorkerID: a.Worker, CPU: 1, MemoryMiB: 512, PredefinedOperations: true, ProjectSHA256: a.ID()}
	if err := s.Pool.QueryRow(ctx, `INSERT INTO workers(id,cluster_id,cpu_slots,memory_mib,predefined_operations,project_sha256,last_poll_at)
 SELECT $1,id,1,512,true,$2,clock_timestamp() FROM cluster WHERE singleton RETURNING session_id`, o.WorkerID, o.ProjectSHA256).Scan(&o.SessionID); err != nil {
		t.Fatal(err)
	}
	reportFixture(t, s, o, a.Profile, a.Image, a.Version, false)
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "UPDATE jobs SET state='running' WHERE id=$1", job); err != nil {
		t.Fatal(err)
	}
	r := checkpoint.Report{}
	err = tx.QueryRow(ctx, `WITH leased AS (
 UPDATE tasks SET state='leased',worker_id=$2,attempts=1,attempt_id=gen_random_uuid(),
 lease_id=gen_random_uuid(),expires_at=clock_timestamp()+interval '60 seconds'
 WHERE job_id=$1 AND state='pending' RETURNING *)
 INSERT INTO task_attempts(id,task_id,ordinal,worker_id,lease_id,expires_at,owner_session)
 SELECT attempt_id,id,attempts,worker_id,lease_id,expires_at,$3 FROM leased
 RETURNING task_id,id,lease_id,ordinal`, job, o.WorkerID, o.SessionID).Scan(&r.TaskID, &r.AttemptID, &r.LeaseID, &r.FencingToken)
	if err != nil {
		t.Fatal(err)
	}
	// Complete the historical start under the same schema as the lease.
	if _, err = tx.Exec(ctx, "UPDATE tasks SET state='running' WHERE id=$1", r.TaskID); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, "UPDATE task_attempts SET started_at=clock_timestamp() WHERE id=$1", r.AttemptID); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return r
}

func runtimeOffer(t *testing.T, s Store, id, approval string) scheduler.Offer {
	t.Helper()
	o := scheduler.Offer{WorkerID: id, CPU: 1, MemoryMiB: 512, PredefinedOperations: true, ProjectSHA256: approval}
	var err error
	o.SessionID, _, err = s.Register(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func startRuntime(t *testing.T, s Store, o scheduler.Offer, seconds int) checkpoint.Report {
	t.Helper()
	l, e := s.Acquire(t.Context(), o, seconds)
	if e != nil || l == nil {
		t.Fatal("no lease", e)
	}
	r := checkpoint.Report{TaskID: l.TaskID, AttemptID: l.AttemptID, LeaseID: l.ID, FencingToken: l.FencingToken, Started: true}
	if err := s.Record(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	r.Started = false
	return r
}

func TestRuntimeRecoveryPolicy(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	a := recoveryBuild()
	if _, e := s.SubmitBuild(ctx, a, execution.Policy{MaxAttempts: 2}); !errors.Is(e, workload.ErrInvalid) {
		t.Fatal("implicit replay", e)
	}
	for _, expiry := range []bool{false, true} {
		job, e := s.SubmitBuild(ctx, a, execution.Policy{})
		if e != nil {
			t.Fatal(e)
		}
		spec, e := s.WorkloadSpecification(ctx, job)
		if e != nil || spec.Retry.MaxAttempts != 1 || spec.Recovery.Class != workload.NonRestartable {
			t.Fatal(spec.Recovery, e)
		}
		o := runtimeOffer(t, s, a.Worker, a.ID())
		reportFixture(t, s, o, a.Profile, a.Image, a.Version, false)
		if expiry {
			l, e := s.Acquire(ctx, o, -1)
			if e != nil || l == nil || l.RetryAvailable {
				t.Fatal("unsafe assignment", e)
			}
			if ok, e := s.ReapOne(ctx); e != nil || !ok {
				t.Fatal(e)
			}
		} else {
			r := startRuntime(t, s, o, 60)
			if _, e := s.Pool.Exec(ctx, `UPDATE tasks SET state='retrying',retry_at=clock_timestamp(),
 worker_id=NULL,lease_id=NULL,expires_at=NULL WHERE id=$1`, r.TaskID); e == nil || !strings.Contains(e.Error(), "runtime retry not authorized") {
				t.Fatal("unguarded retry", e)
			}
			r.Retryable, r.FailureClass = true, "transfer"
			for range 2 {
				if e := s.Record(ctx, r); e != nil {
					t.Fatal(e)
				}
			}
		}
		check(t, s, job, execution.Failed, 0)
	}
}

func TestRuntimeRecoveryInterruptedBuild(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	a := recoveryBuild()
	policy := execution.Policy{IdempotencyKey: "restart-build", SideEffectFree: true, MaxAttempts: 2}
	job, e := s.SubmitBuild(ctx, a, policy)
	if e != nil {
		t.Fatal(e)
	}
	spec, e := s.WorkloadSpecification(ctx, job)
	if e != nil || spec.Recovery.Class != workload.StageResumable || !spec.Retry.SideEffectFree {
		t.Fatal(spec.Recovery, e)
	}
	o := runtimeOffer(t, s, a.Worker, a.ID())
	reportFixture(t, s, o, a.Profile, a.Image, a.Version, false)
	r := startRuntime(t, s, o, 2)
	for _, stage := range []string{"input", "build", "build"} {
		r.Stage = stage
		if e := s.Record(ctx, r); e != nil {
			t.Fatal(e)
		}
	}
	for _, stage := range []string{"input", "compile", "run"} {
		r.Stage = stage
		if e := s.Record(ctx, r); !errors.Is(e, execution.ErrStale) {
			t.Fatal(stage, e)
		}
	}
	if e := s.Unregister(ctx, o.WorkerID, o.SessionID); e != nil {
		t.Fatal(e)
	}
	if ok, e := s.ReapOne(ctx); e != nil || ok {
		t.Fatal("lease stolen", e)
	}
	s.Pool.Reset()
	time.Sleep(2100 * time.Millisecond)
	if ok, e := s.ReapOne(ctx); e != nil || !ok {
		t.Fatal("lease not reaped", e)
	}
	waitRetry(t, s, r.TaskID)
	next := runtimeOffer(t, s, "replacement", a.ID())
	reportFixture(t, s, next, a.Profile, a.Image, "17", false)
	if l, e := s.Acquire(ctx, next, 60); l != nil || e != nil {
		t.Fatal("wrong version", e)
	}
	reportFixture(t, s, next, a.Profile, a.Image, a.Version, true)
	b := startRuntime(t, s, next, 60)
	if b.TaskID != r.TaskID || b.FencingToken != 2 || b.AttemptID == r.AttemptID {
		t.Fatal("wrong attempt")
	}
	exit, zero := 0, int64(0)
	data := []byte("build output")
	out := buildjob.Result{Adapter: buildjob.Name, Profile: a.Profile, Approval: a.ID(), Build: nativejob.StageResult{Exit: &exit, Stdout: []byte{}, Stderr: []byte{}}, Artifact: &nativejob.Artifact{Name: "grid.js", Data: data, SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}}
	b.Checkpoint, b.Value = true, &zero
	data[0] ^= 1
	b.Structured, _ = json.Marshal(out)
	if e := s.Record(ctx, b); !errors.Is(e, execution.ErrStale) {
		t.Fatal("corrupt build checkpoint", e)
	}
	data[0] ^= 1
	b.Structured, _ = json.Marshal(out)
	r.Stage, r.Checkpoint, r.Structured, r.Value = "", true, b.Structured, &zero
	if e := s.Record(ctx, r); !errors.Is(e, execution.ErrStale) {
		t.Fatal("late build", e)
	}
	for range 2 {
		if e := s.Record(ctx, b); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := s.PartitionResult(ctx, b.TaskID); !errors.Is(e, execution.ErrTaskMissing) {
		t.Fatal("premature publication", e)
	}
	s.Pool.Reset()
	if ok, e := s.ReapOne(ctx); e != nil || !ok {
		t.Fatal("promotion", e)
	}
	if ok, e := s.ReapOne(ctx); e != nil || ok {
		t.Fatal("duplicate promotion", e)
	}
	if id, e := s.SubmitBuild(ctx, a, policy); e != nil || id != job {
		t.Fatal("duplicate submission", e)
	}
	policy.MaxAttempts = 3
	if _, e := s.SubmitBuild(ctx, a, policy); !errors.Is(e, execution.ErrIdempotency) {
		t.Fatal("widened policy", e)
	}
	got, e := s.PartitionResult(ctx, b.TaskID)
	if e != nil || string(got) != string(b.Structured) {
		t.Fatal("commit", e)
	}
	task, e := s.Task(ctx, b.TaskID)
	if e != nil || task.State != execution.Completed || strings.Count(string(task.RuntimeStages), `"build"`) != 1 || !strings.Contains(string(task.RuntimeStages), `"committed"`) {
		t.Fatal("stage journal", e, string(task.RuntimeStages))
	}
}

func TestRuntimeRecoverySimulationFallback(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	seed := uint32(42)
	a := &sciencejob.Approval{Placement: recoveryBuild().Placement, Worker: "original", Image: recoveryBuild().Image, Version: "2.3.5+scipy1.16.3", CPU: 50, RAM: 512, Seconds: 30, Operation: sciencejob.Operation{MonteCarlo: &sciencejob.MonteCarlo{Samples: 1572865, Seed: &seed}}}
	job, e := s.SubmitScientific(ctx, a, execution.Policy{MaxAttempts: 2, SideEffectFree: true})
	if e != nil {
		t.Fatal(e)
	}
	spec, e := s.WorkloadSpecification(ctx, job)
	if e != nil || spec.Recovery.Class != workload.ApplicationCheckpointable {
		t.Fatal(spec.Recovery, e)
	}
	o := runtimeOffer(t, s, a.Worker, a.ID())
	reportFixture(t, s, o, "scientific", a.Image, a.Version, false)
	r := startRuntime(t, s, o, 60)
	first := checkpoint.Simulation{Version: 1, Samples: 524288, Hits: 411618}
	second := checkpoint.Simulation{Version: 1, Samples: 1048576, Hits: 823388}
	for _, bad := range []checkpoint.Simulation{second, {Version: 2, Samples: first.Samples, Hits: first.Hits}, {Version: 1, Samples: first.Samples, Hits: 1}} {
		r.Simulation = &bad
		if e := s.Record(ctx, r); !errors.Is(e, execution.ErrStale) {
			t.Fatal("invalid checkpoint", e)
		}
	}
	for _, p := range []checkpoint.Simulation{first, first, second} {
		r.Simulation = &p
		if e := s.Record(ctx, r); e != nil {
			t.Fatal(e)
		}
	}
	r.Simulation = nil
	r.Retryable = true
	if e := s.Record(ctx, r); e != nil {
		t.Fatal(e)
	}
	// Inject storage damage in this disposable schema only.
	if _, e = s.Pool.Exec(ctx, `ALTER TABLE simulation_checkpoints DISABLE TRIGGER simulation_guard;
 UPDATE simulation_checkpoints SET hits=1 WHERE samples=1048576;
 ALTER TABLE simulation_checkpoints ENABLE TRIGGER simulation_guard`); e != nil {
		t.Fatal(e)
	}
	s.Pool.Reset()
	waitRetry(t, s, r.TaskID)
	o = runtimeOffer(t, s, "replacement", a.ID())
	reportFixture(t, s, o, "scientific", a.Image, a.Version, false)
	l, e := s.Acquire(ctx, o, 60)
	if e != nil || l == nil || l.Simulation == nil || *l.Simulation != first {
		t.Fatal("fallback", e)
	}
	r.Retryable = false
	r.Simulation = &second
	if e := s.Record(ctx, r); !errors.Is(e, execution.ErrStale) {
		t.Fatal("late checkpoint", e)
	}
	r = checkpoint.Report{TaskID: l.TaskID, AttemptID: l.AttemptID, LeaseID: l.ID, FencingToken: l.FencingToken, Started: true}
	if e := s.Record(ctx, r); e != nil {
		t.Fatal(e)
	}
	r.Started = false
	r.Simulation = &second
	if e := s.Record(ctx, r); e != nil {
		t.Fatal(e)
	}
	r.Simulation = &checkpoint.Simulation{Version: 1, Samples: 1572864, Hits: 1235396}
	if e := s.Record(ctx, r); e != nil {
		t.Fatal(e)
	}
	zero := int64(0)
	r.Value = &zero
	r.Simulation = nil
	for _, hits := range []float64{1235396, 1235397} {
		r.Structured, _ = json.Marshal(sciencejob.Result{Approval: a.ID(), Adapter: sciencejob.Name, Operation: "monte_carlo", Values: []float64{4 * hits / 1572865, hits}})
		e := s.Record(ctx, r)
		if hits == 1235396 && !errors.Is(e, execution.ErrStale) || hits == 1235397 && e != nil {
			t.Fatal("tail verification", hits, e)
		}
	}
}

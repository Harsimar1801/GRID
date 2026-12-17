package postgres

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/workload/buildjob"
)

func reportFixture(t *testing.T, s Store, o scheduler.Offer, k runtimeprofile.Kind, image, version string, warm bool) {
	t.Helper()
	cap := runtimeprofile.Capability{Profile: runtimeprofile.Profile{Kind: k, ImageID: image}, Architecture: "amd64", Version: version, Status: runtimeprofile.Ready, Size: 1024, ReadyApproval: o.ProjectSHA256, BuildCached: warm}
	if k != runtimeprofile.Scientific && k != runtimeprofile.FFmpeg {
		cap.ProjectBytes = 8192
	}
	snapshot := runtimeprofile.Snapshot{Profiles: []runtimeprofile.Capability{cap}, Used: 1024, Limit: 2048}
	if !snapshot.Valid() {
		t.Fatal("invalid inventory")
	}
	b, _ := json.Marshal(snapshot)
	if err := s.SaveRuntimeCapabilities(t.Context(), o.WorkerID, o.SessionID, b); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveTelemetry(t.Context(), o.WorkerID, o.SessionID, []byte(`{"cpu_architecture":"amd64","storage_available_bytes":"1073741824","logical_cores":4,"ram_available_bytes":"1073741824","limits":{"cpu_slots":1,"memory_mib":512,"concurrent_tasks":1}}`)); err != nil {
		t.Fatal(err)
	}
}

func TestRuntimeBlockedApprovalDoesNotStarveDatasets(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	q := AdaptiveQueue{s, scheduler.Defaults()}
	a := &buildjob.Approval{Worker: "cold", Package: strings.Repeat("b", 64), Image: "sha256:" + strings.Repeat("a", 64), Profile: "node", CPU: 50, RAM: 512, Seconds: 20, Version: "18"}
	o := scheduler.Offer{WorkerID: a.Worker, CPU: 1, MemoryMiB: 512, PredefinedOperations: true, ProjectSHA256: a.ID()}
	var err error
	o.SessionID, _, err = s.Register(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	reportFixture(t, s, o, a.Profile, a.Image, "17", true)
	// More jobs than the bounded search window, all with an unavailable runtime.
	for range 9 {
		if _, err := s.SubmitBuild(ctx, a, execution.Policy{Priority: 1}); err != nil {
			t.Fatal(err)
		}
	}
	job := submit(t, s, "datasets/ready")
	l, err := q.Acquire(ctx, o, 60)
	if err != nil || l == nil || l.ProjectSHA256 != "" || l.Partition.Input != "datasets/ready" || len(l.Partition.Operation) != 0 {
		t.Fatal("expected an ordinary dataset lease", l, err)
	}
	task, err := s.Task(ctx, l.TaskID)
	if err != nil || task.JobID != job {
		t.Fatal(task, err)
	}
	var decision scheduler.Decision
	if err = json.Unmarshal(task.SchedulingDecision, &decision); err != nil || decision.Runtime != nil || decision.Worker != o.WorkerID {
		t.Fatal("unexpected dataset decision", decision, err)
	}
}

func TestRuntimeConcurrentPlacement(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	p := scheduler.Defaults()
	p.PollWindow = time.Minute
	q := AdaptiveQueue{s, p}
	a := &buildjob.Approval{Placement: runtimeprofile.Placement{AdditionalWorkers: []string{"warm"}}, Worker: "cold", Package: strings.Repeat("b", 64), Image: "sha256:" + strings.Repeat("a", 64), Profile: "node", CPU: 50, RAM: 512, Seconds: 20, Version: "18"}
	register := func(id string) scheduler.Offer {
		o := scheduler.Offer{WorkerID: id, CPU: 1, MemoryMiB: 512, PredefinedOperations: true, ProjectSHA256: a.ID()}
		var err error
		o.SessionID, _, err = s.Register(ctx, o)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	cold, warm, other := register("cold"), register("warm"), register("other")
	for _, o := range []scheduler.Offer{cold, warm, other} {
		reportFixture(t, s, o, a.Profile, a.Image, a.Version, o.WorkerID != "cold")
		if l, e := q.Acquire(ctx, o, 60); l != nil || e != nil {
			t.Fatal(l, e)
		}
	}
	job, err := s.SubmitBuild(ctx, a, execution.Policy{})
	if err != nil {
		t.Fatal(err)
	}
	if l, e := q.Acquire(ctx, cold, 60); l != nil || e != nil {
		t.Fatal("cold displaced warm", l, e)
	}
	var preferred string
	if err = s.Pool.QueryRow(ctx, "SELECT r.worker_id FROM pending_routes r JOIN tasks t ON t.id=r.task_id WHERE job_id=$1", job).Scan(&preferred); err != nil || preferred != "warm" {
		t.Fatal(preferred, err)
	}
	var wg sync.WaitGroup
	wins := make(chan string, 12)
	start := make(chan struct{})
	for i := range 12 {
		o := []scheduler.Offer{cold, warm, other}[i%3]
		wg.Go(func() {
			<-start
			l, e := q.Acquire(ctx, o, 60)
			if e != nil {
				t.Error(e)
			} else if l != nil {
				wins <- o.WorkerID
			}
		})
	}
	close(start)
	wg.Wait()
	// SKIP LOCKED can give every preferred poll an empty reply while a
	// competing transaction owns the parent. The next uncontended poll must
	// win exactly when no concurrent poll succeeded.
	next, e := q.Acquire(ctx, warm, 60)
	if e != nil || (next != nil) != (len(wins) == 0) {
		t.Fatal("unexpected follow-up claim", len(wins), next, e)
	}
	if next != nil {
		wins <- warm.WorkerID
	}
	close(wins)
	if len(wins) != 1 || <-wins != "warm" {
		t.Fatal("conflicting or incompatible lease", len(wins))
	}
	tasks, err := s.Tasks(ctx, job)
	if err != nil || len(tasks) != 1 {
		t.Fatal(err)
	}
	var d scheduler.Decision
	if err = json.Unmarshal(tasks[0].SchedulingDecision, &d); err != nil || d.Runtime == nil || !d.Runtime.BuildCached || d.Scored != 2 || d.Runtime.Rejected["authorization"] != 1 {
		t.Fatal("missing decision", d, err)
	}
	// Replacement registrations cannot inherit locality, even for the same ID.
	cold = register("cold")
	if _, err = s.SubmitBuild(ctx, a, execution.Policy{}); err != nil {
		t.Fatal(err)
	}
	empty := func() {
		t.Helper()
		if l, e := q.Acquire(ctx, cold, 60); l != nil || e != nil {
			t.Fatal("unexpected lease", l, e)
		}
	}
	empty()
	reportFixture(t, s, cold, a.Profile, a.Image, "17", false)
	empty()
	reportFixture(t, s, cold, a.Profile, a.Image, a.Version, false)
	if _, err = s.Pool.Exec(ctx, "UPDATE workers SET runtime_observed_at=clock_timestamp()-interval '4 minutes' WHERE id='cold'"); err != nil {
		t.Fatal(err)
	}
	empty()
	reportFixture(t, s, cold, a.Profile, a.Image, a.Version, false)
	if l, e := q.Acquire(ctx, cold, 60); l == nil || e != nil {
		t.Fatal("healthy poller unable to claim", e)
	}
}

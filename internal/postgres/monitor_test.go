package postgres

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/monitor"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/workload/buildjob"
)

func beforeMigration(t *testing.T, version string) Store {
	t.Helper()
	ctx := t.Context()
	db := emptySchema(t)
	files, err := scripts.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, "CREATE TABLE grid_migrations(name text PRIMARY KEY,checksum text NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	for _, entry := range files {
		name := entry.Name()
		if name >= version {
			break
		}
		body, err := scripts.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(ctx, string(body)); err != nil {
			t.Fatal(name, err)
		}
		if _, err = db.Exec(ctx, "INSERT INTO grid_migrations VALUES($1,$2)", name, fmt.Sprintf("%x", sha256.Sum256(body))); err != nil {
			t.Fatal(err)
		}
	}
	return Store{db}
}

func TestMonitorExistingJobUpgrade(t *testing.T) {
	ctx := t.Context()
	s := beforeMigration(t, "028")
	db := s.Pool
	var err error
	a := recoveryBuild()
	// Seed a build under the historical schema. Modern submission also
	// persists the graph fields added in migration 034.
	var job string
	e := db.QueryRow(ctx, `INSERT INTO jobs(adapter,operation_config,project_sha256,min_cpu,min_ram_mib,max_attempts)
 VALUES('grid.build.v1',$1,$2,$3,$4,1) RETURNING id`, a.Bytes(), a.ID(), a.CPU, a.RAM).Scan(&job)
	if e == nil {
		_, e = db.Exec(ctx, "INSERT INTO tasks(job_id,input_key,input_bytes) VALUES($1,$2,0)", job, a.Package)
	}
	if e != nil {
		t.Fatal(e)
	}
	proof := legacyBuildAttempt(t, s, job, a)
	for range 2 {
		if err = Migrate(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	db.Reset()
	page, e := s.ExecutionPage(ctx, job, proof.TaskID, 0)
	if e != nil || page.Head != 1 || len(page.Rows) != 1 || page.State != "running" {
		t.Fatal("expected single state snapshot", e, page)
	}
	proof.Monitor = &monitor.Update{Sequence: 1, Samples: []monitor.Sample{{Kind: "stdout", Stage: "build", Text: "after upgrade"}}}
	if err = s.Record(ctx, proof); err != nil {
		t.Fatal(err)
	}
	db.Reset()
	page, e = s.ExecutionPage(ctx, job, proof.TaskID, 1)
	if e != nil || page.Head != 2 || len(page.Rows) != 1 || !strings.Contains(string(page.Rows[0]), "after upgrade") {
		t.Fatal("lost history", e, page)
	}
}

func runningBuild(t *testing.T, s Store) (string, checkpoint.Report) {
	t.Helper()
	ctx := t.Context()
	a := &buildjob.Approval{Worker: "local", Package: strings.Repeat("b", 64), Image: "sha256:" + strings.Repeat("a", 64), Profile: "node", CPU: 50, RAM: 512, Seconds: 20, Version: "18"}
	id, e := s.SubmitBuild(ctx, a, execution.Policy{})
	if e != nil {
		t.Fatal(e)
	}
	o := scheduler.Offer{WorkerID: a.Worker, CPU: 1, MemoryMiB: 512, PredefinedOperations: true, ProjectSHA256: a.ID()}
	o.SessionID, _, e = s.Register(ctx, o)
	if e != nil {
		t.Fatal(e)
	}
	reportFixture(t, s, o, a.Profile, a.Image, a.Version, false)
	l, e := s.Acquire(ctx, o, 60)
	if e != nil || l == nil {
		t.Fatal("claim", e)
	}
	r := checkpoint.Report{TaskID: l.TaskID, AttemptID: l.AttemptID, LeaseID: l.ID, FencingToken: l.FencingToken, Started: true}
	if e = s.Record(ctx, r); e != nil {
		t.Fatal(e)
	}
	r.Started = false
	return id, r
}

func TestExecutionStreamConcurrency(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	id, r := runningBuild(t, s)
	r.Monitor = &monitor.Update{Sequence: 1, Samples: []monitor.Sample{{Kind: "stdout", Stage: "build", Text: "token=example"}}}
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			if e := s.Record(ctx, r); e != nil {
				t.Error(e)
			}
		})
	}
	wg.Wait()
	p, e := s.ExecutionPage(ctx, id, r.TaskID, 0)
	if e != nil || p.Head != 4 || len(p.Rows) != 4 || !strings.Contains(string(p.Rows[3]), "[redacted]") || strings.Contains(string(p.Rows[3]), "example") {
		t.Fatal("bad replay", p.Head, e)
	}
	if _, e = s.ExecutionPage(ctx, uuid.NewString(), r.TaskID, 0); !errors.Is(e, execution.ErrTaskMissing) {
		t.Fatal(e)
	}
	stale := func() {
		t.Helper()
		if e := s.Record(ctx, r); !errors.Is(e, execution.ErrStale) {
			t.Fatal("expected rejection", e)
		}
	}
	r.Monitor.Samples[0].Text = "different"
	stale()
	r.Monitor.Sequence = 3
	stale()
	r.Monitor.Sequence = 2
	r.FencingToken++
	stale()
	r.FencingToken--
	r.Monitor.Samples[0].Kind = "state"
	stale()
	r.Monitor.Samples[0].Kind = "stderr"
	for range 8 {
		wg.Go(func() {
			e := s.Record(ctx, r)
			if e != nil && !errors.Is(e, execution.ErrStale) {
				t.Error(e)
			}
		})
	}
	if e = s.Cancel(ctx, id); e != nil {
		t.Fatal(e)
	}
	wg.Wait()
	stale()
	p, e = s.ExecutionPage(ctx, id, r.TaskID, 4)
	if e != nil || p.State != "cancelled" || len(p.Rows) < 1 || len(p.Rows) > 2 || !strings.Contains(string(p.Rows[len(p.Rows)-1]), "cancelled") {
		t.Fatal(p, e)
	}
}

func TestExecutionStreamRetentionAndFailure(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	id, r := runningBuild(t, s)
	u := &monitor.Update{}
	for range monitor.MaxSamples {
		u.Samples = append(u.Samples, monitor.Sample{Kind: "stdout", Stage: "build", Text: "line"})
	}
	r.Monitor = u
	for i := 1; i <= 33; i++ {
		u.Sequence = uint32(i)
		if err := s.Record(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	r.Monitor = nil
	r.FailureClass = "invalid_input"
	if err := s.Record(ctx, r); err != nil {
		t.Fatal(err)
	}
	p, e := s.ExecutionPage(ctx, id, r.TaskID, 0)
	var first struct{ Seq int64 }
	if e != nil || len(p.Rows) != monitor.PageSize || json.Unmarshal(p.Rows[0], &first) != nil || first.Seq != p.Head-255 {
		t.Fatal("retention", e, first, p.Head)
	}
	p, e = s.ExecutionPage(ctx, id, r.TaskID, p.Head-2)
	if e != nil || p.State != "failed" || len(p.Rows) != 2 || !strings.Contains(string(p.Rows[1]), "invalid_input") {
		t.Fatal("failure", e)
	}
	if _, e = s.Pool.Exec(ctx, "UPDATE execution_events SET observed_at=now()-interval '25 hours'"); e != nil {
		t.Fatal(e)
	}
	page, e := s.ExecutionPage(ctx, id, r.TaskID, 0)
	if e != nil || len(page.Rows) != 0 || page.Head != p.Head {
		t.Fatal("expired history", e)
	}
	if e = s.trimExecution(ctx); e != nil {
		t.Fatal(e)
	}
	var n int
	if e = s.Pool.QueryRow(ctx, "SELECT count(*) FROM execution_events").Scan(&n); e != nil || n != 0 {
		t.Fatal(n, e)
	}
}

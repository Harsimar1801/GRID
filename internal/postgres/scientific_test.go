package postgres

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/workload/sciencejob"
)

func TestScientificUpgradeAndCommit(t *testing.T) {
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
		if name >= "027" {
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
	if _, err = db.Exec(ctx, `INSERT INTO jobs(adapter,operation_config,project_sha256) VALUES ('grid.video.v1','{}',repeat('a',64))`); err != nil {
		t.Fatal(err)
	}
	if err = Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	s := Store{db}
	a := &sciencejob.Approval{Worker: "scientific-owner", Image: "sha256:" + strings.Repeat("a", 64), Version: "2.3.5+scipy1.16.3", CPU: 50, RAM: 512, Seconds: 30, Operation: sciencejob.Operation{Integrate: &sciencejob.Integrate{Function: "square", Bounds: []float64{0, 3}}}}
	policy := execution.Policy{IdempotencyKey: "scientific-test"}
	job, err := s.SubmitScientific(ctx, a, policy)
	if err != nil {
		t.Fatal(err)
	}
	if same, err := s.SubmitScientific(ctx, a, policy); err != nil || same != job {
		t.Fatal("submission replay", err)
	}
	offer := scheduler.Offer{WorkerID: a.Worker, CPU: 1, MemoryMiB: 512, PredefinedOperations: true}
	offer.SessionID, _, err = s.Register(ctx, offer)
	if err != nil {
		t.Fatal(err)
	}
	if l, err := s.Acquire(ctx, offer, 60); err != nil || l != nil {
		t.Fatal("unauthorized claim", err)
	}
	offer.ProjectSHA256 = a.ID()
	reportFixture(t, s, offer, "scientific", a.Image, a.Version, false)
	l, err := s.Acquire(ctx, offer, 60)
	if err != nil || l == nil {
		t.Fatal("claim", err)
	}
	proof := checkpoint.Report{TaskID: l.TaskID, LeaseID: l.ID, AttemptID: l.AttemptID, FencingToken: l.FencingToken}
	report := func(r checkpoint.Report, wantErr error) {
		t.Helper()
		if err := s.Record(ctx, r); !errors.Is(err, wantErr) {
			t.Fatalf("got %v, want %v", err, wantErr)
		}
	}

	zero := int64(0)
	commit := proof
	commit.Value = &zero
	result := sciencejob.Result{Adapter: sciencejob.Name, Approval: a.ID(), Operation: "integrate", Values: []float64{9}}
	commit.Structured, _ = json.Marshal(result)
	report(commit, execution.ErrStale)
	start := proof
	start.Started = true
	report(start, nil)
	bad := commit
	bad.FencingToken++
	report(bad, execution.ErrStale)
	bad = commit
	bad.Checkpoint = true
	report(bad, execution.ErrStale)
	bad = commit
	result.Values[0] = 8
	bad.Structured, _ = json.Marshal(result)
	report(bad, execution.ErrStale)
	report(commit, nil)
	report(commit, nil)
	report(bad, execution.ErrStale)
	db.Reset()
	got, err := s.PartitionResult(ctx, l.TaskID)
	if err != nil || string(got) != string(commit.Structured) {
		t.Fatal("receipt", err)
	}
	spec, err := s.WorkloadSpecification(ctx, job)
	if err != nil || spec.Runtime.ProjectSHA256 != a.ID() || spec.Resources.MinCPUPercent != a.CPU || spec.Resources.MinRAMMiB != a.RAM || len(spec.Inputs) != 1 || spec.Inputs[0].Ref != a.ID() {
		t.Fatal("specification", err)
	}
}

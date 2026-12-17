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
	"grid.local/grid/internal/workload/buildjob"
	"grid.local/grid/internal/workload/nativejob"
)

func TestBuildUpgradeAndFencing(t *testing.T) {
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
		if name >= "025" {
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
	if _, err = db.Exec(ctx, `INSERT INTO jobs(adapter,operation_config,project_sha256) VALUES ('grid.java.v1','{}',repeat('a',64))`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = Migrate(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	s := Store{db}
	a := &buildjob.Approval{Worker: "build", Package: strings.Repeat("b", 64), Image: "sha256:" + strings.Repeat("a", 64), Profile: "node", CPU: 50, RAM: 512, Seconds: 20, Version: "18"}
	policy := execution.Policy{IdempotencyKey: "build-test"}
	id, err := s.SubmitBuild(ctx, a, policy)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := s.SubmitBuild(ctx, a, policy); err != nil || again != id {
		t.Fatal("replay", err)
	}
	offer := scheduler.Offer{WorkerID: a.Worker, CPU: 1, MemoryMiB: 512, PredefinedOperations: true}
	offer.SessionID, _, err = s.Register(ctx, offer)
	if err != nil {
		t.Fatal(err)
	}
	if l, err := s.Acquire(ctx, offer, 60); err != nil || l != nil {
		t.Fatal("unapproved lease", err)
	}
	offer.ProjectSHA256 = a.ID()
	reportFixture(t, s, offer, a.Profile, a.Image, a.Version, false)
	l, err := s.Acquire(ctx, offer, 60)
	if err != nil || l == nil {
		t.Fatal("claim", err)
	}
	proof := checkpoint.Report{TaskID: l.TaskID, AttemptID: l.AttemptID, FencingToken: l.FencingToken, LeaseID: l.ID, Started: true}
	if err = s.Record(ctx, proof); err != nil {
		t.Fatal(err)
	}
	zero := int64(0)
	exit := 1
	result := buildjob.Result{Adapter: buildjob.Name, Profile: a.Profile, Approval: strings.Repeat("a", 64), Build: nativejob.StageResult{Exit: &exit, Stdout: []byte{}, Stderr: []byte("compile diagnostic")}}
	proof.Started = false
	proof.Value = &zero
	proof.Structured, _ = json.Marshal(result)
	if err = s.Record(ctx, proof); !errors.Is(err, execution.ErrStale) {
		t.Fatal("mismatched approval", err)
	}
	result.Approval = a.ID()
	proof.Structured, _ = json.Marshal(result)
	proof.Checkpoint = true
	if err = s.Record(ctx, proof); !errors.Is(err, execution.ErrStale) {
		t.Fatal("unexpected checkpoint", err)
	}
	proof.Checkpoint = false
	for range 2 {
		if err = s.Record(ctx, proof); err != nil {
			t.Fatal("receipt or replay", err)
		}
	}
	proof.FencingToken++
	if err = s.Record(ctx, proof); !errors.Is(err, execution.ErrStale) {
		t.Fatal("wrong fence", err)
	}
}

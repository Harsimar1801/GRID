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
	"grid.local/grid/internal/workload/videojob"
)

func TestVideoUpgradeProgressAndCommit(t *testing.T) {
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
		if name >= "026" {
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
	if _, err = db.Exec(ctx, `INSERT INTO jobs(adapter,operation_config,project_sha256) VALUES ('grid.build.v1','{}',repeat('a',64))`); err != nil {
		t.Fatal(err)
	}
	if err = Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	s := Store{db}
	a := &videojob.Approval{Worker: "video-owner", Input: strings.Repeat("b", 64), Image: "sha256:" + strings.Repeat("c", 64), Version: "5.1", CPU: 100, RAM: 512, Seconds: 20, Operation: videojob.Operation{Kind: videojob.Resize, Width: 160, Height: 90}}
	policy := execution.Policy{IdempotencyKey: "video-test"}
	job, err := s.SubmitVideo(ctx, a, policy, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if same, err := s.SubmitVideo(ctx, a, policy, 1024); err != nil || same != job {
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
	reportFixture(t, s, offer, "ffmpeg", a.Image, a.Version, false)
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
	progress := proof
	progress.VideoPercent = 25
	report(progress, execution.ErrStale)
	started := proof
	started.Started = true
	report(started, nil)
	report(progress, nil)
	progress.VideoPercent = 9
	report(progress, nil)
	progress.VideoPercent = 100
	report(progress, execution.ErrStale)
	task, err := s.Task(ctx, l.TaskID)
	if err != nil || task.VideoPercent == nil || *task.VideoPercent != 25 {
		t.Fatal(task.VideoPercent, err)
	}
	bad := progress
	bad.FencingToken++
	bad.VideoPercent = 99
	report(bad, execution.ErrStale)
	result := videojob.Result{Adapter: videojob.Name, Approval: strings.Repeat("0", 64), Operation: a.Operation, Name: a.Operation.Filename(), SHA256: strings.Repeat("d", 64), Size: 1234, DurationMS: 1000, Width: 160, Height: 90, Frames: 12}
	zero := int64(0)
	commit := proof
	commit.Value = &zero
	commit.Structured, _ = json.Marshal(result)
	report(commit, execution.ErrStale)
	result.Approval = a.ID()
	commit.Structured, _ = json.Marshal(result)
	commit.Checkpoint = true
	report(commit, execution.ErrStale)
	commit.Checkpoint = false
	report(commit, nil)
	report(commit, nil)
	progress.VideoPercent = 60
	report(progress, execution.ErrStale)
	db.Reset()
	page, e := s.ExecutionPage(ctx, job, l.TaskID, 0)
	if e != nil || page.State != "completed" {
		t.Fatal("missing video history", e)
	}
	var seen []int
	for _, raw := range page.Rows {
		var x struct {
			Kind    string
			Percent int
		}
		if json.Unmarshal(raw, &x) != nil {
			t.Fatal("invalid event")
		}
		if x.Kind == "progress" {
			seen = append(seen, x.Percent)
		}
	}
	if len(seen) != 1 || seen[0] != 25 {
		t.Fatal("stale or repeated progress", seen)
	}
	task, err = s.Task(ctx, l.TaskID)
	if err != nil || task.VideoPercent == nil || *task.VideoPercent != 100 || task.State != execution.Completed {
		t.Fatal(task, err)
	}
}

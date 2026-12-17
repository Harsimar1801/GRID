package postgres

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/project"
)

// Store receives offers after the controller has authenticated the caller.
// A retry still needs the same digest even with fresh database connections.
func TestProjectRetryAndSubmissionIdentity(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	var id string
	if err := s.Pool.QueryRow(ctx, "INSERT INTO datasets(id,name,format,state) VALUES(gen_random_uuid(),'values','csv','ready') RETURNING id").Scan(&id); err != nil {
		t.Fatal(err)
	}
	m := partition.Manifest{DatasetID: id, Format: "csv", Parts: []partition.Part{{ID: "p", Size: 9, Records: 1}}}
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	approval := func(pin string) *project.Package {
		t.Helper()
		raw, _ := json.Marshal(project.Manifest{Runtime: project.Runtime, Image: "sha256:" + strings.Repeat(pin, 64), Column: "amount", Workers: []string{"cpu1", "cpu2"}})
		data, err := project.Sign(raw, key.Seed())
		if err != nil {
			t.Fatal(err)
		}
		p, err := project.Verify(data, hex.EncodeToString(pub))
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b := approval("a"), approval("b")
	policy := execution.Policy{IdempotencyKey: "signed"}
	job, err := s.SubmitProject(ctx, m, a, policy)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := s.SubmitProject(ctx, m, a, policy); err != nil || again != job {
		t.Fatal("replay", err)
	}
	if _, err := s.SubmitProject(ctx, m, b, policy); !errors.Is(err, execution.ErrIdempotency) {
		t.Fatal("changed dependency", err)
	}
	if _, err := s.SubmitOperation(ctx, m, a.Operation(), policy); !errors.Is(err, execution.ErrIdempotency) {
		t.Fatal("downgraded submission", err)
	}
	first := registered(t, s, "cpu1")
	first.PredefinedOperations = true
	first.ProjectSHA256 = a.ID()
	lease, err := s.Acquire(ctx, first, -1)
	if err != nil || lease == nil {
		t.Fatal("initial claim", err)
	}
	s.Pool.Reset()
	if ok, err := s.ReapOne(ctx); err != nil || !ok {
		t.Fatal("reap", err)
	}
	waitRetry(t, s, lease.TaskID)
	replacement := registered(t, s, "cpu2")
	replacement.PredefinedOperations = true
	for _, digest := range []string{"", b.ID()} {
		replacement.ProjectSHA256 = digest
		if l, err := s.Acquire(ctx, replacement, 60); err != nil || l != nil {
			t.Fatal("incompatible retry", err)
		}
	}
	replacement.ProjectSHA256 = a.ID()
	next, err := s.Acquire(ctx, replacement, 60)
	if err != nil || next == nil || next.ProjectSHA256 != a.ID() || next.TaskID != lease.TaskID || next.FencingToken != lease.FencingToken+1 || !next.Redistributed {
		t.Fatal("replacement", err)
	}
	if err = s.Record(ctx, success(lease)); !errors.Is(err, execution.ErrStale) {
		t.Fatal("late report", err)
	}
}

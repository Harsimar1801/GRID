package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"grid.local/grid/internal/application"
	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/predefined"
)

func graphFixture(t *testing.T, s Store, n int) string { return graphBudget(t, s, n, 1) }

func graphBudget(t *testing.T, s Store, n int, budget int32) string {
	t.Helper()
	ctx := t.Context()
	m := partition.Manifest{Format: "csv", Options: partition.Options{Header: true}, Records: int64(n)}
	if err := s.Pool.QueryRow(ctx, "INSERT INTO datasets VALUES(gen_random_uuid(),'numbers','csv','ready',now()) RETURNING id").Scan(&m.DatasetID); err != nil {
		t.Fatal(err)
	}
	for i := range n {
		m.Parts = append(m.Parts, partition.Part{ID: fmt.Sprintf("%064x", i+1), First: int64(i), Records: 1, Size: 8})
	}
	policy := execution.Policy{IdempotencyKey: "graph", MaxAttempts: 2}
	request := application.Request{Kind: application.SumKind, JoinAttempts: budget}
	job, err := s.SubmitApplication(ctx, m, request, policy)
	if err != nil {
		t.Fatal(err)
	}
	if id, err := s.SubmitApplication(ctx, m, request, policy); err != nil || id != job {
		t.Fatal("replay", err)
	}
	request.JoinAttempts = 3 - budget
	if _, err = s.SubmitApplication(ctx, m, request, policy); !errors.Is(err, execution.ErrIdempotency) {
		t.Fatal("policy conflict", err)
	}
	return job
}

func graphOffer(t *testing.T, s Store, name string) scheduler.Offer {
	o := registered(t, s, name)
	o.PredefinedOperations = true
	o.CheckpointVersion = checkpoint.Version
	return o
}
func graphClaim(t *testing.T, s Store, o scheduler.Offer) *execution.Lease {
	t.Helper()
	l, err := s.Acquire(t.Context(), o, 60)
	if err != nil || l == nil {
		t.Fatal(o.WorkerID, err)
	}
	return l
}

func graphOutput(t *testing.T, s Store, l *execution.Lease, data string) checkpoint.Report {
	t.Helper()
	ctx := t.Context()
	r := success(l)
	r.Value = nil
	r.Started = true
	if err := s.Record(ctx, r); err != nil {
		t.Fatal(err)
	}
	raw, err := predefined.Run(ctx, (application.Sum{}).Operation(), strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	var zero int64
	r.Started = false
	r.Structured = raw
	r.Value = &zero
	return r
}

func TestGraphOrderRecovery(t *testing.T) {
	ctx := t.Context()
	s := database(t)
	job := graphFixture(t, s, 2)
	if l, e := s.Acquire(ctx, registered(t, s, "legacy"), 60); e != nil || l != nil {
		t.Fatal("incompatible", e)
	}
	a, b, c := graphOffer(t, s, "first"), graphOffer(t, s, "second"), graphOffer(t, s, "third")
	x := graphClaim(t, s, a)
	y := graphClaim(t, s, b)
	if x.TaskID == y.TaskID {
		t.Fatal("overlapping claims")
	}
	wait := func() {
		t.Helper()
		if l, err := s.Acquire(ctx, c, 60); err != nil || l != nil {
			t.Fatal("premature join", err)
		}
	}
	wait()
	r := graphOutput(t, s, x, "value\n2\n")
	for range 2 {
		if err := s.Record(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	wait()
	old := graphOutput(t, s, y, "value\n5\n")
	fail := old
	fail.Structured = nil
	fail.Value = nil
	fail.Retryable = true
	if err := s.Record(ctx, fail); err != nil {
		t.Fatal(err)
	}
	wait()
	s.Pool.Reset()
	time.Sleep(1100 * time.Millisecond)
	retry := graphClaim(t, s, c)
	if retry.TaskID != y.TaskID || retry.FencingToken != 2 || retry.RetryAvailable {
		t.Fatal("retry fence")
	}
	if err := s.Record(ctx, old); !errors.Is(err, execution.ErrStale) {
		t.Fatal("stale", err)
	}
	if err := s.Record(ctx, graphOutput(t, s, retry, "value\n5\n")); err != nil {
		t.Fatal(err)
	}
	join := graphClaim(t, s, a)
	if join.RetryAvailable {
		t.Fatal("widened join budget")
	}
	out := graphOutput(t, s, join, "value\n2\n5\n")
	bad := out
	bad.Structured, _ = predefined.Run(ctx, (application.Sum{}).Operation(), strings.NewReader("value\n2\n6\n"))
	if err := s.Record(ctx, bad); !errors.Is(err, workload.ErrInvalid) {
		t.Fatal("wrong sum", err)
	}
	if err := s.Record(ctx, out); err != nil {
		t.Fatal(err)
	}
	if j, err := s.Inspect(ctx, job); err != nil || j.State != execution.Succeeded || j.Completed != 3 || j.Lines != 0 {
		t.Fatal(j, err)
	}
	view, err := s.Application(ctx, job)
	var result struct{ Sum string }
	if err != nil || json.Unmarshal(view, &result) != nil || result.Sum != "7" {
		t.Fatal("sink", err)
	}
	_, stream, err := s.OperationResults(ctx, job)
	var count int
	if err != nil || stream(func(r predefined.Result) error { count++; return nil }) != nil || count != 2 {
		t.Fatal("counted joins", count, err)
	}
	execFixture(t, s, "UPDATE result_receipts SET digest=sha256('bad'::bytea) WHERE attempt_id IN (SELECT attempt_id FROM tasks WHERE input_ordinal=0)")
	if _, err = s.Application(ctx, job); !errors.Is(err, workload.ErrInvalid) {
		t.Fatal("ignored lost source integrity", err)
	}
}

func TestGraphCancellation(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	job := graphFixture(t, s, 4)
	tasks, err := s.Tasks(ctx, job)
	if err != nil || len(tasks) != 7 {
		t.Fatal(err)
	}
	if err = s.CancelTask(ctx, tasks[0].ID); err != nil {
		t.Fatal(err)
	}
	tasks, err = s.Tasks(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	for i, node := range tasks {
		if (node.State == execution.Cancelled) != (i == 0 || i == 4 || i == 6) {
			t.Fatal(i, node.State)
		}
	}
	if err = s.Cancel(ctx, job); err != nil {
		t.Fatal(err)
	}
	check(t, s, job, execution.Cancelled, 0)
}

func TestGraphDamagedReceipt(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	job := graphFixture(t, s, 2)
	o := graphOffer(t, s, "first")
	for range 2 {
		if err := s.Record(ctx, graphOutput(t, s, graphClaim(t, s, o), "value\n1\n")); err != nil {
			t.Fatal(err)
		}
	}
	execFixture(t, s, "UPDATE result_receipts SET digest=sha256('damaged'::bytea)")
	if l, err := s.Acquire(ctx, o, 60); l != nil || err != nil {
		t.Fatal("accepted corrupt dependency", err)
	}
	if j, e := s.Inspect(ctx, job); e != nil || j.State != execution.Failed || j.Completed != 2 {
		t.Fatal(j, e)
	}
	submit(t, s, "datasets/next")
	graphClaim(t, s, o)
}

func TestGraphConcurrentJoinAndExhaustion(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	job := graphFixture(t, s, 2)
	a, b := graphOffer(t, s, "one"), graphOffer(t, s, "two")
	for range 2 {
		if err := s.Record(ctx, graphOutput(t, s, graphClaim(t, s, a), "value\n4\n")); err != nil {
			t.Fatal(err)
		}
	}
	type outcome struct {
		l   *execution.Lease
		err error
	}
	ch := make(chan outcome, 2)
	for _, o := range []scheduler.Offer{a, b} {
		go func() { l, e := s.Acquire(ctx, o, 60); ch <- outcome{l, e} }()
	}
	var join *execution.Lease
	for range 2 {
		got := <-ch
		if got.err != nil {
			t.Fatal(got.err)
		}
		if got.l != nil {
			if join != nil {
				t.Fatal("duplicate lease")
			}
			join = got.l
		}
	}
	if join == nil || join.RetryAvailable {
		t.Fatal("missing join or excess budget")
	}
	r := success(join)
	r.Value = nil
	r.Retryable = true
	if err := s.Record(ctx, r); err != nil {
		t.Fatal(err)
	}
	if j, err := s.Inspect(ctx, job); err != nil || j.State != execution.Failed || j.Completed != 2 {
		t.Fatal(j, err)
	}
	if _, _, e := s.OperationResults(ctx, job); !errors.Is(e, execution.ErrTerminal) {
		t.Fatal("partial result", e)
	}
}

func TestGraphJoinLeaseLoss(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	job := graphBudget(t, s, 2, 2)
	a, b := graphOffer(t, s, "orig"), graphOffer(t, s, "replacement")
	for range 2 {
		if err := s.Record(ctx, graphOutput(t, s, graphClaim(t, s, a), "value\n4\n")); err != nil {
			t.Fatal(err)
		}
	}
	l, err := s.Acquire(ctx, a, 1)
	if err != nil || l == nil || !l.RetryAvailable {
		t.Fatal(err)
	}
	late := graphOutput(t, s, l, "value\n4\n4\n")
	read := func() string {
		t.Helper()
		var blob string
		if err := s.Pool.QueryRow(ctx, "SELECT input_manifest::text FROM tasks WHERE id=$1", l.TaskID).Scan(&blob); err != nil {
			t.Fatal(err)
		}
		return blob
	}
	first := read()
	time.Sleep(1100 * time.Millisecond)
	s.Pool.Reset()
	if changed, err := s.ReapOne(ctx); err != nil || !changed {
		t.Fatal("expiry", err)
	}
	time.Sleep(1100 * time.Millisecond)
	replacement := graphClaim(t, s, b)
	if replacement.TaskID != l.TaskID || replacement.FencingToken != 2 || read() != first {
		t.Fatal("join replay changed")
	}
	if err := s.Record(ctx, graphOutput(t, s, replacement, "value\n4\n4\n")); err != nil {
		t.Fatal(err)
	}
	if err := s.Record(ctx, late); !errors.Is(err, execution.ErrStale) {
		t.Fatal("expired worker", err)
	}
	if j, err := s.Inspect(ctx, job); err != nil || j.State != execution.Succeeded || j.Completed != 3 {
		t.Fatal(j, err)
	}
}

func TestGraphUpgrade(t *testing.T) {
	s := beforeMigration(t, "034")
	id := submit(t, s, "datasets/old")
	ctx := context.Background()
	if err := Migrate(ctx, s.Pool); err != nil {
		t.Fatal(err)
	}
	s.Pool.Reset()
	l := claim(t, s, "worker", 60)
	if err := s.Record(ctx, success(l)); err != nil {
		t.Fatal(err)
	}
	check(t, s, id, execution.Succeeded, 1)
	graphFixture(t, s, 2)
}

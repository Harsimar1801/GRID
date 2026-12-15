package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/controller"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/workload/predefined"
)

func history(t *testing.T, s Store, job string, want ...string) []execution.RecoveryEvent {
	t.Helper()
	events, err := s.RecoveryEvents(t.Context(), job, 0)
	if err != nil || len(events) != len(want) {
		t.Fatalf("expected %v, got %+v (%v)", want, events, err)
	}
	for i, e := range events {
		if e.Event != want[i] || e.JobID != job || e.WorkerID == "" || e.AttemptID == "" || e.TaskID == "" || e.ObservedAt.IsZero() {
			t.Fatalf("unexpected event %+v", e)
		}
	}
	return events
}

func TestRecoveryMultipleFailures(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	job := submit(t, s, "datasets/done", "datasets/saved", "datasets/lost1", "datasets/lost2", "datasets/lost3")
	done := claim(t, s, "done", 60)
	if err := s.Record(ctx, success(done)); err != nil {
		t.Fatal(err)
	}
	saved := claim(t, s, "saved", 60)
	r := success(saved)
	r.Checkpoint = true
	if err := s.Record(ctx, r); err != nil {
		t.Fatal(err)
	}
	// Both successful workers also disconnect. Their recent polls must not
	// compete with live workers and neither result may be recomputed.
	silence(t, s, "done", 90)
	silence(t, s, "saved", 90)
	lost := map[string]*execution.Lease{}
	for i := range 3 {
		name := fmt.Sprintf("lost%d", i)
		lease := claim(t, s, name, -1)
		silence(t, s, name, 90)
		lost[lease.TaskID] = lease
	}
	// Concurrent controllers and late reports on one parent.
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			for range 4 {
				if _, err := s.ReapOne(ctx); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	for _, lease := range lost {
		wg.Go(func() {
			if err := s.Record(ctx, success(lease)); !errors.Is(err, execution.ErrStale) {
				t.Error("accepted stale success", err)
			}
		})
	}
	wg.Wait()
	// SKIP LOCKED may defer every sweep while the last stale RPC holds the job.
	// Simulate the next controller tick after contention has cleared.
	for range 5 {
		changed, err := s.ReapOne(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !changed {
			break
		}
	}
	check(t, s, job, execution.Running, 2)
	events, err := s.RecoveryEvents(ctx, job, 0)
	if err != nil || len(events) != 4 {
		t.Fatal("missing events", events, err)
	}
	for _, e := range events {
		if e.Event == "checkpoint_restored" && e.TaskID == saved.TaskID {
			continue
		}
		if e.Event != "retry_queued" {
			t.Fatal(e)
		}
		if e.Reason != "worker_unavailable" || e.RetryAt == nil || lost[e.TaskID] == nil {
			t.Fatal(e)
		}
		waitRetry(t, s, e.TaskID)
	}
	s.Pool.Reset()
	q := AdaptiveQueue{s, scheduler.Defaults()}
	blocked := registered(t, s, "drained")
	if _, err := s.SetDraining(ctx, blocked.WorkerID, true); err != nil {
		t.Fatal(err)
	}
	if next, err := q.Acquire(ctx, blocked, 60); err != nil || next != nil {
		t.Fatal(err, next)
	}
	var ready int
	if err := s.Pool.QueryRow(ctx, "SELECT count(*) FROM recovery_queue WHERE job_id=$1 AND ready AND attempts=1", job).Scan(&ready); err != nil || ready != 3 {
		t.Fatal(ready, err)
	}
	for i := range 3 {
		offer := registered(t, s, fmt.Sprintf("healthy%d", i))
		next, err := q.Acquire(ctx, offer, 60)
		if err != nil || next == nil {
			t.Fatal(err)
		}
		prev := lost[next.TaskID]
		if prev == nil || prev.AttemptID == next.AttemptID || prev.ID == next.ID {
			t.Fatal("unexpected recovery assignment")
		}
		if err := s.Record(ctx, success(prev)); !errors.Is(err, execution.ErrStale) {
			t.Fatal(err)
		}
		// Keep completed workers out of the recent polling set.
		if err := s.Record(ctx, success(next)); err != nil {
			t.Fatal(err)
		}
		if err := s.Unregister(ctx, offer.WorkerID, offer.SessionID); err != nil {
			t.Fatal(err)
		}
		delete(lost, next.TaskID)
	}
	check(t, s, job, execution.Succeeded, 5)
	tasks, err := s.Tasks(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		attempts := 2
		if task.ID == done.TaskID || task.ID == saved.TaskID {
			attempts = 1
		}
		if task.Attempts != attempts || task.State != execution.Completed {
			t.Fatal(task)
		}
	}
}

func TestRecoveryRollbackAndLocks(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	job := submit(t, s, "datasets/lost")
	expired := claim(t, s, "node", -1)
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SELECT id FROM jobs WHERE id=$1 FOR UPDATE", job); err != nil {
		t.Fatal(err)
	}
	other := submit(t, s, "datasets/other")
	claim(t, s, "node2", -1)
	if ok, err := s.ReapOne(ctx); err != nil || !ok {
		t.Fatal(ok, err)
	}
	history(t, s, other, "retry_queued")
	history(t, s, job)
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	// Inject failure after clearing ownership and closing the attempt.
	if _, err := s.Pool.Exec(ctx, `ALTER TABLE recovery_events ADD CONSTRAINT inject_failure CHECK (false) NOT VALID`); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.ReapOne(ctx); err == nil || ok {
		t.Fatal("expected rollback")
	}
	history(t, s, job)
	var open bool
	if err := s.Pool.QueryRow(ctx, `SELECT t.state='leased' AND t.lease_id=a.lease_id AND a.ended_at IS NULL
 FROM tasks t JOIN task_attempts a ON t.attempt_id=a.id WHERE t.id=$1`, expired.TaskID).Scan(&open); err != nil || !open {
		t.Fatal(open, err)
	}
	if _, err := s.Pool.Exec(ctx, "ALTER TABLE recovery_events DROP CONSTRAINT inject_failure"); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.ReapOne(ctx); err != nil || !ok {
		t.Fatal(ok, err)
	}
	events := history(t, s, job, "retry_queued")
	if events[0].Reason != "start_timeout" {
		t.Fatal(events)
	}
}

func TestRecoveryReconnectBeforeExpiry(t *testing.T) {
	s := database(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	conn, err := s.Pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "LISTEN grid_recovery"); err != nil {
		t.Fatal(err)
	}
	job := submit(t, s, "datasets/live")
	node := registered(t, s, "node")
	l, err := s.Acquire(ctx, node, 60)
	if err != nil || l == nil {
		t.Fatal(err)
	}
	if err := s.Record(ctx, checkpoint.Report{TaskID: l.TaskID, LeaseID: l.ID, AttemptID: l.AttemptID, FencingToken: l.FencingToken, Started: true}); err != nil {
		t.Fatal(err)
	}
	silence(t, s, "node", 35)
	for range 2 {
		if err := s.ObserveRecovery(ctx); err != nil {
			t.Fatal(err)
		}
	}
	history(t, s, job, "lease_retained")
	for {
		n, err := conn.Conn().WaitForNotification(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var e execution.RecoveryEvent
		if err := json.Unmarshal([]byte(n.Payload), &e); err != nil {
			t.Fatal(err)
		}
		if e.JobID != job {
			continue
		}
		if e.Event != "lease_retained" || e.AttemptID != l.AttemptID || strings.Contains(n.Payload, l.ID) {
			t.Fatal("unexpected recovery notification")
		}
		break
	}
	if err := s.Heartbeat(ctx, "node", node.SessionID); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.ReapOne(ctx); err != nil || ok {
		t.Fatal(ok, err)
	}
	if err := s.Record(ctx, success(l)); err != nil {
		t.Fatal(err)
	}
	history(t, s, job, "lease_retained", "recovered")
	check(t, s, job, execution.Succeeded, 1)
}

func TestRecoveryManagedCheckpointIntegrity(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	var dataset string
	if err := s.Pool.QueryRow(ctx, "INSERT INTO datasets VALUES(gen_random_uuid(),'input','text','ready',now()) RETURNING id").Scan(&dataset); err != nil {
		t.Fatal(err)
	}
	manifest := partition.Manifest{DatasetID: dataset, Parts: []partition.Part{{ID: "first", Size: 2, Records: 1}, {ID: "second", Size: 2, Records: 1, First: 1}}}
	job, err := s.SubmitOperation(ctx, manifest, []byte(`{"kind":"text.lines"}`), execution.Policy{})
	if err != nil {
		t.Fatal(err)
	}
	offer := registered(t, s, "managed")
	offer.PredefinedOperations = true
	lease, err := s.Acquire(ctx, offer, 60)
	if err != nil || lease == nil {
		t.Fatal(err)
	}
	raw, err := predefined.Run(ctx, predefined.Config{Kind: "text.lines"}, strings.NewReader("a\n"))
	if err != nil {
		t.Fatal(err)
	}
	srv := controller.Server{Jobs: s}
	req := &pb.ReportRequest{TaskId: lease.TaskID, LeaseId: lease.ID, AttemptId: lease.AttemptID, FencingToken: lease.FencingToken, Outcome: &pb.ReportRequest_CheckpointResult{CheckpointResult: raw}}
	if _, err := srv.Report(ctx, req); err != nil {
		t.Fatal(err)
	}
	second, err := s.Acquire(ctx, offer, -1)
	if err != nil || second == nil {
		t.Fatal(err)
	}
	if _, err := s.Pool.Exec(ctx, "UPDATE result_receipts SET digest=sha256('wrong'::bytea)"); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.Report(ctx, req); err == nil {
		t.Fatal("acknowledged damaged receipt")
	}
	if err := s.ObserveRecovery(ctx); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.ReapOne(ctx); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if ok, err := s.ReapOne(ctx); err != nil || ok {
		t.Fatal("corrupt checkpoint promoted")
	}
	history(t, s, job, "integrity_blocked", "retry_queued")
	// Restore the original receipt in the disposable schema.
	if _, err := s.Pool.Exec(ctx, "UPDATE result_receipts SET digest=sha256($1::bytea)", raw); err != nil {
		t.Fatal(err)
	}
	s.Pool.Reset()
	if ok, err := s.ReapOne(ctx); err != nil || !ok {
		t.Fatal(ok, err)
	}
	got, err := s.PartitionResult(ctx, lease.TaskID)
	if err != nil || !bytes.Equal(raw, got) {
		t.Fatal("checkpoint lost", err)
	}
	waitRetry(t, s, second.TaskID)
	q := AdaptiveQueue{s, scheduler.Defaults()}
	legacy := registered(t, s, "legacy")
	if l, err := q.Acquire(ctx, legacy, 30); err != nil || l != nil {
		t.Fatal("incompatible assignment", err)
	}
	replacement := registered(t, s, "replacement")
	replacement.PredefinedOperations = true
	next, err := q.Acquire(ctx, replacement, 30)
	if err != nil || next == nil || next.TaskID != second.TaskID {
		t.Fatal(err)
	}
	if _, err := srv.Report(ctx, &pb.ReportRequest{TaskId: next.TaskID, LeaseId: next.ID, AttemptId: next.AttemptID, FencingToken: next.FencingToken, Outcome: &pb.ReportRequest_StructuredResult{StructuredResult: raw}}); err != nil {
		t.Fatal(err)
	}
	cfg, stream, err := s.OperationResults(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := predefined.WriteArtifact(ctx, cfg, stream, &out); err != nil || out.String() != "2\n" {
		t.Fatal(out.String(), err)
	}
	history(t, s, job, "integrity_blocked", "retry_queued", "checkpoint_restored", "reassigned", "recovered")
}

func TestRecoveryClassifiedFailuresAndReplay(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	srv := controller.Server{Jobs: s, Wake: func() {}}
	report := func(l *execution.Lease, retry bool, class pb.FailureClass) error {
		_, err := srv.Report(ctx, &pb.ReportRequest{TaskId: l.TaskID, LeaseId: l.ID, AttemptId: l.AttemptID, FencingToken: l.FencingToken, Outcome: &pb.ReportRequest_Failure{Failure: &pb.Failure{Retryable: retry, Classification: class}}})
		return err
	}
	job := submit(t, s, "datasets/bad", "datasets/saved")
	saved := claim(t, s, "saved", 60)
	r := success(saved)
	r.Checkpoint = true
	if err := s.Record(ctx, r); err != nil {
		t.Fatal(err)
	}
	l := claim(t, s, "bad", 60)
	if report(l, true, pb.FailureClass_FAILURE_CLASS_INVALID_INPUT) == nil || report(l, true, pb.FailureClass(88)) == nil {
		t.Fatal("accepted inconsistent failure")
	}
	if err := report(l, false, pb.FailureClass_FAILURE_CLASS_INVALID_INPUT); err != nil {
		t.Fatal(err)
	}
	check(t, s, job, execution.Failed, 1)
	if got := history(t, s, job, "permanent_failure"); got[0].Reason != "invalid_input" {
		t.Fatal(got)
	}
	task, err := s.Task(ctx, saved.TaskID)
	if err != nil || task.State != execution.Completed || *task.Lines != 2 {
		t.Fatal(task, err)
	}
	job = submit(t, s, "datasets/transient")
	for i := range 3 {
		lease := claim(t, s, "slow", 30)
		for range 2 {
			if err := report(lease, true, pb.FailureClass_FAILURE_CLASS_TIMEOUT); err != nil {
				t.Fatal(err)
			}
		}
		if report(lease, true, pb.FailureClass_FAILURE_CLASS_TRANSFER) == nil {
			t.Fatal("changed failure replay acknowledged")
		}
		if i < 2 {
			waitRetry(t, s, lease.TaskID)
		}
	}
	check(t, s, job, execution.Failed, 0)
	events := history(t, s, job, "retry_queued", "reassigned", "retry_queued", "reassigned", "retry_exhausted")
	if events[4].Reason != "timeout" || events[4].Ordinal != 3 || events[4].RetryAt != nil {
		t.Fatal(events)
	}
}

func TestRecoveryCompetingClaimsAndCancellation(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	job := submit(t, s, "datasets/retry")
	first := claim(t, s, "dead", -1)
	if ok, err := s.ReapOne(ctx); !ok || err != nil {
		t.Fatal(ok, err)
	}
	waitRetry(t, s, first.TaskID)
	var wg sync.WaitGroup
	claimed := make(chan *execution.Lease, 12)
	start := make(chan struct{})
	for i := range 12 {
		o := registered(t, s, fmt.Sprintf("claim%d", i))
		wg.Go(func() {
			<-start
			l, err := s.Acquire(ctx, o, 60)
			if err != nil {
				t.Error(err)
			}
			if l != nil {
				claimed <- l
			}
		})
	}
	close(start)
	wg.Wait()
	if len(claimed) != 1 {
		t.Fatalf("got %d new leases", len(claimed))
	}
	replacement := <-claimed
	if replacement.TaskID != first.TaskID || replacement.ID == first.ID {
		t.Fatal("invalid replacement")
	}
	history(t, s, job, "retry_queued", "reassigned")
	if err := s.Cancel(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := s.Record(ctx, success(replacement)); !errors.Is(err, execution.ErrStale) {
		t.Fatal(err)
	}
	if changed, err := s.ReapOne(ctx); err != nil || changed {
		t.Fatal(changed, err)
	}
	check(t, s, job, execution.Cancelled, 0)
}

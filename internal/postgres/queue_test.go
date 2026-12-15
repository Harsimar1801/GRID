package postgres

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/workload/dataset"
)

func waitRetry(t *testing.T, s Store, id string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var ready bool
		if err := s.Pool.QueryRow(t.Context(), "SELECT retry_at<=clock_timestamp() FROM tasks WHERE id=$1 AND state='retrying'", id).Scan(&ready); err != nil {
			t.Fatal(err)
		}
		if ready {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("retry never became eligible")
}

func TestPriorityAndRetry(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	low := submit(t, s, "datasets/low")
	parts, _ := (dataset.Lines{}).Plan([]string{"datasets/high"})
	high, err := s.SubmitWithPolicy(ctx, parts, execution.Policy{Priority: 80, MaxAttempts: 2, RetrySeconds: 1})
	if err != nil {
		t.Fatal(err)
	}
	first := claim(t, s, "first", 30)
	if first.Partition.Input != "datasets/high" {
		t.Fatal("wrong priority")
	}
	report := checkpoint.Report{TaskID: first.TaskID, LeaseID: first.ID, AttemptID: first.AttemptID, FencingToken: first.FencingToken, Retryable: true}
	for range 2 {
		if err := s.Record(ctx, report); err != nil {
			t.Fatal(err)
		}
	}
	task, err := s.Task(ctx, first.TaskID)
	if err != nil || task.State != execution.Retrying || task.RetryAt == nil || task.Priority != 80 || task.Attempts != 1 {
		t.Fatal(task, err)
	}
	other := claim(t, s, "second", 60)
	if other.Partition.Input != "datasets/low" {
		t.Fatal("early retry")
	}
	if err := s.Cancel(ctx, low); err != nil {
		t.Fatal(err)
	}
	waitRetry(t, s, first.TaskID)
	second := claim(t, s, "third", 60)
	if first.TaskID != second.TaskID || first.AttemptID == second.AttemptID || first.ID == second.ID {
		t.Fatal("identity reuse")
	}
	if err := s.Record(ctx, report); err != nil {
		t.Fatal(err)
	}
	if err := s.Record(ctx, success(first)); !errors.Is(err, execution.ErrStale) {
		t.Fatal(err)
	}
	report.LeaseID, report.AttemptID, report.FencingToken = second.ID, second.AttemptID, second.FencingToken
	if err := s.Record(ctx, report); err != nil {
		t.Fatal(err)
	}
	check(t, s, high, execution.Failed, 0)
	var count int
	if err := s.Pool.QueryRow(ctx, "SELECT count(DISTINCT worker_id) FROM task_attempts WHERE task_id=$1 AND outcome='retryable'", first.TaskID).Scan(&count); err != nil || count != 2 {
		t.Fatal(count, err)
	}
}

func TestSingleOwnerAndReplay(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	job := submit(t, s, "datasets/a")
	var wg sync.WaitGroup
	results := make(chan *execution.Lease, 16)
	for range cap(results) {
		offer := registered(t, s, uuid.NewString())
		wg.Go(func() {
			l, err := s.Acquire(ctx, offer, 60)
			if err != nil {
				t.Error(err)
			}
			if l != nil {
				results <- l
			}
		})
	}
	wg.Wait()
	if len(results) != 1 {
		t.Fatalf("claims %d", len(results))
	}
	l := <-results
	for range 10 {
		wg.Go(func() {
			if err := s.Record(ctx, success(l)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	conflicting := success(l)
	*conflicting.Value = 9
	if err := s.Record(ctx, conflicting); !errors.Is(err, execution.ErrStale) {
		t.Fatal(err)
	}
	check(t, s, job, execution.Succeeded, 1)
}

func TestCrashAfterCheckpoint(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	id := submit(t, s, "datasets/a")
	l := claim(t, s, "one", 60)
	r := success(l)
	r.Checkpoint = true
	if err := s.Record(ctx, r); err != nil {
		t.Fatal(err)
	}
	task, err := s.Task(ctx, l.TaskID)
	if err != nil || task.State != execution.Checkpointed || task.WorkerID != nil {
		t.Fatal(task, err)
	}
	s.Pool.Reset()
	recovered := Store{Pool: s.Pool}
	if ok, err := recovered.ReapOne(ctx); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, err := recovered.ReapOne(ctx); ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := recovered.Record(ctx, r); err != nil {
		t.Fatal(err)
	}
	check(t, recovered, id, execution.Succeeded, 1)
}

func TestCancelInFlightAndRetry(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	job := submit(t, s, "datasets/a", "datasets/b", "datasets/c")
	active := claim(t, s, "worker-a", 60)
	retry := claim(t, s, "worker-b", 60)
	if err := s.Record(ctx, checkpoint.Report{TaskID: retry.TaskID, LeaseID: retry.ID, AttemptID: retry.AttemptID, FencingToken: retry.FencingToken, Retryable: true}); err != nil {
		t.Fatal(err)
	}
	for _, l := range []*execution.Lease{active, retry} {
		if err := s.CancelTask(ctx, l.TaskID); err != nil {
			t.Fatal(err)
		}
		if err := s.Record(ctx, success(l)); !errors.Is(err, execution.ErrStale) {
			t.Fatal(err)
		}
		task, err := s.Task(ctx, l.TaskID)
		if err != nil || task.State != execution.Cancelled || task.RetryAt != nil || task.WorkerID != nil {
			t.Fatal(task, err)
		}
	}
	remaining := claim(t, s, "worker-a", 60)
	if err := s.Record(ctx, success(remaining)); err != nil {
		t.Fatal(err)
	}
	check(t, s, job, execution.Cancelled, 1)
	if err := s.CancelTask(ctx, remaining.TaskID); !errors.Is(err, execution.ErrTaskTerminal) {
		t.Fatal(err)
	}
	if _, err := s.Pool.Exec(ctx, "UPDATE task_attempts SET result=123 WHERE id=$1", remaining.AttemptID); err == nil {
		t.Fatal("closed attempt changed")
	}
}

package postgres

import (
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/workload/dataset"
)

func TestFencingSplitBrain(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	job := submit(t, s, "datasets/partition")
	old := claim(t, s, "disconnected", -1)
	if ok, err := s.ReapOne(ctx); err != nil || !ok {
		t.Fatal(ok, err)
	}
	waitRetry(t, s, old.TaskID)
	next := claim(t, s, "replacement", 60)
	if old.FencingToken != 1 || next.FencingToken != 2 || next.AttemptID == old.AttemptID || next.TaskID != old.TaskID {
		t.Fatal("invalid ownership succession")
	}
	wrong := *next
	wrong.FencingToken = old.FencingToken
	mixed := *next
	mixed.AttemptID = old.AttemptID
	unknown := *next
	unknown.AttemptID = uuid.NewString()
	var wg sync.WaitGroup
	gate := make(chan struct{})
	for range 5 {
		for _, l := range []*execution.Lease{old, &wrong, &mixed, &unknown, next} {
			wg.Go(func() {
				<-gate
				r := success(l)
				if l != next {
					*r.Value = 999
				}
				err := s.Record(ctx, r)
				if l == next && err != nil || l != next && !errors.Is(err, execution.ErrStale) {
					t.Error("incorrect fencing decision", err)
				}
			})
		}
		wg.Go(func() {
			<-gate
			if _, err := s.ReapOne(ctx); err != nil {
				t.Error(err)
			}
		})
	}
	close(gate)
	wg.Wait()
	s.Pool.Reset()
	if err := s.Record(ctx, success(old)); !errors.Is(err, execution.ErrStale) {
		t.Fatal("late report", err)
	}
	var n int
	if err := s.Pool.QueryRow(ctx, "SELECT count(*) FROM task_attempts WHERE outcome='success'").Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	check(t, s, job, execution.Succeeded, 1)
}

func TestFencingDeadlineDuringCommit(t *testing.T) {
	s := database(t)
	job := submit(t, s, "datasets/input")
	execFixture(t, s, `CREATE FUNCTION slow_receipt() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN PERFORM pg_sleep(greatest(0,extract(epoch FROM NEW.expires_at-clock_timestamp())::float8)+0.05);
 RETURN NEW; END $$;
 CREATE TRIGGER slow_receipt AFTER UPDATE ON task_attempts FOR EACH ROW
 WHEN (NEW.outcome='success') EXECUTE FUNCTION slow_receipt()`)
	l := claim(t, s, "node", 1)
	if err := s.Record(t.Context(), success(l)); !errors.Is(err, execution.ErrStale) {
		t.Fatal("late commit", err)
	}
	check(t, s, job, execution.Running, 0)
	if ok, err := s.ReapOne(t.Context()); err != nil || !ok {
		t.Fatal(ok, err)
	}
	history(t, s, job, "retry_queued")
}

func TestFencingCheckpointCursor(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	job := batchJob(t, s)
	l := takeBatch(t, s, "node", 0)
	for i := 1; i <= 2; i++ {
		if err := s.Record(ctx, batchOutput(t, l, i)); err != nil {
			t.Fatal(err)
		}
	}
	// A delayed batch must not replace a damaged acknowledged prefix.
	execFixture(t, s, "UPDATE batch_checkpoints SET input_offset=99 WHERE completed_batches=2")
	if err := s.Record(ctx, batchOutput(t, l, 2)); !errors.Is(err, execution.ErrStale) {
		t.Fatal("rewound active cursor", err)
	}
	// Restore a healthy generation, then rotate only the session.
	execFixture(t, s, "UPDATE batch_checkpoints SET input_offset=4 WHERE completed_batches=2")
	registered(t, s, "node")
	if err := s.Record(ctx, batchOutput(t, l, 3)); !errors.Is(err, execution.ErrStale) {
		t.Fatal("retired session", err)
	}
	check(t, s, job, execution.Running, 0)
}

func TestSubmissionIdempotency(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	parts, _ := (dataset.Lines{}).Plan([]string{"datasets/a", "datasets/b"})
	p := execution.Policy{IdempotencyKey: "data-import.1"}
	var wg sync.WaitGroup
	ids := make(chan string, 16)
	for range cap(ids) {
		wg.Go(func() {
			id, err := s.SubmitWithPolicy(ctx, parts, p)
			if err != nil {
				t.Error(err)
				return
			}
			ids <- id
		})
	}
	wg.Wait()
	close(ids)
	first := <-ids
	if first == "" {
		t.Fatal("no submission")
	}
	for id := range ids {
		if id != first {
			t.Fatal("duplicate job")
		}
	}
	s.Pool.Reset()
	p.MaxAttempts, p.RetrySeconds = 3, 1
	size := int64(32)
	parts[0].InputBytes = &size
	if id, err := s.SubmitWithPolicy(ctx, parts, p); err != nil || id != first {
		t.Fatal("lost replay", err)
	}
	parts[0], parts[1] = parts[1], parts[0]
	if _, err := s.SubmitWithPolicy(ctx, parts, p); !errors.Is(err, execution.ErrIdempotency) {
		t.Fatal("changed payload", err)
	}
	p.IdempotencyKey = "new"
	parts[0] = parts[1]
	if _, err := s.SubmitWithPolicy(ctx, parts, p); err == nil {
		t.Fatal("duplicate input")
	}
	if _, err := s.SubmitWithPolicy(ctx, parts[:1], p); err != nil {
		t.Fatal("rollback consumed key", err)
	}
	var jobs, tasks, keys int
	if err := s.Pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM jobs),(SELECT count(*) FROM tasks),(SELECT count(*) FROM job_submissions)").Scan(&jobs, &tasks, &keys); err != nil || jobs != 2 || tasks != 3 || keys != 2 {
		t.Fatal(jobs, tasks, keys, err)
	}
}

func TestManagedIdempotency(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	var id string
	if err := s.Pool.QueryRow(ctx, "INSERT INTO datasets VALUES(gen_random_uuid(),'input','text','ready',now()) RETURNING id").Scan(&id); err != nil {
		t.Fatal(err)
	}
	m := partition.Manifest{DatasetID: id, Parts: []partition.Part{{ID: "p", Size: 2, Records: 1}}}
	p := execution.Policy{IdempotencyKey: "managed"}
	op := []byte(`{"kind":"text.lines"}`)
	job, err := s.SubmitOperation(ctx, m, op, p)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := s.SubmitOperation(ctx, m, op, p); err != nil || job != again {
		t.Fatal("duplicate", err)
	}
	m.Options.CheckpointRecords = 42
	if _, err := s.SubmitOperation(ctx, m, op, p); !errors.Is(err, execution.ErrIdempotency) {
		t.Fatal(err)
	}
}

func TestFencingDatabaseGuards(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	id := submit(t, s, "datasets/input")
	l := claim(t, s, "desk", 60)
	for _, statement := range []string{
		"UPDATE task_attempts SET owner_session=gen_random_uuid()",
		"UPDATE tasks SET state='completed',result=77,worker_id=NULL,expires_at=NULL,lease_id=NULL",
	} {
		if _, err := s.Pool.Exec(ctx, statement); err == nil {
			t.Fatal("accepted invalid ownership mutation")
		}
	}
	check(t, s, id, execution.Running, 0)
	if err := s.Record(ctx, success(l)); err != nil {
		t.Fatal(err)
	}
	check(t, s, id, execution.Succeeded, 1)
}

func TestFencingStaleCheckpointInsert(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	batchJob(t, s)
	l := takeBatch(t, s, "node", 0)
	if err := s.Record(ctx, batchOutput(t, l, 1)); err != nil {
		t.Fatal(err)
	}
	registered(t, s, "node")
	if _, err := s.Pool.Exec(ctx, `INSERT INTO batch_checkpoints(task_id,attempt_id,version,completed_batches,completed_records,input_offset,manifest,partial_output,checksum)
 SELECT task_id,attempt_id,version,completed_batches,completed_records,input_offset,manifest,partial_output,checksum FROM batch_checkpoints`); err == nil {
		t.Fatal("database accepted a superseded checkpoint")
	}
}

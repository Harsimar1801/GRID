package postgres

import (
	"bytes"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/workload/predefined"
)

func batchJob(t *testing.T, s Store) string {
	t.Helper()
	var id string
	if err := s.Pool.QueryRow(t.Context(), "INSERT INTO datasets VALUES(gen_random_uuid(),'input','text','ready',now()) RETURNING id").Scan(&id); err != nil {
		t.Fatal(err)
	}
	part := partition.Part{ID: "p", Size: 10, Records: 5, SHA256: strings.Repeat("1", 64), BatchEnds: []int64{2, 4, 6, 8, 10}, BatchRecords: 1}
	job, err := s.SubmitOperation(t.Context(), partition.Manifest{DatasetID: id, Parts: []partition.Part{part}}, []byte(`{"kind":"text.words"}`), execution.Policy{})
	if err != nil {
		t.Fatal(err)
	}
	return job
}
func takeBatch(t *testing.T, s Store, worker string, completed int) *execution.Lease {
	t.Helper()
	o := registered(t, s, worker)
	o.PredefinedOperations = true
	o.CheckpointVersion = checkpoint.Version
	l, err := s.Acquire(t.Context(), o, 60)
	if err != nil || l == nil || l.BatchPlan == nil || l.BatchPlan.Completed != completed {
		t.Fatalf("wanted %d completed batches, got %+v, %v", completed, l, err)
	}
	if err := s.Record(t.Context(), checkpoint.Report{TaskID: l.TaskID, LeaseID: l.ID, AttemptID: l.AttemptID, FencingToken: l.FencingToken, Started: true}); err != nil {
		t.Fatal(err)
	}
	return l
}
func batchOutput(t *testing.T, l *execution.Lease, i int) checkpoint.Report {
	t.Helper()
	raw, err := predefined.Run(t.Context(), predefined.Config{Kind: "text.words"}, strings.NewReader(string("abcde"[i-1])+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	return checkpoint.Report{TaskID: l.TaskID, LeaseID: l.ID, AttemptID: l.AttemptID, FencingToken: l.FencingToken, Batch: &checkpoint.Batch{Version: checkpoint.Version, Ordinal: i, Output: raw}}
}
func execFixture(t *testing.T, s Store, sql string) {
	t.Helper()
	if _, err := s.Pool.Exec(t.Context(), sql); err != nil {
		t.Fatal(err)
	}
}

func TestBatchCheckpointPublicationAndCommitFaults(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	job := batchJob(t, s)
	o := registered(t, s, "old")
	o.PredefinedOperations = true
	if l, err := s.Acquire(ctx, o, 60); err != nil || l != nil {
		t.Fatal("legacy worker accepted", err)
	}
	l := takeBatch(t, s, "a", 0)
	count := func(want int) {
		t.Helper()
		var n int
		if err := s.Pool.QueryRow(ctx, "SELECT count(*) FROM batch_checkpoints").Scan(&n); err != nil || n != want {
			t.Fatal(n, err)
		}
	}
	first := batchOutput(t, l, 1)
	malformed := batchOutput(t, l, 1)
	malformed.Batch.Output = []byte("broken")
	if err := s.Record(ctx, malformed); err == nil {
		t.Fatal("invalid output accepted")
	}
	if err := s.Record(ctx, batchOutput(t, l, 2)); !errors.Is(err, execution.ErrStale) {
		t.Fatal("skipped batch", err)
	}
	if err := s.Record(ctx, success(l)); !errors.Is(err, execution.ErrStale) {
		t.Fatal("bypassed batching")
	}
	count(0)
	execFixture(t, s, `CREATE FUNCTION interrupt() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected'; END $$;
 CREATE TRIGGER inject AFTER INSERT ON batch_checkpoints FOR EACH ROW EXECUTE FUNCTION interrupt()`)
	if err := s.Record(ctx, first); err == nil {
		t.Fatal("expected publication failure")
	}
	count(0)
	execFixture(t, s, "DROP TRIGGER inject ON batch_checkpoints")
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if err := s.Record(ctx, first); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	count(1)
	conflict := batchOutput(t, l, 2)
	conflict.Batch.Ordinal = 1
	if err := s.Record(ctx, conflict); !errors.Is(err, execution.ErrStale) {
		t.Fatal("conflicting replay", err)
	}
	for i := 2; i <= 4; i++ {
		if err := s.Record(ctx, batchOutput(t, l, i)); err != nil {
			t.Fatal(err)
		}
	}
	count(3)
	if n, err := s.PruneCheckpoints(ctx, time.Microsecond); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	last := batchOutput(t, l, 5)
	execFixture(t, s, "CREATE TRIGGER inject AFTER INSERT ON result_receipts FOR EACH ROW EXECUTE FUNCTION interrupt()")
	if err := s.Record(ctx, last); err == nil {
		t.Fatal("expected output commit failure")
	}
	count(3)
	task, err := s.Task(ctx, l.TaskID)
	if err != nil || task.State != execution.Running || task.Lines != nil {
		t.Fatal(task, err)
	}
	execFixture(t, s, "DROP TRIGGER inject ON result_receipts")
	if err := s.Record(ctx, checkpoint.Report{TaskID: l.TaskID, LeaseID: l.ID, AttemptID: l.AttemptID, FencingToken: l.FencingToken, Retryable: true}); err != nil {
		t.Fatal(err)
	}
	waitRetry(t, s, l.TaskID)
	if n, err := s.PruneCheckpoints(ctx, time.Microsecond); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	s.Pool.Reset()
	// Fail in the claim transaction while loading the remote generations.
	execFixture(t, s, "ALTER TABLE batch_checkpoints RENAME TO unavailable")
	o = registered(t, s, "peer")
	o.PredefinedOperations = true
	o.CheckpointVersion = checkpoint.Version
	if _, err := s.Acquire(ctx, o, 60); err == nil {
		t.Fatal("storage outage treated as missing checkpoint")
	}
	execFixture(t, s, "ALTER TABLE unavailable RENAME TO batch_checkpoints")
	task, err = s.Task(ctx, l.TaskID)
	if err != nil || task.Attempts != 1 || task.State != execution.Retrying {
		t.Fatal(task, err)
	}
	peer := takeBatch(t, s, "peer", 4)
	if err := s.Record(ctx, last); !errors.Is(err, execution.ErrStale) {
		t.Fatal("old lease accepted", err)
	}
	last.LeaseID, last.AttemptID, last.FencingToken = peer.ID, peer.AttemptID, peer.FencingToken
	if err := s.Record(ctx, last); err != nil {
		t.Fatal(err)
	}
	cfg, stream, err := s.OperationResults(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := predefined.WriteArtifact(ctx, cfg, stream, &out); err != nil || out.String() != `{"a":1,"b":1,"c":1,"d":1,"e":1}` {
		t.Fatal(out.String(), err)
	}
	if n, err := s.PruneCheckpoints(ctx, time.Microsecond); err != nil || n != 3 {
		t.Fatal(n, err)
	}
	if err := s.Record(ctx, last); err != nil {
		t.Fatal("lost final acknowledgement", err)
	}
	count(0)
}

func TestBatchCheckpointFallback(t *testing.T) {
	for _, tc := range []struct {
		name, damage string
		want         int
	}{
		{"payload", "UPDATE batch_checkpoints SET partial_output='bad' WHERE completed_batches=2", 1},
		{"missing", "DELETE FROM batch_checkpoints WHERE completed_batches=2", 1},
		{"version", "UPDATE batch_checkpoints SET version=99 WHERE completed_batches=2", 1},
		{"offset", "UPDATE batch_checkpoints SET input_offset=99 WHERE completed_batches=2", 1},
		{"manifest", "UPDATE batch_checkpoints SET manifest='bad' WHERE completed_batches=2", 1},
		{"invalid_all", "UPDATE batch_checkpoints SET checksum=sha256('bad'::bytea)", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := database(t)
			ctx := t.Context()
			job := batchJob(t, s)
			l := takeBatch(t, s, "original", 0)
			for i := 1; i <= 2; i++ {
				if err := s.Record(ctx, batchOutput(t, l, i)); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.Record(ctx, checkpoint.Report{TaskID: l.TaskID, LeaseID: l.ID, AttemptID: l.AttemptID, FencingToken: l.FencingToken, Retryable: true}); err != nil {
				t.Fatal(err)
			}
			execFixture(t, s, tc.damage)
			waitRetry(t, s, l.TaskID)
			peer := takeBatch(t, s, "replacement", tc.want)
			for i := tc.want + 1; i <= 5; i++ {
				if err := s.Record(ctx, batchOutput(t, peer, i)); err != nil {
					t.Fatal(err)
				}
			}
			j, err := s.Inspect(ctx, job)
			if err != nil || j.State != execution.Succeeded {
				t.Fatal(j, err)
			}
		})
	}
}

package postgres

import (
	"sync"
	"testing"
	"time"

	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/eta"
)

func TestETARecoveryAndHistory(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	id := batchJob(t, s)
	current := func() eta.Estimate {
		t.Helper()
		e, err := s.ETA(ctx, id, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	save := func() {
		t.Helper()
		if err := s.sampleETA(ctx, time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	if e := current(); e.Reason != "no_compatible_capacity" || e.Remaining != nil {
		t.Fatal(e)
	}
	save()
	l := takeBatch(t, s, "source", 0)
	if e := current(); e.Active != 1 || e.RemainingBytes != 10 || e.Upper == nil || e.Remaining != nil {
		t.Fatal(e)
	}
	if err := s.Record(ctx, batchOutput(t, l, 1)); err != nil {
		t.Fatal(err)
	}
	if e := current(); e.CheckpointBytes != 2 || e.RemainingBytes != 8 || e.MinSamples != 1 {
		t.Fatal(e)
	}
	save()
	if err := s.Record(ctx, checkpoint.Report{TaskID: l.TaskID, LeaseID: l.ID, AttemptID: l.AttemptID, FencingToken: l.FencingToken, Retryable: true}); err != nil {
		t.Fatal(err)
	}
	if e := current(); e.Recovering != 1 || e.Pending != 1 || e.Upper == nil {
		t.Fatal(e)
	}
	execFixture(t, s, "UPDATE workers SET hardware_profile='{\"cpu_utilization_percent\":100}',telemetry_received_at=now()")
	if e := current(); e.EligibleSlots != 0 || e.Upper != nil {
		t.Fatal(e)
	}
	waitRetry(t, s, l.TaskID)
	replacement := takeBatch(t, s, "replacement", 1)
	if e := current(); e.CheckpointBytes != 2 || e.Active != 1 || e.Recovering != 1 {
		t.Fatal(e)
	}
	var bytes int
	if err := s.Pool.QueryRow(ctx, "SELECT restored_bytes FROM task_attempts WHERE id=$1 AND restore_seconds IS NOT NULL", replacement.AttemptID).Scan(&bytes); err != nil || bytes != 2 {
		t.Fatal(bytes, err)
	}
	save()
	for i := 2; i <= 5; i++ {
		if err := s.Record(ctx, batchOutput(t, replacement, i)); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := s.sampleETA(ctx, time.Minute); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	s.Pool.Reset()
	h, err := s.ETAHistory(ctx, id, 0)
	if err != nil || len(h) != 4 || h[3].Confidence != "complete" || *h[3].Remaining != 0 || h[1].CheckpointBytes != 2 {
		t.Fatal(h, err)
	}
	if entries, err := s.ETAHistory(ctx, id, h[2].ID); err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	s.RecordAggregation(ctx, id, "text.words", time.Second)
	s.RecordAggregation(ctx, id, "text.words", 2*time.Second)
	newJob := batchJob(t, s)
	if e, err := s.ETA(ctx, newJob, time.Minute); err != nil || e.MinSamples != 1 {
		t.Fatal(e, err)
	}
	var seconds float64
	if err := s.Pool.QueryRow(ctx, "SELECT seconds FROM eta_aggregation WHERE job_id=$1", id).Scan(&seconds); err != nil || seconds != 1 {
		t.Fatal(seconds, err)
	}
}

func TestETADisconnectAndRetention(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	id := submit(t, s, "datasets/a")
	offer := registered(t, s, "a")
	if l, err := s.Acquire(ctx, offer, 60); err != nil || l == nil {
		t.Fatal(l, err)
	}
	if err := s.Unregister(ctx, "a", offer.SessionID); err != nil {
		t.Fatal(err)
	}
	if e, err := s.ETA(ctx, id, time.Minute); err != nil || e.Confidence != "unavailable" || e.Recovering != 1 {
		t.Fatal(e, err)
	}
	if _, err := s.Acquire(ctx, registered(t, s, "b"), 60); err != nil {
		t.Fatal(err)
	}
	if e, err := s.ETA(ctx, id, time.Minute); err != nil || e.Upper == nil || *e.Upper < 60 {
		t.Fatal(e, err)
	}
	execFixture(t, s, "INSERT INTO eta_history(job_id,sample) SELECT id,'{}' FROM jobs CROSS JOIN generate_series(1,365)")
	if err := s.sampleETA(ctx, time.Minute); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.Pool.QueryRow(ctx, "SELECT count(*) FROM eta_history").Scan(&n); err != nil || n != 360 {
		t.Fatal(err, n)
	}
}

func TestETASnapshotConflict(t *testing.T) {
	s := database(t)
	id := submit(t, s, "datasets/x")
	// Sequence increments survive rollback. Force only the first write
	// to fail with the same SQLSTATE as a concurrent parent update.
	execFixture(t, s, `CREATE SEQUENCE conflicts;
	CREATE FUNCTION conflict_once() RETURNS trigger LANGUAGE plpgsql AS $$
	BEGIN
	 IF nextval('conflicts')=1 THEN
	  RAISE EXCEPTION 'simulated concurrent modification' USING ERRCODE='40001';
	 END IF;
	 RETURN NEW;
	END $$;
	CREATE TRIGGER conflict BEFORE INSERT ON eta_history FOR EACH ROW EXECUTE FUNCTION conflict_once()`)
	if err := s.sampleETA(t.Context(), time.Minute); err != nil {
		t.Fatal(err)
	}
	h, err := s.ETAHistory(t.Context(), id, 0)
	if err != nil || len(h) != 1 || h[0].State != "queued" {
		t.Fatal(h, err)
	}
}

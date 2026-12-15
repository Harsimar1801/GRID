package postgres

import (
	"errors"
	"testing"
	"time"

	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/scheduler"
)

func TestPowerDrainRecoveryAndETA(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	job := batchJob(t, s)
	lease := takeBatch(t, s, "original", 0)
	var session string
	if err := s.Pool.QueryRow(ctx, "SELECT session_id FROM workers WHERE id='original'").Scan(&session); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveTelemetry(ctx, "original", session, []byte(`{"battery_percent":24,"charging":false,"power_participation":"POWER_PARTICIPATION_DRAINING"}`)); err != nil {
		t.Fatal(err)
	}
	if w := health(t, s, "original", execution.Draining); w.HealthReason != "power_policy" {
		t.Fatal(w)
	}
	if e, err := s.ETA(ctx, job, time.Minute); err != nil || e.Active != 1 || e.EligibleSlots != 0 {
		t.Fatal(e, err)
	}
	if err := s.Record(ctx, batchOutput(t, lease, 1)); err != nil {
		t.Fatal(err)
	}
	yield := checkpoint.Report{TaskID: lease.TaskID, LeaseID: lease.ID, AttemptID: lease.AttemptID, FencingToken: lease.FencingToken, Retryable: true, FailureClass: "power_policy"}
	for range 2 {
		if err := s.Record(ctx, yield); err != nil {
			t.Fatal(err)
		}
	}
	history(t, s, job, "retry_queued")
	if e, err := s.ETA(ctx, job, time.Minute); err != nil || e.Active != 0 || e.Recovering != 1 || e.CheckpointBytes != 2 {
		t.Fatal(e, err)
	}
	waitRetry(t, s, lease.TaskID)
	peer := takeBatch(t, s, "replacement", 1)
	if peer.ID == lease.ID {
		t.Fatal("reused lease")
	}
	if err := s.Record(ctx, batchOutput(t, lease, 2)); !errors.Is(err, execution.ErrStale) {
		t.Fatal(err)
	}
	for i := 2; i <= 5; i++ {
		if err := s.Record(ctx, batchOutput(t, peer, i)); err != nil {
			t.Fatal(err)
		}
	}
	if e, err := s.ETA(ctx, job, time.Minute); err != nil || e.Confidence != "complete" {
		t.Fatal(e, err)
	}
}

func TestPowerChargingAdmission(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	w := registered(t, s, "mobile")
	submit(t, s, "datasets/input")
	q := AdaptiveQueue{s, scheduler.Defaults()}
	for _, sample := range []string{
		`{"power_participation":"POWER_PARTICIPATION_RESTRICTED"}`,
		`{"charging":false,"power_participation":"POWER_PARTICIPATION_RESTRICTED"}`,
		`{"charging":true,"power_participation":"POWER_PARTICIPATION_PAUSED"}`,
		`{"charging":true,"power_participation":"POWER_PARTICIPATION_READY"}`,
	} {
		if err := s.SaveTelemetry(ctx, w.WorkerID, w.SessionID, []byte(sample)); err != nil {
			t.Fatal(err)
		}
		l, err := q.Acquire(ctx, w, 60)
		if err != nil || (l != nil) != (sample == `{"charging":true,"power_participation":"POWER_PARTICIPATION_READY"}`) {
			t.Fatal(l, err)
		}
	}
}

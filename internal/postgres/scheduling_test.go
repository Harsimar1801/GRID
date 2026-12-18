package postgres

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/scheduler"
)

func TestAdaptivePlacementConcurrent(t *testing.T) {
	s := database(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	slow, fast, full := registered(t, s, "slow"), registered(t, s, "fast"), registered(t, s, "full")
	q := AdaptiveQueue{s, scheduler.Defaults()}
	for _, o := range []scheduler.Offer{slow, fast, full} {
		if l, err := q.Acquire(ctx, o, 60); err != nil || l != nil {
			t.Fatal(l, err)
		}
	}
	for id, profile := range map[string]string{
		"slow": `{"cpu_utilization_percent":75,"logical_cores":1,"sha256_v1_bytes_per_second":"20000000"}`,
		"fast": `{"cpu_utilization_percent":10,"logical_cores":1,"sha256_v1_bytes_per_second":"500000000"}`,
		"full": `{"cpu_utilization_percent":100,"logical_cores":8,"ram_available_bytes":"0","sha256_v1_bytes_per_second":"1000000000"}`,
	} {
		if _, err := s.Pool.Exec(ctx, "UPDATE workers SET telemetry_received_at=clock_timestamp(),hardware_profile=$2 WHERE id=$1", id, profile); err != nil {
			t.Fatal(err)
		}
	}
	id := submit(t, s, "datasets/one")
	var wg sync.WaitGroup
	leases := make(chan *execution.Lease, 24)
	for range 8 {
		for _, o := range []scheduler.Offer{slow, fast, full} {
			wg.Go(func() {
				for range 5 {
					l, err := q.Acquire(ctx, o, 60)
					if err != nil {
						t.Error(err)
						return
					}
					if l != nil {
						leases <- l
						return
					}
					// A concurrent poll can hold the job lock and
					// intentionally defer to another worker.
					time.Sleep(20 * time.Millisecond)
				}
			})
		}
	}
	wg.Wait()
	if len(leases) != 1 {
		t.Fatalf("got %d leases", len(leases))
	}
	lease := <-leases
	task, err := s.Task(ctx, lease.TaskID)
	if err != nil || task.JobID != id || task.WorkerID == nil || *task.WorkerID != "fast" {
		t.Fatal(task, err)
	}
	var decision scheduler.Decision
	if err := json.Unmarshal(task.SchedulingDecision, &decision); err != nil || decision.Eligible != 2 || decision.Worker != "fast" {
		t.Fatal(decision, err)
	}

	// Leave the current winner busy. A continuously waiting eligible worker
	// gets the next job and an inactive recent poller cannot stall the queue.
	submit(t, s, "datasets/two")
	if _, err := s.Pool.Exec(ctx, "UPDATE workers SET waiting_since=clock_timestamp()-interval '30 seconds' WHERE id='slow'"); err != nil {
		t.Fatal(err)
	}
	next, err := q.Acquire(ctx, slow, 60)
	if err != nil || next == nil {
		t.Fatal(next, err)
	}
	task, err = s.Task(ctx, next.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(task.SchedulingDecision, &decision); err != nil || !decision.Fairness {
		t.Fatal(decision, err)
	}
	submit(t, s, "datasets/three")
	if next, err := q.Acquire(ctx, full, 60); err != nil || next != nil {
		t.Fatal(next, err)
	}
}

func TestAdaptiveIgnoresNonExecutorsAndAgedPollers(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	caller := registered(t, s, "caller")
	stale := registered(t, s, "aged")
	disabled := registered(t, s, "disabled")
	disabled.DatasetExecution = new(bool)
	session, _, err := s.Register(ctx, disabled)
	if err != nil {
		t.Fatal(err)
	}
	disabled.SessionID = session
	policy := scheduler.Defaults()
	policy.Strategy = scheduler.RoundRobin
	q := AdaptiveQueue{s, policy}
	if _, err := q.Acquire(ctx, stale, 60); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool.Exec(ctx, `UPDATE workers SET last_poll_at=clock_timestamp()-interval '1 hour' WHERE id='aged'`); err != nil {
		t.Fatal(err)
	}
	submit(t, s, "datasets/a")
	if l, err := q.Acquire(ctx, disabled, 60); err != nil || l != nil {
		t.Fatal(l, err)
	}
	l, err := q.Acquire(ctx, caller, 60)
	if err != nil || l == nil {
		t.Fatal(l, err)
	}
	task, err := s.Task(ctx, l.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	var decision scheduler.Decision
	if err := json.Unmarshal(task.SchedulingDecision, &decision); err != nil || decision.Eligible != 1 || decision.Worker != "caller" {
		t.Fatal(decision, err)
	}
}

func TestLatencySamplesStayWithSession(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	far, near := registered(t, s, "a-far"), registered(t, s, "b-near")
	q := AdaptiveQueue{s, scheduler.Defaults()}
	for _, o := range []scheduler.Offer{far, near} {
		if _, err := q.Acquire(ctx, o, 60); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.HeartbeatSample(ctx, far.WorkerID, far.SessionID, 300000); err != nil {
		t.Fatal(err)
	}
	for _, sample := range []uint32{10000, 50000, 0, 5000001} {
		if err := s.HeartbeatSample(ctx, near.WorkerID, near.SessionID, sample); err != nil {
			t.Fatal(err)
		}
	}
	submit(t, s, "datasets/wan")
	if l, e := q.Acquire(ctx, far, 60); e != nil || l != nil {
		t.Fatal("unexpected remote assignment", l, e)
	}
	l, e := q.Acquire(ctx, near, 60)
	if e != nil || l == nil {
		t.Fatal(e)
	}
	task, e := s.Task(ctx, l.TaskID)
	var decision scheduler.Decision
	if e != nil || json.Unmarshal(task.SchedulingDecision, &decision) != nil || decision.RTT < .01999 || decision.RTT > .02001 {
		t.Fatal(decision, e)
	}
	registered(t, s, far.WorkerID)
	if err := s.HeartbeatSample(ctx, far.WorkerID, far.SessionID, 50); err != execution.ErrSession {
		t.Fatal("stale sample", err)
	}
	var reset bool
	if err := s.Pool.QueryRow(ctx, "SELECT rpc_rtt_seconds IS NULL FROM workers WHERE id=$1", far.WorkerID).Scan(&reset); err != nil || !reset {
		t.Fatal("old route persisted", err)
	}
}

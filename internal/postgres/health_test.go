package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/scheduler"
)

// Shift only the heartbeat clock. Keep lease deadlines and task rows intact.
func silence(t *testing.T, s Store, id string, seconds int) {
	t.Helper()
	if _, err := s.Pool.Exec(t.Context(), "UPDATE workers SET heartbeat_at=clock_timestamp()-make_interval(secs=>$2) WHERE id=$1", id, seconds); err != nil {
		t.Fatal(err)
	}
}

func health(t *testing.T, s Store, id string, want execution.Health) execution.Worker {
	t.Helper()
	workers, err := s.Workers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range workers {
		if w.ID == id {
			if w.Health != want {
				t.Fatalf("%s: got %s (%s), want %s", id, w.Health, w.HealthReason, want)
			}
			return w
		}
	}
	t.Fatal("missing worker")
	return execution.Worker{}
}

func TestDelayedHeartbeatsAndExpiredTelemetry(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	p := execution.HealthPolicy{Interval: 5 * time.Second, SuspectAfter: 4, OfflineAfter: 7}
	if err := s.ConfigureHealth(ctx, p, 30*time.Second); err != nil {
		t.Fatal(err)
	}
	o := registered(t, s, "late")
	silence(t, s, "late", 6)
	if w := health(t, s, "late", execution.Online); w.MissedHeartbeats != 1 {
		t.Fatal(w)
	}
	silence(t, s, "late", 11)
	health(t, s, "late", execution.Degraded)
	submit(t, s, "datasets/queued")
	q := AdaptiveQueue{s, scheduler.Defaults()}
	blocked := func() {
		t.Helper()
		for _, queue := range []scheduler.Queue{s, q} {
			if lease, err := queue.Acquire(ctx, o, 30); err != nil || lease != nil {
				t.Fatal(lease, err)
			}
		}
	}
	blocked()
	silence(t, s, "late", 21)
	blocked()
	if err := s.SaveTelemetry(ctx, "late", o.SessionID, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	health(t, s, "late", execution.Suspected)
	silence(t, s, "late", 36)
	blocked()
	health(t, s, "late", execution.Offline)
	if err := s.Heartbeat(ctx, "late", o.SessionID); err != nil {
		t.Fatal(err)
	}
	health(t, s, "late", execution.Online)
	if _, err := s.Pool.Exec(ctx, "UPDATE workers SET telemetry_received_at=clock_timestamp()-interval '31 seconds'"); err != nil {
		t.Fatal(err)
	}
	if w := health(t, s, "late", execution.Degraded); !w.TelemetryExpired || len(w.HardwareProfile) != 0 {
		t.Fatal(w)
	}
	blocked()
	if err := s.SaveTelemetry(ctx, "late", o.SessionID, []byte("{}")); err != nil {
		t.Fatal(err)
	}
	health(t, s, "late", execution.Online)
	// A recent poller with expired heartbeat must not outrank a healthy caller.
	silence(t, s, "late", 21)
	other := registered(t, s, "other")
	if lease, err := q.Acquire(ctx, other, 30); err != nil || lease == nil {
		t.Fatal(lease, err)
	}
}

func TestNetworkPartitionDoesNotRevokeLease(t *testing.T) {
	ctx := t.Context()
	s := database(t)
	id := submit(t, s, "datasets/input")
	o := registered(t, s, "node")
	lease, err := s.Acquire(ctx, o, 60)
	if err != nil || lease == nil {
		t.Fatal(err)
	}
	health(t, s, "node", execution.Busy)
	peer := registered(t, s, "peer")
	for _, test := range []struct {
		age   int
		state execution.Health
	}{{31, execution.Suspected}, {61, execution.Offline}} {
		silence(t, s, "node", test.age)
		health(t, s, "node", test.state)
		if ok, err := s.ReapOne(ctx); err != nil || ok {
			t.Fatal("premature recovery", err)
		}
		if got, err := s.Acquire(ctx, peer, 60); err != nil || got != nil {
			t.Fatal("duplicate lease", err)
		}
	}
	// Transport recovery within the same registration keeps its lease.
	if err := s.Heartbeat(ctx, "node", o.SessionID); err != nil {
		t.Fatal(err)
	}
	health(t, s, "node", execution.Busy)
	if err := s.Record(ctx, success(lease)); err != nil {
		t.Fatal(err)
	}
	fresh := registered(t, s, "node")
	if err := s.Heartbeat(ctx, "node", o.SessionID); !errors.Is(err, execution.ErrSession) {
		t.Fatal(err)
	}
	check(t, s, id, execution.Succeeded, 1)
	health(t, s, "node", execution.Online)

	submit(t, s, "datasets/expired")
	expired, err := s.Acquire(ctx, fresh, -1)
	if err != nil || expired == nil {
		t.Fatal(err)
	}
	if err := s.Heartbeat(ctx, "node", fresh.SessionID); err != nil {
		t.Fatal(err)
	}
	if err := s.Record(ctx, success(expired)); !errors.Is(err, execution.ErrStale) {
		t.Fatal(err)
	}
	if ok, err := s.ReapOne(ctx); err != nil || !ok {
		t.Fatal(ok, err)
	}
	waitRetry(t, s, expired.TaskID)
	retry, err := s.Acquire(ctx, peer, 30)
	if err != nil || retry == nil || retry.TaskID != expired.TaskID || retry.AttemptID == expired.AttemptID {
		t.Fatal(retry, err)
	}
}

func TestHealthNotificationsAndGracefulDisconnect(t *testing.T) {
	s := database(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	conn, err := s.Pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "LISTEN grid_worker_health"); err != nil {
		t.Fatal(err)
	}
	cluster, err := s.Cluster(ctx)
	if err != nil {
		t.Fatal(err)
	}
	event := func(from, to string) {
		t.Helper()
		for {
			notice, err := conn.Conn().WaitForNotification(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]any
			if err := json.Unmarshal([]byte(notice.Payload), &fields); err != nil {
				t.Fatal(err)
			}
			if fields["cluster_id"] != cluster.ID {
				continue
			}
			if fields["worker_id"] != "desk" || fields["event"] != "worker_health_changed" || fields["health"] != to ||
				from != "" && fields["previous"] != from || strings.Contains(notice.Payload, "session_id") {
				t.Fatal(fields)
			}
			return
		}
	}
	o := registered(t, s, "desk")
	event("", "ONLINE")
	if err := s.Heartbeat(ctx, "desk", o.SessionID); err != nil {
		t.Fatal(err)
	}
	// Change only the grace baseline, forcing the monitor to detect the transition.
	o = registered(t, s, "desk")
	if _, err := s.Pool.Exec(ctx, "UPDATE workers SET registered_at=clock_timestamp()-interval '35 seconds'"); err != nil {
		t.Fatal(err)
	}
	if err := s.RefreshHealth(ctx); err != nil {
		t.Fatal(err)
	}
	event("ONLINE", "SUSPECTED")
	if err := s.Heartbeat(ctx, "desk", o.SessionID); err != nil {
		t.Fatal(err)
	}
	event("SUSPECTED", "ONLINE")
	if err := s.Unregister(ctx, "desk", o.SessionID); err != nil {
		t.Fatal(err)
	}
	event("ONLINE", "OFFLINE")
	if err := s.Heartbeat(ctx, "desk", o.SessionID); !errors.Is(err, execution.ErrSession) {
		t.Fatal(err)
	}
	health(t, s, "desk", execution.Offline)
	registered(t, s, "desk")
	event("OFFLINE", "ONLINE")
}

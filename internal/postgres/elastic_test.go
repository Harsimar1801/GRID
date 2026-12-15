package postgres

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/scheduler"
)

func elasticFixture(t *testing.T, n, seconds int) (AdaptiveQueue, string, scheduler.Offer, *execution.Lease) {
	t.Helper()
	s := database(t)
	q := AdaptiveQueue{s, scheduler.Defaults()}
	q.Policy.PollWindow = time.Minute
	keys := make([]string, n)
	for i := range keys {
		keys[i] = fmt.Sprintf("datasets/p%d", i)
	}
	job := submit(t, s, keys...)
	o := registered(t, s, "original")
	l, err := q.Acquire(t.Context(), o, seconds)
	if err != nil || l == nil {
		t.Fatal(l, err)
	}
	var count int
	if err = s.Pool.QueryRow(t.Context(), `SELECT count(*) FROM pending_routes r JOIN tasks t ON t.id=r.task_id WHERE t.state='pending' AND t.attempts=0 AND t.worker_id IS NULL AND r.worker_id='original'`).Scan(&count); err != nil || count != min(n, scheduler.RouteWindow)-1 {
		t.Fatal(count, err)
	}
	return q, job, o, l
}

func balanceAction(t *testing.T, s Store, l *execution.Lease, want string) {
	t.Helper()
	task, err := s.Task(t.Context(), l.TaskID)
	var d scheduler.Decision
	if err != nil || json.Unmarshal(task.SchedulingDecision, &d) != nil || d.Balance == nil || d.Balance.Action != want || d.Balance.From != "original" || !l.Redistributed {
		t.Fatal(task, d, err)
	}
	if want == "stolen" && (d.Balance.Gain <= 0 || d.Balance.Before <= d.Balance.After) {
		t.Fatal(d)
	}
}

func TestElasticJoinCooldownAndLeave(t *testing.T) {
	q, id, owner, active := elasticFixture(t, 6, 60)
	s, ctx := q.Store, t.Context()
	if err := s.Record(ctx, checkpoint.Report{TaskID: active.TaskID, LeaseID: active.ID, AttemptID: active.AttemptID, FencingToken: active.FencingToken, Started: true}); err != nil {
		t.Fatal(err)
	}
	peer := registered(t, s, "new")
	take := func() *execution.Lease {
		t.Helper()
		l, err := q.Acquire(ctx, peer, 60)
		if err != nil || l == nil {
			t.Fatal(l, err)
		}
		return l
	}
	stolen := take()
	balanceAction(t, s, stolen, "stolen")
	if e, err := s.ETA(ctx, id, time.Minute); err != nil || e.Active != 2 || e.Pending != 4 {
		t.Fatal(e, err)
	}
	if err := s.Record(ctx, success(stolen)); err != nil {
		t.Fatal(err)
	}
	s.Pool.Reset()
	for range 3 {
		if l, err := q.Acquire(ctx, peer, 60); err != nil || l != nil {
			t.Fatal("cooldown bypassed", l, err)
		}
	}
	execFixture(t, s, "UPDATE balance_cooldowns SET changed_at=clock_timestamp()-interval '1 minute'")
	next := take()
	balanceAction(t, s, next, "stolen")
	if err := s.Record(ctx, success(next)); err != nil {
		t.Fatal(err)
	}
	if err := s.Unregister(ctx, owner.WorkerID, owner.SessionID); err != nil {
		t.Fatal(err)
	}
	// Ineligible routes can be released immediately even during cooldown.
	released := take()
	balanceAction(t, s, released, "released")
	task, err := s.Task(ctx, active.TaskID)
	if err != nil || task.State != execution.Running || task.AttemptID == nil || *task.AttemptID != active.AttemptID || task.WorkerID == nil || *task.WorkerID != owner.WorkerID {
		t.Fatal(task, err)
	}
	if err := s.Cancel(ctx, id); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.Pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM pending_routes)+(SELECT count(*) FROM balance_cooldowns)").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestElasticOverloadAndFlapping(t *testing.T) {
	q, id, owner, l := elasticFixture(t, 4, 60)
	s, ctx := q.Store, t.Context()
	p := q.Policy.Elastic
	p.CPUPercent = 80
	p.Cooldown = time.Minute
	if err := s.ConfigureElastic(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := s.Record(ctx, success(l)); err != nil {
		t.Fatal(err)
	}
	for i := range 4 {
		if err := s.SaveTelemetry(ctx, owner.WorkerID, owner.SessionID, []byte(`{"logical_cores":12,"cpu_utilization_percent":81}`)); err != nil {
			t.Fatal(err)
		}
		if err := s.SaveTelemetry(ctx, owner.WorkerID, owner.SessionID, []byte(`{"logical_cores":12,"cpu_utilization_percent":4}`)); err != nil {
			t.Fatal(err)
		}
		if i%2 == 0 {
			if err := s.Unregister(ctx, owner.WorkerID, owner.SessionID); err != nil {
				t.Fatal(err)
			}
			owner = registered(t, s, "original")
		}
		if next, err := q.Acquire(ctx, owner, 60); err != nil || next != nil {
			t.Fatal(next, err)
		}
	}
	if !health(t, s, "original", execution.Online).Overloaded {
		t.Fatal("pressure latch cleared early")
	}
	if e, err := s.ETA(ctx, id, time.Minute); err != nil || e.EligibleSlots != 0 {
		t.Fatal(e, err)
	}
	peer := registered(t, s, "peer")
	next, err := q.Acquire(ctx, peer, 60)
	if err != nil || next == nil {
		t.Fatal(next, err)
	}
	balanceAction(t, s, next, "released")
	execFixture(t, s, "UPDATE workers SET pressure_until=clock_timestamp()-interval '1 second'")
	if next, err := q.Acquire(ctx, owner, 60); err != nil || next == nil {
		t.Fatal("capacity never returned", err)
	}
}

func TestElasticStealRollback(t *testing.T) {
	q, _, _, _ := elasticFixture(t, 3, 60)
	s, ctx := q.Store, t.Context()
	o := registered(t, s, "new")
	execFixture(t, s, `CREATE FUNCTION refuse_lease() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'inject'; END $$;
 CREATE TRIGGER inject AFTER INSERT ON task_attempts FOR EACH ROW EXECUTE FUNCTION refuse_lease()`)
	if l, err := q.Acquire(ctx, o, 60); err == nil || l != nil {
		t.Fatal("claim committed", l, err)
	}
	var routes, pairs, attempts int
	if err := s.Pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM pending_routes),(SELECT count(*) FROM balance_cooldowns),(SELECT count(*) FROM task_attempts)").Scan(&routes, &pairs, &attempts); err != nil || routes != 2 || pairs != 0 || attempts != 1 {
		t.Fatal(routes, pairs, attempts, err)
	}
	execFixture(t, s, "DROP TRIGGER inject ON task_attempts")
	if l, err := q.Acquire(ctx, o, 60); err != nil || l == nil {
		t.Fatal(l, err)
	}
}

func TestElasticDuringETAWrite(t *testing.T) {
	q, id, _, active := elasticFixture(t, 4, 60)
	s, ctx := q.Store, t.Context()
	peer := registered(t, s, "peer")
	// Pause the sampler after its history insert has taken a foreign-key
	// reference to this job. Execution writers must still serialize with
	// each other while remaining able to see and lock this job.
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "INSERT INTO eta_history(job_id,sample) VALUES($1,'{}')", id); err != nil {
		t.Fatal(err)
	}
	l, err := q.Acquire(ctx, peer, 60)
	if err != nil || l == nil {
		t.Fatal("ETA write hid pending work", err)
	}
	silence(t, s, "original", 90)
	if err = s.ObserveRecovery(ctx); err != nil {
		t.Fatal(err)
	}
	if events := history(t, s, id, "lease_retained"); events[0].TaskID != active.TaskID {
		t.Fatal(events)
	}
}

func TestElasticBoundedRoutesAndDisable(t *testing.T) {
	q, _, _, _ := elasticFixture(t, scheduler.RouteWindow+10, 60)
	ctx := t.Context()
	q.Policy.Elastic.Enabled = false
	if err := q.Store.ConfigureElastic(ctx, q.Policy.Elastic); err != nil {
		t.Fatal(err)
	}
	peer := registered(t, q.Store, "peer")
	l, err := q.Acquire(ctx, peer, 60)
	if err != nil || l == nil || l.Redistributed {
		t.Fatal(l, err)
	}
	row, err := q.Store.Task(ctx, l.TaskID)
	var d scheduler.Decision
	if err != nil || json.Unmarshal(row.SchedulingDecision, &d) != nil || d.Balance != nil {
		t.Fatal(d, err)
	}
	var n int
	if err = q.Store.Pool.QueryRow(ctx, "SELECT count(*) FROM pending_routes").Scan(&n); err != nil || n != scheduler.RouteWindow-2 {
		t.Fatal(n, err)
	}
}

func TestElasticCooldownSkipsToNextJob(t *testing.T) {
	q, first, _, _ := elasticFixture(t, 5, 60)
	s, ctx := q.Store, t.Context()
	peer := registered(t, s, "peer")
	l, err := q.Acquire(ctx, peer, 60)
	if err != nil || l == nil {
		t.Fatal(l, err)
	}
	if err = s.Record(ctx, success(l)); err != nil {
		t.Fatal(err)
	}
	lower := submit(t, s, "datasets/later")
	l, err = q.Acquire(ctx, peer, 60)
	if err != nil || l == nil {
		t.Fatal(l, err)
	}
	task, err := s.Task(ctx, l.TaskID)
	if err != nil || task.JobID != lower {
		t.Fatal(task, err)
	}
	check(t, s, first, execution.Running, 1)
}

func TestElasticConcurrentRecovery(t *testing.T) {
	q, id, owner, lost := elasticFixture(t, 5, -1)
	s, ctx := q.Store, t.Context()
	if err := s.Unregister(ctx, owner.WorkerID, owner.SessionID); err != nil {
		t.Fatal(err)
	}
	peer := registered(t, s, "peer")
	var wg sync.WaitGroup
	claims := make(chan *execution.Lease, 8)
	for range 8 {
		wg.Go(func() {
			if _, err := s.ReapOne(ctx); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			l, err := q.Acquire(ctx, peer, 60)
			if err != nil {
				t.Error(err)
			}
			if l != nil {
				claims <- l
			}
		})
	}
	wg.Wait()
	if _, err := s.ReapOne(ctx); err != nil {
		t.Fatal(err)
	}
	if len(claims) == 0 {
		l, err := q.Acquire(ctx, peer, 60)
		if err != nil || l == nil {
			t.Fatal(err)
		}
		claims <- l
	}
	if len(claims) != 1 {
		t.Fatal("duplicate claim", len(claims))
	}
	current := <-claims
	if current.TaskID == lost.TaskID {
		t.Fatal("stole expired assignment before recovery")
	}
	if err := s.Record(ctx, success(lost)); !errors.Is(err, execution.ErrStale) {
		t.Fatal(err)
	}
	waitRetry(t, s, lost.TaskID)
	for range 5 {
		if err := s.Record(ctx, success(current)); err != nil {
			t.Fatal(err)
		}
		if current.TaskID == lost.TaskID {
			if !current.Redistributed || current.ID == lost.ID {
				t.Fatal("lost retry fence")
			}
			break
		}
		var err error
		current, err = q.Acquire(ctx, peer, 60)
		if err != nil || current == nil {
			t.Fatal(err)
		}
	}
	check(t, s, id, execution.Succeeded, 5)
}

func TestFairDispatchPersists(t *testing.T) {
	q, _, _, first := elasticFixture(t, 2, 60)
	if err := q.Store.Record(t.Context(), success(first)); err != nil {
		t.Fatal(err)
	}
	b := registered(t, q.Store, "overdue")
	execFixture(t, q.Store, "UPDATE workers SET last_poll_at=now(), waiting_since=now()-interval '1 minute' WHERE id='overdue'")
	l, err := q.Acquire(t.Context(), b, 60)
	if err != nil || l == nil {
		t.Fatal("hint defeated overdue poll", err)
	}
	balanceAction(t, q.Store, l, "fair")
}

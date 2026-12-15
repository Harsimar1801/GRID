package postgres

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"sync"
	"testing"

	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/dataset"
)

func TestUpgradeFromInitialWithLiveLease(t *testing.T) {
	db := emptySchema(t)
	ctx := t.Context()
	initial, err := scripts.ReadFile("migrations/001_initial.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, string(initial)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `CREATE TABLE grid_migrations(name text PRIMARY KEY,checksum text NOT NULL,applied_at timestamptz DEFAULT now())`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "INSERT INTO grid_migrations(name,checksum) VALUES ('001_initial.sql',$1)", fmt.Sprintf("%x", sha256.Sum256(initial))); err != nil {
		t.Fatal(err)
	}
	var l execution.Lease
	var job string
	err = db.QueryRow(ctx, `WITH j AS (INSERT INTO jobs(adapter,state) VALUES('dataset.lines.v1','running') RETURNING id)
 INSERT INTO tasks(job_id,input_key,state,attempts,worker_id,lease_id,expires_at)
 SELECT id,'datasets/a','running',1,'legacy',gen_random_uuid(),now()+interval '1 second' FROM j
 RETURNING job_id,id,lease_id`).Scan(&job, &l.TaskID, &l.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	s := Store{db}
	workers, err := s.Workers(ctx)
	if err != nil || len(workers) != 1 || workers[0].LeftAt == nil || workers[0].CPU != nil {
		t.Fatal(workers, err)
	}
	if err := db.QueryRow(ctx, "SELECT attempt_id,attempts FROM tasks WHERE id=$1", l.TaskID).Scan(&l.AttemptID, &l.FencingToken); err != nil {
		t.Fatal(err)
	}
	if err := s.Record(ctx, success(&l)); !errors.Is(err, execution.ErrStale) {
		t.Fatal("unbound legacy attempt", err)
	}
	if _, err := db.Exec(ctx, "SELECT pg_sleep(greatest(0,extract(epoch FROM expires_at-clock_timestamp())::float8)+0.01) FROM tasks WHERE id=$1", l.TaskID); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.ReapOne(ctx); !ok || err != nil {
		t.Fatal(ok, err)
	}
	waitRetry(t, s, l.TaskID)
	next := claim(t, s, "replacement", 60)
	if next.FencingToken != 2 || next.TaskID != l.TaskID {
		t.Fatal("lost fence on upgrade")
	}
	if err := s.Record(ctx, success(next)); err != nil {
		t.Fatal(err)
	}
	check(t, s, job, execution.Succeeded, 1)
}

func TestSessionFencingAndConcurrentClaims(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	id := submit(t, s, "datasets/a", "datasets/b")
	first := registered(t, s, "desk")
	current := registered(t, s, "desk")
	if err := s.Unregister(ctx, "desk", first.SessionID); !errors.Is(err, execution.ErrSession) {
		t.Fatal(err)
	}
	wrong := current
	wrong.MemoryMiB++
	for _, o := range []scheduler.Offer{wrong, first} {
		if _, err := s.Acquire(ctx, o, 60); !errors.Is(err, execution.ErrSession) {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	leases := make(chan *execution.Lease, 12)
	for range 12 {
		wg.Go(func() {
			l, err := s.Acquire(ctx, current, 60)
			if err != nil {
				t.Error(err)
			}
			if l != nil {
				leases <- l
			}
		})
	}
	wg.Wait()
	if len(leases) != 1 {
		t.Fatalf("got %d leases", len(leases))
	}
	for range 2 {
		if err := s.Unregister(ctx, "desk", current.SessionID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Acquire(ctx, current, 60); !errors.Is(err, execution.ErrSession) {
		t.Fatal(err)
	}
	if err := s.Record(ctx, success(<-leases)); !errors.Is(err, execution.ErrStale) {
		t.Fatal(err)
	}
	check(t, s, id, execution.Running, 0)
}

func TestConcurrentCancelAndReport(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	for range 10 {
		id := submit(t, s, "datasets/a")
		l := claim(t, s, "pc", 60)
		result := make(chan error, 1)
		go func() { result <- s.Record(ctx, success(l)) }()
		cancelErr := s.Cancel(ctx, id)
		reportErr := <-result
		switch {
		case cancelErr == nil && errors.Is(reportErr, execution.ErrStale):
			check(t, s, id, execution.Cancelled, 0)
		case errors.Is(cancelErr, execution.ErrTerminal) && reportErr == nil:
			check(t, s, id, execution.Succeeded, 1)
		default:
			t.Fatal(cancelErr, reportErr)
		}
	}
}

func TestSubmitRollsBack(t *testing.T) {
	s := database(t)
	p := workload.Partition{Adapter: dataset.Name, Input: "datasets/repeated"}
	if _, err := s.Submit(t.Context(), []workload.Partition{p, p}); err == nil {
		t.Fatal("expected constraint error")
	}
	var n int
	if err := s.Pool.QueryRow(t.Context(), "SELECT (SELECT count(*) FROM jobs)+(SELECT count(*) FROM tasks)").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

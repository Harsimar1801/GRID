package postgres

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/workload/dataset"
)

func emptySchema(t *testing.T) *pgxpool.Pool {
	url := os.Getenv("GRID_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set GRID_TEST_DATABASE_URL for PostgreSQL integration")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	base, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(base.Close)
	name := "test_" + uuid.New().String()[:8]
	if _, err := base.Exec(ctx, "CREATE SCHEMA "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := base.Exec(ctx, "DROP SCHEMA "+name+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	scoped := cfg.Copy()
	scoped.ConnConfig.RuntimeParams["search_path"] = name
	db, err := pgxpool.NewWithConfig(ctx, scoped)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}

func database(t *testing.T) Store {
	db := emptySchema(t)
	for range 2 {
		if err := Migrate(t.Context(), db); err != nil {
			t.Fatal(err)
		}
	}
	return Store{db}
}

func submit(t *testing.T, s Store, keys ...string) string {
	t.Helper()
	parts, err := (dataset.Lines{}).Plan(keys)
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.Submit(t.Context(), parts)
	if err != nil {
		t.Fatal(err)
	}
	return id
}
func registered(t *testing.T, s Store, id string) scheduler.Offer {
	t.Helper()
	o := scheduler.Offer{WorkerID: id, CPU: 1, MemoryMiB: 128}
	session, _, err := s.Register(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	o.SessionID = session
	return o
}
func claim(t *testing.T, s Store, id string, secs int) *execution.Lease {
	t.Helper()
	l, err := s.Acquire(t.Context(), registered(t, s, id), secs)
	if err != nil || l == nil {
		t.Fatalf("claim %s: %+v %v", id, l, err)
	}
	return l
}
func success(l *execution.Lease) checkpoint.Report {
	v := int64(2)
	return checkpoint.Report{TaskID: l.TaskID, LeaseID: l.ID, AttemptID: l.AttemptID, FencingToken: l.FencingToken, Value: &v}
}
func check(t *testing.T, s Store, id string, state execution.State, done int32) {
	t.Helper()
	j, err := s.Inspect(t.Context(), id)
	if err != nil || j.State != state || j.Completed != done || j.Lines != int64(done)*2 {
		t.Fatalf("job %+v err %v", j, err)
	}
}

func TestCheckpointAndRecovery(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	id := submit(t, s, "datasets/a", "datasets/b")
	check(t, s, id, execution.Queued, 0)
	o := registered(t, s, "a")
	first, err := s.Acquire(ctx, o, 60)
	if err != nil || first == nil {
		t.Fatal(err)
	}
	if l, err := s.Acquire(ctx, o, 60); l != nil || err != nil {
		t.Fatal("duplicate worker slot", l, err)
	}
	if err := s.Record(ctx, success(first)); err != nil {
		t.Fatal(err)
	}
	check(t, s, id, execution.Running, 1)
	lost := claim(t, s, "b", -1)
	if err := s.Record(ctx, success(lost)); !errors.Is(err, execution.ErrStale) {
		t.Fatal(err)
	}
	if ok, err := s.ReapOne(ctx); !ok || err != nil {
		t.Fatal(ok, err)
	}
	waitRetry(t, s, lost.TaskID)
	next := claim(t, s, "c", 60)
	if next.TaskID != lost.TaskID || next.ID == lost.ID {
		t.Fatal("lease not rotated")
	}
	if err := s.Record(ctx, success(lost)); !errors.Is(err, execution.ErrStale) {
		t.Fatal(err)
	}
	if err := s.Record(ctx, success(next)); err != nil {
		t.Fatal(err)
	}
	if err := s.Record(ctx, success(next)); err != nil {
		t.Fatal(err)
	}
	check(t, s, id, execution.Succeeded, 2)
	if _, err := s.Pool.Exec(ctx, "UPDATE jobs SET state='running' WHERE id=$1", id); err == nil {
		t.Fatal("terminal job reopened")
	}
	if _, err := s.Pool.Exec(ctx, "UPDATE tasks SET result=3 WHERE job_id=$1", id); err == nil {
		t.Fatal("checkpoint overwritten")
	}
	rows, err := s.Recent(ctx)
	if err != nil || len(rows) != 1 || rows[0].Lines != 4 {
		t.Fatal(rows, err)
	}
}

func TestRetryBudgetAndSiblingFencing(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	id := submit(t, s, "datasets/a", "datasets/b")
	sibling := claim(t, s, "other", 60)
	for attempt := range 3 {
		l := claim(t, s, "retry", 60)
		if err := s.Record(ctx, checkpoint.Report{TaskID: l.TaskID, LeaseID: l.ID, AttemptID: l.AttemptID, FencingToken: l.FencingToken, Retryable: true}); err != nil {
			t.Fatal(err)
		}
		if attempt < 2 {
			waitRetry(t, s, l.TaskID)
		}
	}
	check(t, s, id, execution.Failed, 0)
	if err := s.Record(ctx, success(sibling)); !errors.Is(err, execution.ErrStale) {
		t.Fatal(err)
	}
	if l, err := s.Acquire(ctx, registered(t, s, "x"), 60); l != nil || err != nil {
		t.Fatal(l, err)
	}
}

func TestConcurrentClaimAndCommit(t *testing.T) {
	s := database(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	id := submit(t, s, "datasets/a", "datasets/b", "datasets/c", "datasets/d")
	var wg sync.WaitGroup
	for range 8 {
		o := registered(t, s, uuid.NewString())
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				l, err := s.Acquire(ctx, o, 60)
				if err != nil {
					t.Error(err)
					return
				}
				if l != nil {
					if err := s.Record(ctx, success(l)); err != nil {
						t.Error(err)
					}
					return
				}
				j, err := s.Inspect(ctx, id)
				if err != nil {
					t.Error(err)
					return
				}
				if j.State == execution.Succeeded {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
		}()
	}
	wg.Wait()
	check(t, s, id, execution.Succeeded, 4)
}

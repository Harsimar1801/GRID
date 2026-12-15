package postgres

import (
	"context"
	"fmt"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/scheduler"
)

// Exercise the durable queue without network, adaptive scoring or containers.
// All pollers contend on one parent. A nil lease is a normal skipped lock.
func TestPerformanceQueue(t *testing.T) {
	if os.Getenv("GRID_PERF_STAGES") != "true" {
		t.Skip("set GRID_PERF_STAGES=true for the PostgreSQL contention probe")
	}
	for _, n := range []int{1, 4} {
		t.Run(fmt.Sprintf("pollers-%d", n), func(t *testing.T) {
			s := database(t)
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			const count = 64
			keys := make([]string, count)
			for i := range keys {
				keys[i] = fmt.Sprintf("datasets/perf-%d", i)
			}
			job := submit(t, s, keys...)
			if _, err := s.Pool.Exec(ctx, "ANALYZE tasks"); err != nil {
				t.Fatal(err)
			}
			rows, err := s.Pool.Query(ctx, "EXPLAIN (ANALYZE,BUFFERS) SELECT id,coalesce(input_bytes,16777216),state='pending' FROM tasks WHERE job_id=$1 AND (state='pending' OR (state='retrying' AND retry_at<=clock_timestamp())) ORDER BY attempts,id LIMIT 1", job)
			if err != nil {
				t.Fatal(err)
			}
			for rows.Next() {
				var line string
				if err = rows.Scan(&line); err != nil {
					t.Fatal(err)
				}
				t.Log(line)
			}
			if err = rows.Err(); err != nil {
				t.Fatal(err)
			}
			offers := make([]scheduler.Offer, n)
			for i := range offers {
				offers[i] = registered(t, s, fmt.Sprintf("poller-%d", i))
			}
			var mu sync.Mutex
			var wg sync.WaitGroup
			seen := make(map[string]bool)
			var latency []time.Duration
			empty := 0
			start := time.Now()
			for _, offer := range offers {
				wg.Go(func() {
					for ctx.Err() == nil {
						mu.Lock()
						done := len(seen) == count
						mu.Unlock()
						if done {
							return
						}
						begin := time.Now()
						l, err := s.Acquire(ctx, offer, 60)
						elapsed := time.Since(begin)
						if err != nil {
							t.Error(err)
							cancel()
							return
						}
						if l == nil {
							mu.Lock()
							empty++
							mu.Unlock()
							time.Sleep(time.Millisecond)
							continue
						}
						mu.Lock()
						duplicate := seen[l.TaskID]
						seen[l.TaskID] = true
						latency = append(latency, elapsed)
						mu.Unlock()
						if duplicate {
							t.Error("duplicate claim")
							cancel()
							return
						}
						if err = s.Record(ctx, success(l)); err != nil {
							t.Error(err)
							cancel()
							return
						}
					}
				})
			}
			wg.Wait()
			elapsed := time.Since(start)
			if len(latency) != count || ctx.Err() != nil {
				t.Fatal(len(latency), ctx.Err())
			}
			check(t, s, job, execution.Succeeded, count)
			slices.Sort(latency)
			t.Logf("queue pollers=%d claims=%d empty=%d p50=%v p95=%v completed/s=%.2f", n, count, empty, latency[(count-1)/2], latency[(95*count+99)/100-1], count/elapsed.Seconds())
		})
	}
}

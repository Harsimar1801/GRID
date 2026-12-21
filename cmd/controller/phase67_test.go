package main

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"grid.local/grid/internal/config"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/worker"
	"grid.local/grid/internal/workload/sciencejob"
)

// Pause a shard only after its prefix is durable. The sibling must commit
// before the controller goes away, leaving enough state to detect rework.
func TestPhase67ConcurrentGraphsRestart(t *testing.T) {
	image := os.Getenv("GRID_TEST_SCIENTIFIC_IMAGE")
	if image == "" || os.Getenv("GRID_TEST_IMAGE_ID") == "" {
		t.Skip("requires reviewed scientific and dataset images")
	}
	seed := uint32(86)
	var a *sciencejob.Approval
	ctx, b, nodes := runtimeGraphFixture(t, runtimeprofile.Scientific, image, func(c *config.Config, owner string, p runtimeprofile.Placement, version string) {
		a = &sciencejob.Approval{Placement: p, Worker: owner, Image: image, Version: version, CPU: 100, RAM: 512, Seconds: 40, Operation: sciencejob.Operation{MonteCarlo: &sciencejob.MonteCarlo{Samples: 2700013, Seed: &seed}}, Parallel: &sciencejob.Parallel{Replicas: 2}}
		c.ScientificApproval = a
	}, func(w *worker.Agent, c *sandbox.RuntimeCache) {
		w.Scientific = &sandbox.Scientific{Cache: c, Approval: a}
	})
	waitPhase65Ready(t, ctx, b, a.ID())
	submit := func(mode string) string {
		return submitPhase65(t, b, mode, "scientific", "grid.scientific", a.ID(), sciencejob.InputKind, a.ID())
	}
	for _, n := range nodes {
		n.checkpointOnly.Store(true)
		n.gate.Store(true)
	}
	first := submit("parallel")
	lost := ""
	select {
	case lost = <-nodes[0].hit:
	case <-ctx.Done():
		t.Fatal("missing first checkpoint")
	}
	select {
	case <-nodes[1].hit:
	case <-ctx.Done():
		t.Fatal("no simultaneous checkpoint")
	}
	second := submit("parallel")
	close(nodes[1].release)
	var sibling, success string
	for {
		var concurrent bool
		if e := b.db.Pool.QueryRow(ctx, `SELECT coalesce(committed.id::text,''),coalesce(committed.attempt_id::text,''),
          EXISTS(SELECT FROM tasks WHERE job_id=$2 AND state='running')
          FROM jobs j LEFT JOIN tasks committed ON committed.job_id=j.id AND committed.state='completed'
          WHERE j.id=$1`, first, second).Scan(&sibling, &success, &concurrent); e != nil {
			t.Fatal(e)
		}
		if concurrent && success != "" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	// Keep both jobs live across the restart.
	nodes[0].cancel()
	<-nodes[0].done
	b.stop()
	b.live = start(t, b.cfg)
	for _, job := range []string{first, second} {
		tasks := waitMediaJob(t, ctx, b.live, job, 3)
		raw, _ := mediaRequest(t, ctx, b.live, "GET", "/v1/tasks/"+tasks[2].ID+"/result", "", nil, 200)
		r, err := sciencejob.ParseResult(raw)
		if err != nil || r.Approval != a.ID() || len(r.Values) != 2 || !a.VerifyHits(r.Values[1]) || r.Values[0] != 4*r.Values[1]/2700013 {
			t.Fatal("aggregate", err, r)
		}
		graph, _ := mediaRequest(t, ctx, b.live, "GET", "/v1/jobs/"+job+"/application", "", nil, 200)
		var view struct {
			Completed int
			Result    sciencejob.Result
		}
		if json.Unmarshal(graph, &view) != nil || view.Completed != 3 || len(view.Result.Values) != 2 || view.Result.Values[1] != r.Values[1] {
			t.Fatal("graph mismatch")
		}
		var successes, unique int
		var ordered bool
		err = b.db.Pool.QueryRow(ctx, `SELECT count(*),count(distinct a.task_id),max(a.ended_at) FILTER(WHERE t.input_ordinal<2)<=min(a.leased_at) FILTER(WHERE t.input_ordinal=2)
  FROM tasks t JOIN task_attempts a ON a.task_id=t.id JOIN result_receipts r ON r.attempt_id=a.id
  WHERE t.job_id=$1 AND a.outcome='success' AND r.digest=sha256(a.structured_result)`, job).Scan(&successes, &unique, &ordered)
		if err != nil || successes != 3 || unique != 3 || !ordered {
			t.Fatal("invalid history", err, successes, unique, ordered)
		}
		t.Logf("DAG %s verified %v, %d ordered receipts", job, r.Values, successes)
	}
	phase65Reassigned(t, ctx, b, lost, nodes[1].name)
	var preserved, restored bool
	if err := b.db.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM tasks WHERE id=$1 AND attempts=1 AND attempt_id=$2),EXISTS(SELECT FROM simulation_checkpoints WHERE task_id=$3 AND restored)`, sibling, success, lost).Scan(&preserved, &restored); err != nil || !preserved || !restored {
		t.Fatal("recovery", err, preserved, restored)
	}
}

func TestPhase67AdaptiveMatrix(t *testing.T) {
	image := os.Getenv("GRID_TEST_SCIENTIFIC_IMAGE")
	if image == "" || os.Getenv("GRID_TEST_IMAGE_ID") == "" {
		t.Skip("requires reviewed scientific and dataset images")
	}
	var a *sciencejob.Approval
	ctx, b, _ := runtimeGraphFixture(t, runtimeprofile.Scientific, image, func(c *config.Config, owner string, p runtimeprofile.Placement, version string) {
		m := &sciencejob.Multiply{Left: [][]float64{{1, 2, 3}, {4, 5, 6}, {7, 8, 9}}, Right: [][]float64{{2, 0}, {1, 3}, {4, 5}}}
		a = &sciencejob.Approval{Placement: p, Worker: owner, Image: image, Version: version, CPU: 100, RAM: 512, Seconds: 40, Operation: sciencejob.Operation{Multiply: m}, Parallel: &sciencejob.Parallel{Rows: 2, Columns: 2}}
		c.ScientificApproval = a
	}, func(w *worker.Agent, c *sandbox.RuntimeCache) {
		w.Scientific = &sandbox.Scientific{Cache: c, Approval: a}
	})
	waitPhase65Ready(t, ctx, b, a.ID())
	for _, mode := range []string{"auto", "parallel"} {
		count := 1
		if mode == "parallel" {
			count = 5
		}
		started := time.Now()
		job := submitPhase65(t, b, mode, "scientific", "grid.scientific", a.ID(), sciencejob.InputKind, a.ID())
		tasks := waitMediaJob(t, ctx, b.live, job, count)
		elapsed := time.Since(started)
		raw, _ := mediaRequest(t, ctx, b.live, "GET", "/v1/tasks/"+tasks[count-1].ID+"/result", "", nil, 200)
		if _, err := a.Verify(raw); err != nil {
			t.Fatal(err)
		}
		var decision scheduler.Decision
		if err := json.Unmarshal(tasks[count-1].SchedulingDecision, &decision); err != nil || decision.Runtime == nil || decision.Runtime.Edges != count-1 || count > 1 && decision.InputBytes <= 0 {
			t.Fatal("missing fan-in price", err, decision)
		}
		t.Logf("matrix mode=%s tasks=%d elapsed=%s sink inputs=%v B", mode, count, elapsed, decision.InputBytes)
	}
}

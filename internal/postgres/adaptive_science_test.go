package postgres

import (
	"encoding/json"
	"errors"
	"testing"

	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/workload/sciencejob"
	"grid.local/grid/internal/workload/videojob"
)

func phase67Simulation() *sciencejob.Approval {
	seed := uint32(42)
	return &sciencejob.Approval{Placement: recoveryBuild().Placement, Worker: "original", Image: recoveryBuild().Image, Version: "2.3.5+scipy1.16.3", CPU: 50, RAM: 512, Seconds: 30, Operation: sciencejob.Operation{MonteCarlo: &sciencejob.MonteCarlo{Samples: 524288, Seed: &seed}}, Parallel: &sciencejob.Parallel{Replicas: 2}}
}

func TestPhase67AutoCosts(t *testing.T) {
	a := phase67Simulation()
	peer := videojob.Worker{CPU: 1, Memory: 512, Network: 1 << 20, RTT: .01}
	peers := []videojob.Worker{peer, peer}
	if !splitWorthwhile(a, peers, 10, 4, 1) || splitWorthwhile(a, peers, 3.25, 3, .6) || splitWorthwhile(a, peers[:1], 10, 4, 1) || splitWorthwhile(a, peers, 10, 0, 0) {
		t.Fatal("wrong plan")
	}
	peers[0].RTT = 3
	if splitWorthwhile(a, peers, 10, 4, 1) {
		t.Fatal("ignored slow link")
	}
	peers[0].Memory = 256
	if splitWorthwhile(a, peers, 100, 4, 1) {
		t.Fatal("ignored RAM limit")
	}
}

func TestPhase67AutoReplayAndSeedVerification(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	a := phase67Simulation()
	p := execution.Policy{IdempotencyKey: "fixed-auto", MaxAttempts: 2, SideEffectFree: true}
	job, e := s.SubmitAdaptiveScience(ctx, a, p)
	if e != nil {
		t.Fatal(e)
	}
	tasks, e := s.Tasks(ctx, job)
	if e != nil || len(tasks) != 1 {
		t.Fatal("expected one task", e)
	}
	o := runtimeOffer(t, s, a.Worker, a.ID())
	reportFixture(t, s, o, "scientific", a.Image, a.Version, false)
	r := startRuntime(t, s, o, 60)
	zero := int64(0)
	r.Value = &zero
	for _, hits := range []float64{411617, 411618, 411618} {
		r.Structured, _ = json.Marshal(sciencejob.Result{Approval: a.ID(), Adapter: sciencejob.Name, Operation: "monte_carlo", Values: []float64{4 * hits / 524288, hits}})
		err := s.Record(ctx, r)
		if hits == 411617 && !errors.Is(err, execution.ErrStale) || hits == 411618 && err != nil {
			t.Fatal("seed check or replay", hits, err)
		}
	}
	p.MinCPU, p.MinRAM = a.CPU, a.RAM
	// Force the other plan as though fleet/history had changed.
	if again, e := s.submitRuntimeGraph(ctx, sciencejob.GraphKind, sciencejob.Name, a.ID(), a.ID(), a.Bytes(), a.Shards(), p, "auto"); e != nil || again != job {
		t.Fatal("duplicate auto job", again, e)
	}
	if _, e := s.SubmitScienceGraph(ctx, a, p); !errors.Is(e, execution.ErrIdempotency) {
		t.Fatal("confused explicit mode", e)
	}
	a.Parallel = nil
	if _, e := s.SubmitAdaptiveScience(ctx, a, p); e == nil {
		t.Fatal("no approved shards")
	}
}

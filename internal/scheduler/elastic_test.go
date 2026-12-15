package scheduler

import (
	"fmt"
	"testing"
	"time"
)

func TestElasticCostAndLimits(t *testing.T) {
	policy := Defaults()
	donor, peer := sampleWorker("slow"), sampleWorker("new")
	donor.Throughput = 4 * MiB
	peer.Throughput = 128 * MiB
	donor.Queued = 1
	donor.BusySeconds = 2
	task := Task{CPU: .1, RAM: 64, Remaining: 1}
	for name, change := range map[string]func(*Worker){
		"slow_network": func(w *Worker) { w.Network = MiB },
		"slow_cpu":     func(w *Worker) { w.Throughput = MiB },
		"incompatible": func(w *Worker) { w.Compatible = false },
		"overload":     func(w *Worker) { w.Overloaded = true },
		"slot":         func(w *Worker) { w.Slots = 0 },
		"busy":         func(w *Worker) { w.Queued = 1 },
		"host_memory":  func(w *Worker) { w.FreeRAM = 50 },
		"ram_limit":    func(w *Worker) { w.RAM = 32 },
		"cpu_limit":    func(w *Worker) { w.CPU = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			w := peer
			change(&w)
			plan, err := policy.Dispatch(time.Time{}, peer.ID, task, []Pending{{"x", donor.ID, 64 * MiB, false}}, []Worker{w, donor})
			if err != nil || plan.TaskID != "" {
				t.Fatal(plan, err)
			}
		})
	}
	poll := func(cool bool) Placement {
		t.Helper()
		d, err := policy.Dispatch(time.Time{}, peer.ID, task, []Pending{{"x", donor.ID, 64 * MiB, cool}}, []Worker{peer, donor})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := poll(false)
	if d.TaskID != "x" || d.Decision.Balance.Action != "stolen" || d.Decision.Balance.Gain <= 0 || d.Decision.Balance.Transfer != 2 {
		t.Fatal(d)
	}
	if poll(true).TaskID != "" {
		t.Fatal("ignored cooldown")
	}
	policy.Elastic.MinGain = time.Minute
	if poll(false).TaskID != "" {
		t.Fatal("ignored minimum benefit")
	}
	policy.Elastic.MinGain = time.Millisecond
	policy.Elastic.MinPercent = 100
	if poll(false).TaskID != "" {
		t.Fatal("ignored relative benefit")
	}
}

func TestElasticHeterogeneousRoutes(t *testing.T) {
	slow, fast := sampleWorker("a"), sampleWorker("b")
	slow.Throughput = 2 * MiB
	fast.Throughput = 32 * MiB
	requests := make([]Pending, 20)
	for i := range requests {
		requests[i] = Pending{ID: fmt.Sprint(i), Bytes: 16 * MiB}
	}
	for _, fleet := range [][]Worker{{slow, fast}, {fast, slow}} {
		result, err := Defaults().Dispatch(time.Time{}, fast.ID, Task{CPU: .1, RAM: 64, Remaining: 20, MeanSiblingBytes: 16 * MiB}, requests, fleet)
		if err != nil || len(result.Routes) != 19 {
			t.Fatal(result, err)
		}
		fastCount := 0
		for _, r := range result.Routes {
			if r.Worker == fast.ID {
				fastCount++
			}
		}
		if fastCount < 15 || fastCount == 19 {
			t.Fatal("bad split", fastCount)
		}
	}
}

// Replay the same 24 partitions and poll opportunities. The static baseline
// keeps its original preferences. The second worker arrives at t=10s.
func scalingTrace(elastic bool) (float64, int) {
	p := Defaults()
	a, b := sampleWorker("original"), sampleWorker("arrival")
	a.Throughput, b.Throughput = 8*MiB, 32*MiB
	a.Network, b.Network = 64*MiB, 64*MiB
	a.Reliability, b.Reliability = 1, 1
	workers := []Worker{a, b}
	pending := make([]Pending, 24)
	for i := range pending {
		pending[i] = Pending{ID: fmt.Sprint(i), Preferred: a.ID, Bytes: 32 * MiB}
	}
	poll := [2]float64{0, 10}
	finish := [2]float64{}
	until := 0.0
	steals := 0
	for len(pending) > 0 {
		who := 0
		if poll[1] < poll[0] {
			who = 1
		}
		now := poll[who]
		if !elastic && who == 1 {
			poll[who] += 2
			continue
		}
		for i := range workers {
			workers[i].Queued = 0
			workers[i].BusySeconds = max(0, finish[i]-now)
			if finish[i] > now {
				workers[i].Queued = 1
			}
		}
		for i := range pending {
			pending[i].Cooling = now < until
		}
		fleet := workers
		if now < 10 {
			fleet = workers[:1]
		}
		plan, err := p.Dispatch(time.UnixMilli(int64(now*1000)), workers[who].ID, Task{CPU: .1, RAM: 64, Remaining: len(pending)}, pending, fleet)
		if err != nil {
			panic(err)
		}
		if plan.TaskID == "" {
			poll[who] += 2
			continue
		}
		if plan.Decision.Balance.Action == "stolen" {
			steals++
			until = now + p.Elastic.Cooldown.Seconds()
		}
		cost, _ := workers[who].service(pending[0].Bytes)
		finish[who] = now + cost
		poll[who] = finish[who]
		// Every partition in this trace is identical.
		pending = pending[1:]
	}
	return max(finish[0], finish[1]), steals
}

func TestElasticJoinTrace(t *testing.T) {
	base, _ := scalingTrace(false)
	elastic, n := scalingTrace(true)
	if base != 114 || n == 0 || elastic >= base {
		t.Fatal(base, elastic, n)
	}
}

func BenchmarkElasticScaling(b *testing.B) {
	for _, enabled := range []bool{false, true} {
		name := "static"
		if enabled {
			name = "elastic"
		}
		b.Run(name, func(b *testing.B) {
			var seconds float64
			var steals int
			for b.Loop() {
				seconds, steals = scalingTrace(enabled)
			}
			b.ReportMetric(seconds, "simulated-s/job")
			b.ReportMetric(float64(steals), "steals/job")
		})
	}
}

func TestFairDispatchAndHeadroom(t *testing.T) {
	p := Defaults()
	now := time.Unix(500, 0)
	a, b := sampleWorker("a"), sampleWorker("b")
	b.WaitingSince = now.Add(-time.Minute)
	task := Task{CPU: .1, RAM: 64, Bytes: 1024, Remaining: 1}
	head := []Pending{{ID: "x", Preferred: "a", Bytes: 1024}}
	for _, strategy := range []Strategy{RoundRobin, Weighted, LeastLoaded, CompletionTime} {
		p.Strategy = strategy
		fleet := []Worker{a, b}
		for _, id := range []string{"a", "b"} {
			d, err := p.Dispatch(now, id, task, head, fleet)
			if err != nil || id == "a" && d.TaskID != "" || id == "b" && (d.TaskID != "x" || !d.Decision.Fairness || d.Decision.Scored != 2) {
				t.Fatal(strategy, id, d, err)
			}
		}
		head[0].Cooling = true
		if d, _ := p.Dispatch(now, "b", task, head, fleet); d.TaskID != "" {
			t.Fatal("ignored pair cooldown")
		}
		head[0].Cooling = false
		fleet[1].Network = MiB
		if d, _ := p.Dispatch(now, "b", task, head, fleet); d.TaskID != "" {
			t.Fatal("costly handoff")
		}
	}
	b.WaitingSince = time.Time{}
	a.FreeCPU = .1
	task.Bytes = 16 * MiB
	d, err := p.Choose(now, task, []Worker{a, b})
	want, _ := b.service(task.Bytes)
	if err != nil || d.Worker != "b" || d.Seconds != want {
		t.Fatal(d, err)
	}
}

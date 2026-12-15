package scheduler

import (
	"fmt"
	"math"
	"slices"
	"testing"
	"time"
)

func sampleWorker(id string) Worker {
	return Worker{ID: id, CPU: 1, RAM: 128, FreeCPU: 1, FreeRAM: 128, Slots: 1, Compatible: true, Reliability: .9}
}

func TestDeterministicStrategies(t *testing.T) {
	now := time.Unix(0, 0)
	slow, fast := sampleWorker("a"), sampleWorker("b")
	slow.Network = 4 * MiB
	slow.Throughput = 10 * MiB
	fast.Network = 100 * MiB
	fast.Throughput = 100 * MiB
	fast.Benchmark = 500 * MiB
	fast.FreeCPU = .5
	fast.LastAssigned = now
	task := Task{CPU: .1, RAM: 64, Bytes: 64 * MiB, Remaining: 8, MeanSiblingBytes: 8 * MiB}
	workers := []Worker{slow, fast}
	for strategy, want := range map[Strategy]string{RoundRobin: "a", LeastLoaded: "a", Weighted: "b", CompletionTime: "b"} {
		p := Defaults()
		p.Strategy = strategy
		first, err := p.Choose(now, task, workers)
		if err != nil || first.Worker != want || first.Seconds <= 0 || first.JobSeconds < first.Seconds {
			t.Fatal(strategy, first, err)
		}
		slices.Reverse(workers)
		second, err := p.Choose(now, task, workers)
		if err != nil || first != second {
			t.Fatal(strategy, first, second, err)
		}
		for _, value := range first.Features {
			if math.IsNaN(value) || value < 0 || value > 1 {
				t.Fatal(value)
			}
		}
	}
}

func TestEligibilityBeforeFairness(t *testing.T) {
	for reason, change := range map[string]func(*Worker){
		"queue":         func(w *Worker) { w.Queued = 1 },
		"cpu":           func(w *Worker) { w.FreeCPU = 0 },
		"memory":        func(w *Worker) { w.FreeRAM = 63 },
		"contribution":  func(w *Worker) { w.RAM = 32 },
		"compatibility": func(w *Worker) { w.Compatible = false },
	} {
		t.Run(reason, func(t *testing.T) {
			now := time.Unix(1000, 0)
			worker := sampleWorker("test")
			worker.WaitingSince = now.Add(-time.Hour)
			change(&worker)
			d, err := Defaults().Choose(now, Task{CPU: .1, RAM: 64}, []Worker{worker})
			if err != nil || d.Worker != "" {
				t.Fatal(d, err)
			}
		})
	}
}

func TestFairnessAndRoundRobin(t *testing.T) {
	now := time.Unix(1000, 0)
	p := Defaults()
	workers := []Worker{sampleWorker("a"), sampleWorker("b"), sampleWorker("c")}
	workers[0].Throughput = 1000 * MiB
	workers[0].Network = 1000 * MiB
	workers[1].WaitingSince = now.Add(-p.FairWait)
	task := Task{CPU: .1, RAM: 64, Bytes: 64 * MiB, Remaining: 1}
	d, err := p.Choose(now, task, workers)
	if err != nil || d.Worker != "b" || !d.Fairness {
		t.Fatal(d, err)
	}
	workers[1].WaitingSince = time.Time{}
	p.Strategy = RoundRobin
	for i := range 15 {
		d, err := p.Choose(now, task, workers)
		if err != nil || d.Worker != workers[i%len(workers)].ID {
			t.Fatal(i, d, err)
		}
		workers[i%len(workers)].LastAssigned = now
		now = now.Add(time.Second)
	}
}

func TestNetworkAndReliabilityCanOutweighCompute(t *testing.T) {
	slowLink, stable := sampleWorker("fast-cpu"), sampleWorker("stable")
	slowLink.Throughput = 1024 * MiB
	slowLink.Network = MiB
	slowLink.Reliability = .3
	stable.Throughput = 30 * MiB
	stable.Network = 500 * MiB
	d, err := Defaults().Choose(time.Time{}, Task{CPU: .1, RAM: 64, Bytes: 128 * MiB, Remaining: 1}, []Worker{slowLink, stable})
	if err != nil || d.Worker != "stable" {
		t.Fatal(d, err)
	}
}

func TestMakespanAccountsForSiblingCapacity(t *testing.T) {
	network, compute := sampleWorker("network"), sampleWorker("compute")
	network.Throughput, network.Network = 12*MiB, 200*MiB
	compute.Throughput, compute.Network = 200*MiB, 10*MiB
	task := Task{CPU: .1, RAM: 64, Bytes: 2 * MiB, Remaining: 1, MeanSiblingBytes: 80 * MiB}
	p := Defaults()
	workers := []Worker{network, compute}
	single, err := p.Choose(time.Time{}, task, workers)
	if err != nil || single.Worker != "network" {
		t.Fatal(single, err)
	}
	// A larger backlog can make putting the first task on the faster
	// standalone worker costly if it is more valuable on average siblings.
	task.Remaining = 300
	tail, err := p.Choose(time.Time{}, task, workers)
	if err != nil || tail.Worker != "compute" || tail.JobSeconds <= single.JobSeconds {
		t.Fatal(tail, err)
	}
}

func BenchmarkPolicies(b *testing.B) {
	workers := make([]Worker, 128)
	for i := range workers {
		workers[i] = sampleWorker(fmt.Sprintf("worker-%03d", i))
		workers[i].Network = float64(i+1) * MiB
		workers[i].Throughput = float64(i+8) * MiB
	}
	for _, strategy := range []Strategy{RoundRobin, LeastLoaded, Weighted, CompletionTime} {
		b.Run(string(strategy), func(b *testing.B) {
			p := Defaults()
			p.Strategy = strategy
			task := Task{CPU: .1, RAM: 64, Bytes: 32 * MiB, Remaining: 512, MeanSiblingBytes: 16 * MiB}
			b.ReportAllocs()
			for b.Loop() {
				d, err := p.Choose(time.Time{}, task, workers)
				if err != nil || d.Eligible != 128 {
					b.Fatal(d, err)
				}
			}
		})
	}
}

func BenchmarkJobSimulation(b *testing.B) {
	for _, strategy := range []Strategy{RoundRobin, LeastLoaded, Weighted, CompletionTime} {
		b.Run(string(strategy), func(b *testing.B) {
			p := Defaults()
			p.Strategy = strategy
			var makespan float64
			for b.Loop() {
				makespan = simulateJob(b, p)
			}
			b.ReportMetric(makespan, "sim-job-s")
		})
	}
}

// A deterministic offline trace with three workers and a mix of task sizes.
// The simulator advances time to the next completion when slots fill.
func simulateJob(b *testing.B, p Policy) float64 {
	workers := []Worker{sampleWorker("a"), sampleWorker("b"), sampleWorker("c")}
	workers[0].Throughput, workers[0].Network = 25*MiB, 100*MiB
	workers[1].Throughput, workers[1].Network = 300*MiB, 10*MiB
	workers[2].Throughput, workers[2].Network = 120*MiB, 120*MiB
	sizes := []float64{128 * MiB, 8 * MiB, 64 * MiB, 1 * MiB, 192 * MiB, 32 * MiB, 16 * MiB, 4 * MiB, 100 * MiB}
	var freeAt [3]float64
	elapsed := 0.0
	for i, size := range sizes {
		if min(freeAt[0], freeAt[1], freeAt[2]) > elapsed {
			elapsed = min(freeAt[0], freeAt[1], freeAt[2])
		}
		now := time.Unix(1000, 0).Add(time.Duration(elapsed * float64(time.Second)))
		var tail, total float64
		for j := range workers {
			workers[j].Queued = 0
			if freeAt[j] > elapsed {
				workers[j].Queued = 1
			}
			tail = max(tail, freeAt[j]-elapsed)
		}
		for _, remaining := range sizes[i+1:] {
			total += remaining
		}
		task := Task{CPU: .1, RAM: 64, Bytes: size, Remaining: len(sizes) - i, ActiveTail: tail, MeanSiblingBytes: total / float64(max(1, len(sizes)-i-1))}
		d, err := p.Choose(now, task, workers)
		if err != nil || d.Worker == "" {
			b.Fatal(d, err)
		}
		j := int(d.Worker[0] - 'a')
		workers[j].LastAssigned = now
		freeAt[j] = elapsed + d.Seconds
	}
	return max(freeAt[0], freeAt[1], freeAt[2])
}

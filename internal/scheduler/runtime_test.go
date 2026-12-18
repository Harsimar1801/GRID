package scheduler

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"grid.local/grid/internal/runtimeprofile"
)

func runtimeFleet(n int) (RuntimeTask, []RuntimeWorker) {
	t := RuntimeTask{Task: Task{CPU: .5, RAM: 512, Remaining: 1}, Owner: "w00", Version: "18", Approval: strings.Repeat("a", 64),
		Profile: runtimeprofile.Profile{Kind: runtimeprofile.Node, ImageID: "sha256:" + strings.Repeat("b", 64)}}
	fleet := make([]RuntimeWorker, n)
	for i := range fleet {
		id := fmt.Sprintf("w%02d", i)
		if i != 0 {
			t.Placement.AdditionalWorkers = append(t.Placement.AdditionalWorkers, id)
		}
		w := sampleWorker(id)
		w.RAM, w.FreeRAM = 1024, 512
		w.Benchmark = float64(100+10*i) * MiB
		w.Network = 32 * MiB
		fleet[i] = RuntimeWorker{Worker: w, Architecture: "amd64", StorageBytes: 512 * MiB, Capability: runtimeprofile.Capability{Profile: t.Profile, Status: runtimeprofile.Ready, Architecture: "amd64", Version: t.Version, Size: MiB, ReadyApproval: t.Approval, ProjectBytes: MiB, BuildCached: i == 1}}
	}
	return t, fleet
}

var runtimeStrategies = []Strategy{RoundRobin, LeastLoaded, Weighted, CompletionTime}

func TestRuntimeHardAdmission(t *testing.T) {
	job, fleet := runtimeFleet(2)
	for _, bad := range []func(*RuntimeWorker){
		func(w *RuntimeWorker) { w.ID = "outsider" },
		func(w *RuntimeWorker) { w.Capability.Status = runtimeprofile.Missing },
		func(w *RuntimeWorker) { w.Capability.Kind = runtimeprofile.Go },
		func(w *RuntimeWorker) { w.Capability.ImageID = "sha256:" + strings.Repeat("e", 64) },
		func(w *RuntimeWorker) { w.Capability.Version = "19" },
		func(w *RuntimeWorker) { w.Architecture = "arm64" },
		func(w *RuntimeWorker) { w.Capability.ReadyApproval = strings.Repeat("b", 64) },
		func(w *RuntimeWorker) { w.StorageBytes = MiB },
		func(w *RuntimeWorker) { w.FreeCPU = .45 },
		func(w *RuntimeWorker) { w.FreeRAM = 511 },
		func(w *RuntimeWorker) { w.RAM = 128 },
		func(w *RuntimeWorker) { w.Queued = 1 },
		func(w *RuntimeWorker) { w.Overloaded = true },
	} {
		workers := slices.Clone(fleet)
		bad(&workers[1])
		workers[1].WaitingSince = time.Unix(1, 0)
		for _, strategy := range runtimeStrategies {
			p := Defaults()
			p.Strategy = strategy
			d, e := p.ChooseRuntime(time.Unix(100, 0), job, workers)
			if e != nil || d.Worker != "w00" || d.Scored != 1 || len(d.Runtime.Rejected) != 1 {
				t.Fatal(strategy, d, e)
			}
		}
	}
	job.Placement.Architecture = "arm64"
	if d, e := Defaults().ChooseRuntime(time.Now(), job, fleet); e != nil || d.Worker != "" {
		t.Fatal(d, e)
	}
}
func TestRuntimeCostsAndStability(t *testing.T) {
	now := time.Unix(100, 0)
	job, fleet := runtimeFleet(2)
	p := Defaults()
	choose := func(want, reason string) Decision {
		t.Helper()
		d, e := p.ChooseRuntime(now, job, fleet)
		if e != nil || d.Worker != want || d.Runtime.Reason != reason {
			t.Fatal(d, e)
		}
		if math.Abs(d.Seconds*d.Features[6]-d.Transfer-d.Compute-d.Runtime.Preparation-d.Runtime.Retrieval) > 1e-8 {
			t.Fatal("cost mismatch")
		}
		return d
	}
	choose("w01", "completion_time")
	job.Preferred, job.PlannedAt = "w00", now
	choose("w00", "cooldown")
	job.PlannedAt = now.Add(-time.Minute)
	choose("w01", "faster_after_costs")
	fleet[0].Samples, fleet[0].ServiceSeconds, fleet[0].ResultBytes = 4, .38, 65536
	choose("w00", "below_minimum_gain")
	fleet[0].Samples = 0
	fleet[0].WaitingSince = now.Add(-time.Minute)
	choose("w00", "fair_wait")
	fleet[0].WaitingSince = time.Time{}
	job.Preferred = ""
	fleet[1].Network = .125 * MiB
	fleet[1].Samples, fleet[1].ServiceSeconds, fleet[1].ResultBytes = 1, 30, 4*MiB
	choose("w00", "completion_time")
	fleet[1].ServiceSeconds, fleet[1].ResultBytes = .35, 16384
	if d := choose("w01", "completion_time"); d.Runtime.Source != "approval_history" {
		t.Fatal(d)
	}
	// FFmpeg pays for both directions. A faster CPU with a slow link loses.
	job.Profile.Kind = runtimeprofile.FFmpeg
	job.Bytes = 32 * MiB
	for i := range fleet {
		w := &fleet[i]
		w.Capability.Profile = job.Profile
		w.Capability.BuildCached = false
		w.Capability.ProjectBytes = 0
		w.Samples = 0
	}
	fleet[1].Benchmark = 2000 * MiB
	if d := choose("w00", "completion_time"); d.Transfer != 1 || d.Runtime.Retrieval != 1 {
		t.Fatal(d)
	}
}
func TestRuntimeConcurrentDeterminism(t *testing.T) {
	job, fleet := runtimeFleet(16)
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			for range 20 {
				d, e := Defaults().ChooseRuntime(time.Unix(100, 0), job, fleet)
				if e != nil || d.Worker != "w01" || d.Scored != 16 {
					t.Error(d, e)
					return
				}
			}
		})
	}
	wg.Wait()
}

// CPU cost is measured. Predicted service time is a model output on the
// fixed heterogeneous fixture, never a measured execution duration.
func BenchmarkRuntimePlacement(b *testing.B) {
	job, fleet := runtimeFleet(16)
	for _, strategy := range runtimeStrategies {
		b.Run(string(strategy), func(b *testing.B) {
			p := Defaults()
			p.Strategy = strategy
			var d Decision
			b.ReportAllocs()
			for b.Loop() {
				var e error
				d, e = p.ChooseRuntime(time.Unix(100, 0), job, fleet)
				if e != nil || d.Worker == "" {
					b.Fatal(e)
				}
			}
			b.ReportMetric(d.Seconds, "predicted-seconds")
		})
	}
}

func TestWANCostAndCompatibility(t *testing.T) {
	now := time.Unix(200, 0)
	job, fleet := runtimeFleet(2)
	for i := range fleet {
		fleet[i].Benchmark = 200 * MiB
		fleet[i].Capability.BuildCached = false
	}
	fleet[0].RTT = .22
	fleet[1].RTT = .01
	fleet[1].Network = 4 * MiB
	for _, strategy := range []Strategy{Weighted, CompletionTime} {
		p := Defaults()
		p.Strategy = strategy
		job.Bytes = 1024
		d, e := p.ChooseRuntime(now, job, fleet)
		if e != nil || d.Worker != "w01" || d.Runtime.Retrieval < .01 || d.Transfer < .01 {
			t.Fatal(strategy, d, e)
		}
		workers := []Worker{fleet[0].Worker, fleet[1].Worker}
		pick, e := p.Choose(now, job.Task, workers)
		if e != nil || pick.Worker != "w01" || pick.Transfer < .02 {
			t.Fatal(strategy, pick, e)
		}
		job.Bytes = 32 * MiB
		pick, e = p.Choose(now, job.Task, workers)
		if e != nil || pick.Worker != "w00" {
			t.Fatal("large input must favor high bandwidth", strategy, pick, e)
		}
		workers[0].Compatible = false
		pick, e = p.Choose(now, job.Task, workers)
		if e != nil || pick.Worker != "w01" {
			t.Fatal("bypassed constraints", pick, e)
		}
	}
}

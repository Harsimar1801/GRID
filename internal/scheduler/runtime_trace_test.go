package scheduler

import (
	"strings"
	"testing"
	"time"

	"grid.local/grid/internal/runtimeprofile"
)

// Replay four independent invocation classes across three hosts. The
// simulated service observations are independent of the prediction code.
// Initial observations are cold, later polls learn exact-class durations.
func runtimeTrace(p Policy) (float64, int, error) {
	type sample struct {
		total float64
		n     int
	}
	var history [4][3]sample
	seconds := [4][3]float64{{6, .3, 3}, {3, 1.5, 1}, {2, 4, 2.5}, {6, 4.5, 2}}
	profiles := []runtimeprofile.Kind{runtimeprofile.Node, runtimeprofile.Scientific, runtimeprofile.Python, runtimeprofile.Java}
	base, fleet := runtimeFleet(3)
	now := time.Unix(100, 0)
	for i := range fleet {
		w := &fleet[i]
		w.WaitingSince = now
		w.Benchmark = []float64{150, 200, 300}[i] * MiB
		w.Network = []float64{32, 2, 16}[i] * MiB
		w.FreeRAM = []int{1024, 768, 768}[i]
	}
	elapsed, hits := 0.0, 0
	for i := range 48 {
		k := i % 4
		job := base
		job.Profile.Kind = profiles[k]
		job.Approval = strings.Repeat(string(rune('a'+k)), 64)
		if k == 2 {
			job.Bytes = 4 * MiB
		}
		for j := range fleet {
			w := &fleet[j]
			w.Capability.Profile = job.Profile
			w.Capability.ReadyApproval = job.Approval
			w.Capability.BuildCached = k == 0 && j == 1
			w.Capability.ProjectBytes = MiB
			if k == 1 {
				w.Capability.ProjectBytes = 0
			}
			h := history[k][j]
			w.Samples = h.n
			w.ResultBytes = 64 << 10
			w.ServiceSeconds = 0
			if h.n > 0 {
				w.ServiceSeconds = h.total / float64(h.n)
			}
		}
		d, err := p.ChooseRuntime(now, job, fleet)
		if err != nil {
			return 0, 0, err
		}
		for j := range fleet {
			w := &fleet[j]
			if w.ID != d.Worker {
				continue
			}
			if d.Runtime.BuildCached {
				hits++
			}
			duration := seconds[k][j]
			elapsed += duration
			history[k][j].total += duration - (job.Bytes+w.ResultBytes)/w.Network
			history[k][j].n++
			w.LastAssigned = now
			now = now.Add(time.Duration(duration * float64(time.Second)))
			w.WaitingSince = now
		}
	}
	return elapsed, hits, nil
}

func BenchmarkRuntimeTrace(b *testing.B) {
	for _, strategy := range runtimeStrategies {
		b.Run(string(strategy), func(b *testing.B) {
			p := Defaults()
			p.Strategy = strategy
			var seconds float64
			var hits int
			for b.Loop() {
				var err error
				seconds, hits, err = runtimeTrace(p)
				if err != nil || seconds == 0 {
					b.Fatal(seconds, err)
				}
			}
			b.ReportMetric(seconds, "simulated-seconds/trace")
			b.ReportMetric(float64(hits), "build-hits/trace")
		})
	}
}

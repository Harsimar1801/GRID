package scheduler

import (
	"testing"
	"time"

	"grid.local/grid/internal/runtimeprofile"
)

func TestPhase67MeasuredTailAndFairness(t *testing.T) {
	job, w := runtimeFleet(2)
	job.Graph = true
	p := Defaults()
	now := time.Unix(100, 0)
	w[0].WaitingSince = now
	w[0].Samples, w[0].ServiceSeconds = 4, 9
	w[1].Samples, w[1].ServiceSeconds = 3, 1
	w[1].Queued, w[1].BusySeconds = 1, .5
	choose := func(want string) Decision {
		t.Helper()
		d, e := p.ChooseRuntime(now, job, w)
		if e != nil || d.Worker != want {
			t.Fatal(d, e, want)
		}
		return d
	}
	choose("") // 0.5 s plus a warm invocation beats the nine-second worker.
	job.Remaining = 12
	choose("w00")
	job.Remaining = 1
	w[1].FreeRAM = 511
	choose("w00")
	w[1].FreeRAM = 512
	w[1].Capability.ReadyApproval = ""
	choose("w00")
	w[1].Capability.ReadyApproval = job.Approval
	w[0].WaitingSince = now.Add(-p.PollWindow)
	choose("w00")
	w[1].Queued = 0
	choose("w01")
	w[0].WaitingSince = now.Add(-p.FairWait)
	if !choose("w00").Fairness {
		t.Fatal("starved")
	}
}

func TestPhase67DeviceAndEdges(t *testing.T) {
	job, w := runtimeFleet(2)
	job.Graph = true
	job.Device = "cuda"
	job.Profile.Kind = runtimeprofile.Scientific
	job.Dependencies = 4
	job.Bytes = MiB
	for i := range w {
		w[i].Capability.Kind = job.Profile.Kind
		w[i].Capability.BuildCached = false
		w[i].Capability.ProjectBytes = 0
		w[i].Benchmark = 200 * MiB
		w[i].Network = MiB
	}
	w[0].RTT = .5
	w[1].RTT = .01
	p := Defaults()
	d, e := p.ChooseRuntime(time.Unix(100, 0), job, w)
	if e != nil || d.Worker != "w01" || d.Transfer != 1.04 || d.Runtime.Device != "cuda" || d.Runtime.Edges != 4 {
		t.Fatal(d, e)
	}
	w[1].Capability.ReadyApproval = "" // An installed image alone doesn't authorize a GPU invocation.
	d, e = p.ChooseRuntime(time.Unix(100, 0), job, w)
	if e != nil || d.Worker != "w00" || d.Transfer != 3 {
		t.Fatal(d, e)
	}
	job.Dependencies = 17
	if _, e = p.ChooseRuntime(time.Unix(100, 0), job, w); e == nil {
		t.Fatal("unbounded fan-in")
	}
}

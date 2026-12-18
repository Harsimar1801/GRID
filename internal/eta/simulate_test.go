package eta

import (
	"math"
	"reflect"
	"testing"
	"time"
)

func trained(id string, seconds float64) Worker {
	w := Worker{ID: id, Slots: 1, CPU: 1, Managed: true, Batches: true, Profiles: map[string]Profile{}}
	var p Profile
	for range 10 {
		p.Observe(100, 1, seconds)
		w.Network.Add(100)
	}
	w.Profiles["op"] = p
	return w
}
func trace(n int) Snapshot {
	now := time.Unix(10000, 0).UTC()
	j := Job{ID: "job", State: "running", Kind: "op", Created: now.Add(-10 * time.Second), Parts: n, Bytes: float64(100 * n)}
	for range n {
		j.Tasks = append(j.Tasks, Task{Bytes: 100})
	}
	return Snapshot{Now: now, Workers: []Worker{trained("w", 4)}, Jobs: []Job{j}}
}

func TestETASimulationAgainstReplay(t *testing.T) {
	// Held-out elapsed times from a deterministic event trace. History is
	// fixed before prediction. Actual durations include network transfer.
	for _, tc := range []struct {
		name     string
		slots    int
		observed []float64
		want     int64
	}{
		{"one_slot", 1, []float64{4.8, 5.1, 5.4, 4.9, 5.3}, 25},
		{"two_slots", 2, []float64{4.8, 5.1, 5.4, 4.9, 5.3}, 15},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := trace(len(tc.observed))
			s.Workers[0].Slots = tc.slots
			e := s.Predict()[0]
			actual := make([]float64, tc.slots)
			for _, dt := range tc.observed {
				k := 0
				for i := range actual {
					if actual[i] < actual[k] {
						k = i
					}
				}
				actual[k] += dt
			}
			end := 0.0
			for _, v := range actual {
				end = max(end, v)
			}
			if e.Remaining == nil || *e.Remaining != tc.want || e.Confidence != "high" || math.Abs(float64(*e.Remaining)-end)/end > .05 {
				t.Fatal(e, end)
			}
			t.Logf("forecast %ds trace %.2fs", *e.Remaining, end)
		})
	}
}

func TestETAQueueAndEligibility(t *testing.T) {
	s := trace(2)
	s.Jobs = append(s.Jobs, trace(1).Jobs[0])
	s.Jobs[1].ID = "later"
	s.Jobs[0].Tasks[0].Ready = 12
	e := s.Predict()
	if *e[0].Remaining != 17 || *e[1].Remaining != 10 {
		t.Fatal(e)
	}
	s.Jobs[0].Tasks[0] = Task{Owner: "w", Lease: 60, Bytes: 100, Elapsed: 2, Transferred: true}
	e = s.Predict()
	if *e[0].Remaining != 7 || *e[1].Remaining != 12 || e[0].Active != 1 || e[0].Pending != 1 {
		t.Fatal(e)
	}
	s.Workers = append(s.Workers, trained("fast", 1))
	e = s.Predict()
	if *e[0].Remaining != 2 || *e[1].Remaining != 4 {
		t.Fatal(e)
	}
	s.Workers[0], s.Workers[1] = s.Workers[1], s.Workers[0]
	if !reflect.DeepEqual(s.Predict(), e) {
		t.Fatal("unstable worker order")
	}
	s.Workers[0].CPU = .5
	if *s.Predict()[0].Remaining != 3 {
		t.Fatal("load ignored")
	}
	s.Workers[0].Overloaded = true
	s.Workers[1].Batches = false
	s.Jobs[0].Managed, s.Jobs[0].Batched = true, true
	e = s.Predict()
	if e[0].Upper != nil || e[0].Reason != "no_compatible_capacity" || *e[1].Remaining != 7 {
		t.Fatal(e)
	}
}

func TestETARecoveryTiming(t *testing.T) {
	s := trace(1)
	s.Workers = append(s.Workers, trained("new", 4))
	s.Workers[0].Unavailable = true
	s.Restore.Add(2)
	lost := Task{Owner: "w", Lease: 8, Backoff: 3, Offset: 100, Bytes: 200, Batches: 1}
	s.Jobs[0].Tasks[0] = lost
	e := s.Predict()[0]
	// Eight seconds of lease, one sweep wait, three backoff, two restore,
	// two full-input transfer, four remaining compute.
	if e.Remaining != nil || e.Recovering != 1 || e.RemainingBytes != 100 || *e.Upper != 67 {
		t.Fatal(e)
	}
	lost.Exhausted = true
	s.Jobs[0].Tasks[0] = lost
	if s.Predict()[0].Reason != "retry_budget_at_risk" {
		t.Fatal("budget ignored")
	}
	s.Jobs[0].Tasks[0] = Task{Bytes: 200, Offset: 100, Owner: "new", Lease: 60, Transferred: true, Retry: true}
	if e := s.Predict()[0]; e.Recovering != 1 || *e.Upper != 14 {
		t.Fatal(e)
	}
}

func TestETASmoothingAndConfidence(t *testing.T) {
	s := trace(1)
	s.Workers[0].Profiles = map[string]Profile{}
	e := s.Predict()[0]
	if e.Remaining != nil || e.Lower == nil || *e.Upper <= *e.Lower || e.Reason != "warming_up" {
		t.Fatal(e)
	}
	p := Profile{}
	for range 3 {
		p.Observe(100, 1, 4)
	}
	p.Observe(100, 1, 2)
	if p.Rate.Value != 32.5 || p.Duration.Value != 3.4 {
		t.Fatal(p)
	}
	s.Workers[0].Profiles["op"] = p
	s.Jobs[0].Managed = true
	var aggregate Profile
	aggregate.Observe(100, 1, 2)
	s.Aggregation = map[string]Profile{"op": aggregate}
	e = s.Predict()[0]
	if e.Confidence != "medium" || *e.Remaining != 7 || *e.Aggregation != 2 || *e.Execution != 5 {
		t.Fatal(e)
	}
	for range 10 {
		s.Workers[0].Network.Add(45)
	}
	if s.Predict()[0].Remaining == nil || *s.Predict()[0].Remaining <= *e.Remaining {
		t.Fatal("network change ignored")
	}
	s.Jobs[0].Tasks[0].Unknown = true
	if s.Predict()[0].Remaining != nil {
		t.Fatal("unknown input size")
	}
	for _, state := range []string{"failed", "cancelled", "succeeded"} {
		s.Jobs[0].State = state
		s.Jobs[0].Updated = s.Now.Add(-time.Second)
		e = s.Predict()[0]
		if e.Elapsed != 9 || (e.Remaining != nil) != (state == "succeeded") {
			t.Fatal(e)
		}
	}
}

func TestWANForecastAfterStaging(t *testing.T) {
	s := trace(1)
	w, j := s.Workers[0], s.Jobs[0]
	task := j.Tasks[0]
	w.RTT = .25
	if cost := s.service(w, j, task); math.Abs(cost.seconds-5.5) > 1e-9 {
		t.Fatal("missing round trips", cost)
	}
	task.Transferred = true
	if cost := s.service(w, j, task); math.Abs(cost.seconds-4.25) > 1e-9 {
		t.Fatal("charged twice for staged input", cost)
	}
}

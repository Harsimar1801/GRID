// Package eta simulates the current queue without claiming tasks or changing leases.
package eta

import (
	"math"
	"time"
)

const MiB = 1 << 20

// Samples must arrive oldest first. Noise tracks relative absolute deviation.
type Mean struct {
	Value, Noise float64
	Count        int
}

func (m *Mean) Add(x float64) {
	if !(x > 0) || math.IsInf(x, 0) {
		return
	}
	if m.Count == 0 {
		m.Value = x
	} else {
		const alpha = 0.3
		m.Noise += alpha * (math.Abs(x-m.Value)/max(m.Value, x) - m.Noise)
		m.Value += alpha * (x - m.Value)
	}
	m.Count++
}

type Profile struct {
	Rate, Duration Mean
}

func (p *Profile) Observe(bytes float64, batches int, seconds float64) {
	if seconds <= 0 || batches < 1 {
		return
	}
	p.Duration.Add(seconds / float64(batches))
	p.Rate.Add(bytes / seconds)
}

type Worker struct {
	ProjectSHA256                  string
	ID                             string
	Slots                          int
	Managed, Batches               bool
	Unavailable, Stale, Overloaded bool
	CPU, Benchmark, RTT            float64
	RAM                            int
	Network                        Mean
	Profiles                       map[string]Profile
}

type Job struct {
	ProjectSHA256    string
	ID, Kind, State  string
	MinCPU, MinRAM   int
	Managed, Batched bool
	Created, Updated time.Time
	Bytes            float64
	Parts            int
	Tasks            []Task
}

// All relative times are seconds from the snapshot. Elapsed is time spent
// since the most recent verified boundary or start of the present attempt.
type Task struct {
	Owner                                          string
	Bytes, Offset                                  float64
	Batches                                        int
	Unknown, Transferred, Retry, Exhausted, Sealed bool
	Ready, Lease, Backoff, Elapsed                 float64
}

type Snapshot struct {
	Now         time.Time
	Jobs        []Job // priority DESC, creation time, ID. Tasks by attempt count then ID.
	Workers     []Worker
	Restore     Mean
	Aggregation map[string]Profile
}

type Estimate struct {
	JobID           string    `json:"job_id"`
	At              time.Time `json:"observed_at"`
	State           string    `json:"state"`
	Confidence      string    `json:"confidence"`
	Reason          string    `json:"reason"`
	Remaining       *int64    `json:"remaining_seconds"`
	Lower           *int64    `json:"lower_seconds"`
	Upper           *int64    `json:"upper_seconds"`
	Execution       *int64    `json:"execution_seconds"`
	Aggregation     *float64  `json:"aggregation_seconds"`
	Elapsed         float64   `json:"elapsed_seconds"`
	Pending         int       `json:"pending_tasks"`
	Active          int       `json:"active_tasks"`
	Recovering      int       `json:"recovering_tasks"`
	EligibleSlots   int       `json:"eligible_slots"`
	MinSamples      int       `json:"min_worker_samples"`
	RemainingBytes  int64     `json:"remaining_bytes"`
	CheckpointBytes int64     `json:"checkpoint_bytes"`
}

type Sample struct {
	ID int64 `json:"id"`
	Estimate
}

func (p Profile) seconds(bytes float64, batches int, cold float64) float64 {
	if p.Duration.Count == 0 {
		return cold
	}
	byTime := p.Duration.Value * float64(max(1, batches))
	if p.Rate.Count == 0 || bytes == 0 {
		return byTime
	}
	// Blend service time (including launch cost) with size-based throughput.
	return .35*byTime + .65*bytes/p.Rate.Value
}

type cost struct {
	seconds   float64
	samples   int
	noise     float64
	uncertain bool
}

func (s Snapshot) service(w Worker, j Job, t Task) cost {
	p := w.Profiles[j.Kind]
	rate := w.Benchmark / 4
	if rate <= 0 {
		rate = 50 * MiB
	}
	left := max(0, t.Bytes-t.Offset)
	compute := p.seconds(left, t.Batches, .25*float64(max(1, t.Batches))+left/rate)
	network := w.Network.Value
	if network == 0 {
		network = 32 * MiB
	}
	transfer := t.Bytes/network + w.RTT // restored tasks also fetch the complete partition
	if t.Transferred {
		transfer = 0
	}
	restore := 0.0
	if t.Offset > 0 && t.Owner == "" {
		restore = s.Restore.Value
		if restore == 0 {
			restore = .05
		}
	}
	// Only current execution can be slowed by saturation. New work requires
	// headroom and is paced by the available fraction of one execution slot.
	slowdown := 1 / max(.1, min(1, w.CPU))
	seconds := compute*slowdown + transfer + w.RTT // final acknowledgement
	overrun := t.Elapsed >= seconds
	if t.Elapsed > 0 {
		seconds = max(.1*seconds, seconds-t.Elapsed)
	}
	return cost{max(.01, seconds+restore), p.Duration.Count, max(p.Duration.Noise, p.Rate.Noise, w.Network.Noise),
		t.Unknown || overrun || w.Stale || w.Overloaded || t.Retry || t.Offset > 0 && t.Owner == "" || w.Network.Count == 0 && transfer > compute}
}

func (s Snapshot) aggregation(j Job) float64 {
	if !j.Managed {
		return 0
	}
	return s.Aggregation[j.Kind].seconds(j.Bytes, j.Parts, .005*float64(j.Parts)+j.Bytes/(32*MiB))
}

type forecast struct {
	Estimate
	tail, noise         float64
	blocked             string
	uncertain, observed bool
}

func (f *forecast) include(end float64, c cost) {
	f.tail = max(f.tail, end)
	if !f.observed || c.samples < f.MinSamples {
		f.MinSamples = c.samples
	}
	f.observed = true
	f.noise = max(f.noise, c.noise)
	f.uncertain = f.uncertain || c.uncertain
}

func integer(x float64) *int64 { n := int64(math.Ceil(x)); return &n }

func (f forecast) finish(j Job, s Snapshot) Estimate {
	e := f.Estimate
	if j.State == "succeeded" {
		e.Confidence, e.Reason = "complete", "committed"
		e.Remaining, e.Lower, e.Upper, e.Execution = integer(0), integer(0), integer(0), integer(0)
		return e
	}
	if j.State == "failed" || j.State == "cancelled" {
		e.Confidence, e.Reason = "unavailable", j.State
		return e
	}
	if f.blocked != "" {
		e.Confidence, e.Reason = "unavailable", f.blocked
		return e
	}
	agg := s.aggregation(j)
	total := f.tail + agg
	spread := .2
	e.Confidence, e.Reason = "high", "stable_history"
	switch {
	case e.MinSamples < 3:
		e.Confidence, e.Reason, spread = "low", "warming_up", .85
	case f.uncertain || f.noise > .35:
		e.Confidence, e.Reason, spread = "low", "variable_conditions", .7
	case e.MinSamples < 8 || f.noise > .15 || j.Managed && s.Aggregation[j.Kind].Duration.Count < 3:
		e.Confidence, e.Reason, spread = "medium", "limited_history", .4
	}
	// Bounds are planning ranges, not calibrated probability intervals.
	e.Lower = integer(math.Floor(total * (1 - spread)))
	e.Upper = integer(max(1, total/(1-spread)))
	if e.Confidence != "low" {
		e.Remaining = integer(total)
		e.Execution = integer(f.tail)
		rounded := math.Ceil(agg*1000) / 1000
		e.Aggregation = &rounded
	}
	return e
}

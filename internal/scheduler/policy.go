package scheduler

import (
	"errors"
	"math"
	"slices"
	"strings"
	"time"
)

type Strategy string

const (
	RoundRobin     Strategy = "round_robin"
	LeastLoaded    Strategy = "least_loaded"
	Weighted       Strategy = "weighted"
	CompletionTime Strategy = "completion_time"
)

type Policy struct {
	Strategy     Strategy
	FairWait     time.Duration
	PollWindow   time.Duration
	TelemetryTTL time.Duration
	// CPU, RAM, load, throughput, benchmark, network and reliability.
	Weights [7]float64
	Elastic ElasticPolicy
}

func Defaults() Policy {
	return Policy{CompletionTime, 20 * time.Second, 5 * time.Second, 90 * time.Second, [7]float64{2, 1, 2, 3, 1, 2, 2}, ElasticPolicy{Enabled: true, MinGain: 250 * time.Millisecond, MinPercent: 15, Cooldown: 5 * time.Second, CPUPercent: 95}}
}

func (p Policy) Valid() bool {
	switch p.Strategy {
	case RoundRobin, LeastLoaded, Weighted, CompletionTime:
	default:
		return false
	}
	if p.FairWait <= 0 || p.PollWindow <= 0 || p.TelemetryTTL <= 0 {
		return false
	}
	sum := 0.0
	for _, w := range p.Weights {
		if w < 0 || w > 100 || math.IsNaN(w) {
			return false
		}
		sum += w
	}
	return sum > 0 && p.Elastic.Valid()
}

type Worker struct {
	ID                             string
	CPU, RAM                       int
	FreeCPU                        float64
	FreeRAM                        int
	Slots, Queued                  int
	Compatible                     bool
	WaitingSince                   time.Time
	LastAssigned                   time.Time
	Throughput, Benchmark, Network float64 // Bytes per second.
	RTT                            float64 // Seconds per acknowledged RPC, zero when unknown.
	Reliability                    float64
	BusySeconds                    float64
	Overloaded                     bool
}

type Task struct {
	CPU              float64
	RAM              int
	Bytes            float64
	Remaining        int     // Includes the task being assigned.
	ActiveTail       float64 // Conservative drain time for already active siblings.
	MeanSiblingBytes float64
}

type Decision struct {
	Runtime      *RuntimeDecision `json:"runtime,omitempty"`
	Worker       string           `json:"worker"`
	Strategy     Strategy         `json:"strategy"`
	Scored       int              `json:"scored"`
	Eligible     int              `json:"eligible"`
	Fairness     bool             `json:"fairness_override"`
	Features     [7]float64       `json:"features"`
	Score        float64          `json:"score"`
	RTT          float64          `json:"round_trip_seconds,omitempty"`
	Transfer     float64          `json:"transfer_seconds"`
	Compute      float64          `json:"compute_seconds"`
	Seconds      float64          `json:"task_seconds"`
	JobSeconds   float64          `json:"job_seconds"`
	CPUAvailable float64          `json:"available_cpu"`
	RAMAvailable int              `json:"available_ram_mib"`
	QueueDepth   int              `json:"queue_depth"`
	InputBytes   float64          `json:"estimated_input_bytes"`
	Balance      *Balance         `json:"balance,omitempty"`
}

const MiB = 1 << 20

func unit(value float64) float64 {
	if math.IsNaN(value) {
		return 0
	}
	return min(1, max(0, value))
}

func rate(value, fallback float64) float64 {
	if value <= 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return fallback
	}
	return max(0.125*MiB, min(4096*MiB, value))
}

func (w Worker) latency() float64 {
	if !(w.RTT > 0 && w.RTT <= 5) {
		return 0
	}
	return w.RTT
}

// One acknowledged input request and one result publication. Weighted
// scoring compares effective goodput at the task size, with a 64 KiB floor.
func (w Worker) networkScore(size float64) float64 {
	n := rate(w.Network, 32*MiB)
	effective := n / (1 + 2*w.latency()*n/max(64<<10, size))
	return effective / (effective + 32*MiB)
}

func (p Policy) Choose(now time.Time, t Task, workers []Worker) (Decision, error) {
	if !p.Valid() {
		return Decision{}, errors.New("invalid scheduling policy")
	}
	// Stable ordering also makes the floating-point fleet sum reproducible.
	if !slices.IsSortedFunc(workers, byID) {
		workers = slices.Clone(workers)
		slices.SortFunc(workers, byID)
	}
	// Sum capacity first so scoring can stream over workers without storing a
	// Decision and a second copy of each eligible worker.
	var fleetRate float64
	eligible := 0
	siblingBytes := max(0, t.MeanSiblingBytes)
	for _, w := range workers {
		if w.capable(t) && w.Queued < w.Slots {
			siblingSeconds, _ := w.service(siblingBytes)
			fleetRate += 1 / siblingSeconds
			eligible++
		}
	}
	var best Decision
	var incumbent Worker
	bytes := max(0, t.Bytes)
	remaining := float64(max(0, t.Remaining-1))
	var totalWeight float64
	if p.Strategy == Weighted {
		for _, weight := range p.Weights {
			totalWeight += weight
		}
	}
	for _, w := range workers {
		if !w.capable(t) || w.Queued >= w.Slots {
			continue
		}
		benchmark := rate(w.Benchmark, 200*MiB)
		throughput := rate(w.Throughput, rate(benchmark/4, 50*MiB))
		transfer := w.transfer(bytes)
		compute := w.compute(bytes)
		reliability := unit(w.Reliability)
		seconds := (compute + transfer) / max(.25, reliability)

		features := [7]float64{unit(w.FreeCPU / float64(w.CPU)), unit(float64(w.FreeRAM) / float64(w.RAM)),
			1 - unit(float64(w.Queued)/float64(w.Slots)), throughput / (throughput + 50*MiB), benchmark / (benchmark + 200*MiB),
			w.networkScore(bytes), reliability}
		d := Decision{Worker: w.ID, Strategy: p.Strategy, Features: features, RTT: w.latency(), Transfer: transfer, Compute: compute, Seconds: seconds, CPUAvailable: w.FreeCPU, RAMAvailable: w.FreeRAM, QueueDepth: w.Queued, InputBytes: bytes, Eligible: eligible, Scored: eligible}
		siblingSeconds, _ := w.service(siblingBytes)
		d.Fairness = !w.WaitingSince.IsZero() && now.Sub(w.WaitingSince) >= p.FairWait
		// The selected worker cannot help with siblings until this task finishes.
		drain := (remaining + d.Seconds*(1/siblingSeconds)) / fleetRate
		d.JobSeconds = max(t.ActiveTail, d.Seconds, drain)
		switch p.Strategy {
		case RoundRobin:
		case LeastLoaded:
			d.Score = (d.Features[0] + d.Features[1] + d.Features[2]) / 3
		case Weighted:
			for j, weight := range p.Weights {
				d.Score += weight * d.Features[j]
			}
			d.Score /= totalWeight
		case CompletionTime:
			d.Score = 1 / (1 + d.JobSeconds)
		}
		if best.Worker == "" || better(d, w, best, incumbent) {
			best, incumbent = d, w
		}
	}
	return best, nil
}

func byID(a, b Worker) int { return strings.Compare(a.ID, b.ID) }

func better(a Decision, w Worker, b Decision, v Worker) bool {
	if a.Fairness != b.Fairness {
		return a.Fairness
	}
	if a.Fairness && !w.WaitingSince.Equal(v.WaitingSince) {
		return w.WaitingSince.Before(v.WaitingSince)
	}
	if a.Score != b.Score {
		return a.Score > b.Score
	}
	if !a.Fairness && a.Strategy == CompletionTime && a.Seconds != b.Seconds {
		return a.Seconds < b.Seconds
	}
	if !w.LastAssigned.Equal(v.LastAssigned) {
		return w.LastAssigned.Before(v.LastAssigned)
	}
	return w.ID < v.ID
}

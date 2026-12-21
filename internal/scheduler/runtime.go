package scheduler

import (
	"errors"
	"math"
	"slices"
	"time"

	"grid.local/grid/internal/runtimeprofile"
)

// RuntimeTask describes one indivisible invocation. A preparation miss that
// requires owner consent is an exclusion, never an instruction to install.
type RuntimeTask struct {
	Task
	Profile                  runtimeprofile.Profile
	Version, Approval, Owner string
	Placement                runtimeprofile.Placement
	Preferred                string
	PlannedAt                time.Time
	Graph                    bool
	Dependencies             int
	Device                   string
}

type RuntimeWorker struct {
	Worker
	Architecture string
	StorageBytes float64
	Capability   runtimeprofile.Capability
	// Recent successful invocations of this exact approval and cache class.
	Samples                     int
	ServiceSeconds, ResultBytes float64
}

type RuntimeDecision struct {
	Device       string              `json:"device,omitempty"`
	Edges        int                 `json:"input_edges,omitempty"`
	Profile      runtimeprofile.Kind `json:"profile"`
	Version      string              `json:"version"`
	Architecture string              `json:"architecture"`
	ImageCached  bool                `json:"image_cached"`
	ProjectBytes int64               `json:"cached_project_bytes"`
	Dependencies uint32              `json:"prepared_dependencies"`
	BuildCached  bool                `json:"build_cached"`
	Storage      float64             `json:"available_storage_bytes"`
	Required     float64             `json:"required_storage_bytes"`
	Preparation  float64             `json:"preparation_seconds"`
	Retrieval    float64             `json:"artifact_seconds"`
	ResultBytes  float64             `json:"estimated_result_bytes"`
	Samples      int                 `json:"history_samples"`
	Network      float64             `json:"network_bytes_per_second"`
	Source       string              `json:"estimate_source"`
	Reason       string              `json:"reason"`
	Rejected     map[string]int      `json:"excluded,omitempty"`
}

func (t RuntimeTask) storage(c runtimeprofile.Capability) float64 {
	// Host staging and safety margin. Container tmpfs is charged to RAM.
	n := float64(MiB) + t.Bytes + float64(c.ProjectBytes)
	if t.Profile.Kind == runtimeprofile.FFmpeg {
		n += 64 * MiB
	}
	return n
}
func (t RuntimeTask) exclude(w RuntimeWorker) string {
	c := w.Capability
	switch {
	case !w.Compatible || w.ID != t.Owner && !slices.Contains(t.Placement.AdditionalWorkers, w.ID):
		return "authorization"
	case !w.capable(t.Task) || w.Queued >= w.Slots:
		return "capacity"
	case c.Status != runtimeprofile.Ready || c.Profile != t.Profile || !c.Valid():
		return "runtime"
	case c.Version != t.Version:
		return "version"
	case !runtimeprofile.SupportedArch(w.Architecture) || c.Architecture != w.Architecture || t.Placement.Architecture != "" && t.Placement.Architecture != w.Architecture:
		return "architecture"
	case c.ReadyApproval != t.Approval:
		return "project_or_dependencies"
	case !(w.StorageBytes >= t.storage(c)):
		return "storage"
	}
	return ""
}

func (t RuntimeTask) estimate(w RuntimeWorker) (RuntimeDecision, float64, float64) {
	c := w.Capability
	n := rate(w.Network, 32*MiB)
	speed := rate(w.Benchmark, 200*MiB) / (200 * MiB)
	// Priors in seconds at one reference core. No image pull or remote ZIP
	// transfer is available. The local ZIP is rehashed even on a cache hit.
	prep := .25 + float64(c.ProjectBytes)/(100*MiB) + float64(c.DependencyCount)*.01
	work := .75 + t.Bytes/(50*MiB)
	out := float64(64 << 10)
	switch {
	case c.BuildCached:
		prep = .15 + float64(c.ProjectBytes)/(100*MiB)
		work = .05
	case c.Kind.Build() || c.Kind == runtimeprofile.Java:
		work = 4
	case c.Kind == runtimeprofile.GCC || c.Kind == runtimeprofile.Clang:
		work = 1.5
	case c.Kind == runtimeprofile.FFmpeg:
		work = 1 + t.Bytes/(4*MiB)
		out = min(64*MiB, max(64<<10, t.Bytes))
	case c.Kind == runtimeprofile.Scientific:
		out = 4096
	}
	compute := work / (max(.1, t.CPU) * max(.1, speed))
	source := "profile_prior"
	if w.Samples > 0 && w.ServiceSeconds > 0 {
		// The store removes prior input and estimated artifact transfer.
		// Reprice both directions with the current network estimate.
		out = w.ResultBytes
		service := max(.01, w.ServiceSeconds)
		prep = min(prep, .9*service)
		compute = service - prep
		source = "approval_history"
	}
	detail := RuntimeDecision{Network: n, Profile: c.Kind, Version: c.Version, Architecture: w.Architecture, Storage: w.StorageBytes, Required: t.storage(c), ImageCached: true, ProjectBytes: c.ProjectBytes, Dependencies: c.DependencyCount, BuildCached: c.BuildCached, Preparation: prep, Retrieval: out/n + w.latency(), ResultBytes: out, Samples: w.Samples, Source: source}
	detail.Device, detail.Edges = t.Device, t.Dependencies
	return detail, t.Bytes/n + float64(max(1, t.Dependencies))*w.latency(), compute
}

// ChooseRuntime preserves the four policies and fairness order. Only source
// nodes may briefly defer to a busy peer. A running lease never moves.
func (p Policy) ChooseRuntime(now time.Time, t RuntimeTask, fleet []RuntimeWorker) (Decision, error) {
	deviceOK := t.Device == "" || t.Device == "cpu" || t.Device == "cuda" && (t.Profile.Kind == runtimeprofile.Scientific || t.Profile.Kind == runtimeprofile.Blender)
	if !p.Valid() || !deviceOK || t.Dependencies < 0 || t.Dependencies > 16 ||
		!t.Profile.Kind.Valid() || !runtimeprofile.ValidImageID(t.Profile.ImageID) || !runtimeprofile.ValidVersion(t.Version) ||
		!runtimeprofile.ValidImageID("sha256:"+t.Approval) || !t.Placement.ValidFor(t.Owner) ||
		!(t.CPU > 0 && t.CPU <= 1) || t.RAM < 64 || !(t.Bytes >= 0 && t.Bytes <= 256*MiB) {
		return Decision{}, errors.New("invalid runtime scheduling request")
	}
	var best, preferred Decision
	// Keep candidate details on the stack. Only the winner escapes to the audit record.
	var bestDetail, preferredDetail RuntimeDecision
	var incumbent, preferredWorker Worker
	excluded := make(map[string]int)
	eligible := 0
	for _, w := range fleet {
		if reason := t.exclude(w); reason != "" {
			excluded[reason]++
			continue
		}
		eligible++
		detail, transfer, compute := t.estimate(w)

		bench := rate(w.Benchmark, 200*MiB)
		reliability := unit(w.Reliability)
		seconds := (detail.Preparation + transfer + compute + detail.Retrieval) / max(.25, reliability)
		// The throughput feature uses invocations per second for this workload.
		features := [7]float64{unit(w.FreeCPU / float64(w.CPU)), unit(float64(w.FreeRAM) / float64(w.RAM)), 1 - unit(float64(w.Queued)/float64(w.Slots)), 1 / (1 + detail.Preparation + compute), bench / (bench + 200*MiB), w.networkScore(t.Bytes + detail.ResultBytes), reliability}
		d := Decision{Worker: w.ID, Strategy: p.Strategy, RTT: w.latency(), Features: features, Transfer: transfer, Compute: compute, Seconds: seconds, JobSeconds: seconds, CPUAvailable: w.FreeCPU, RAMAvailable: w.FreeRAM, QueueDepth: w.Queued, InputBytes: t.Bytes, Fairness: !w.WaitingSince.IsZero() && now.Sub(w.WaitingSince) >= p.FairWait}
		switch p.Strategy {
		case LeastLoaded:
			d.Score = (features[0] + features[1] + features[2]) / 3
		case Weighted:
			var total float64
			for i, weight := range p.Weights {
				total += weight
				d.Score += weight * features[i]
			}
			d.Score /= total
		case CompletionTime:
			d.Score = 1 / (1 + seconds)
		}
		if w.ID == t.Preferred {
			preferred, preferredWorker, preferredDetail = d, w.Worker, detail
		}
		if best.Worker == "" || better(d, w.Worker, best, incumbent) {
			best, incumbent, bestDetail = d, w.Worker, detail
		}
	}
	if best.Worker == "" {
		return Decision{}, nil
	}
	reason := string(p.Strategy)
	if best.Fairness {
		reason = "fair_wait"
	} else if p.Strategy == CompletionTime && p.Elastic.Enabled && preferred.Worker != "" && preferred.Worker != best.Worker {
		gain := preferred.Seconds - best.Seconds
		if now.Sub(t.PlannedAt) < p.Elastic.Cooldown {
			best, incumbent, bestDetail = preferred, preferredWorker, preferredDetail
			reason = "cooldown"
		} else if gain < math.Max(p.Elastic.MinGain.Seconds(), preferred.Seconds*float64(p.Elastic.MinPercent)/100) {
			best, incumbent, bestDetail = preferred, preferredWorker, preferredDetail
			reason = "below_minimum_gain"
		} else {
			reason = "faster_after_costs"
		}
	}
	// A short wait for a measured, faster peer can beat starting the
	// last few shards on a straggler. This never leases a busy worker.
	if t.Graph && t.Dependencies == 0 && t.Remaining > 0 && !best.Fairness && p.Elastic.Enabled && p.Strategy == CompletionTime && !incumbent.WaitingSince.IsZero() && now.Sub(incumbent.WaitingSince) < p.PollWindow {
		for _, w := range fleet {
			if w.Queued != 1 || w.BusySeconds <= 0 || w.BusySeconds > p.PollWindow.Seconds() || w.Samples == 0 || w.ServiceSeconds <= 0 {
				continue
			}
			w.Queued = 0
			if t.exclude(w) != "" {
				continue
			}
			cost, transfer, compute := t.estimate(w)
			finish := w.BusySeconds + float64(t.Remaining)*(cost.Preparation+transfer+compute+cost.Retrieval)/max(.25, unit(w.Reliability))
			if best.Seconds-finish > math.Max(p.Elastic.MinGain.Seconds(), best.Seconds*float64(p.Elastic.MinPercent)/100) {
				return Decision{}, nil
			}
		}
	}
	best.Runtime = &bestDetail
	best.Runtime.Reason = reason
	best.Runtime.Rejected = excluded
	best.Scored, best.Eligible = eligible, eligible
	return best, nil
}

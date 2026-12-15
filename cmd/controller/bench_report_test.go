package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

type benchForecast struct {
	ElapsedS                   float64
	Confidence                 string
	ExecutionS, LowerS, UpperS *int64
	ActualExecutionS           float64
}
type benchLimit struct {
	Agent                      string
	MemoryMiB                  uint32
	InjectedBenchmarkBytesPerS uint64
	InjectedDelayMS            int64
}
type benchResult struct {
	PeakActive, LeaseSeconds                                                   int
	Profiles                                                                   []benchLimit
	RestoreMS                                                                  *float64
	Request                                                                    json.RawMessage
	Scenario, Operation                                                        string
	Trial, ConfiguredAgents, Contributors, Partitions, Attempts, Registrations int
	CheckpointEvery, CheckpointWrites, RestoredBatches                         int
	InputSHA256, ReferenceSHA256, ArtifactSHA256                               string
	InputBytes, OutputBytes, Records                                           int
	WallS, ExecutionS, ArtifactS, RecordsPerS, MiBPerS                         float64
	Speedup, CheckpointDeltaS                                                  *float64
	SuccessfulClaims                                                           int
	ClaimMS, CheckpointMS                                                      float64
	Transfers                                                                  int
	TransferBytes                                                              int64
	TransferMS                                                                 *float64
	HostSamples                                                                int
	HostMeanCPUPercent, HostPeakRAMPercent                                     *float64
	Forecasts                                                                  []benchForecast
	ETAMeanAbsoluteErrorS                                                      *float64
	ETAPointSamples, ETARangeSamples, ETARangeHits                             int
	FaultAtS, RecoveryS                                                        *float64
	SuccessfulPartitions                                                       map[string]int
}
type benchReport struct {
	Schema, Environment, StartedUTC, Go, OS, Architecture, ImageID, Policy string
	HostLogicalCPUs                                                        int
	HostRAMBytes                                                           *uint64
	Repetitions, Partitions, MaxAgents, InitialStaggerMS                   int
	Scenarios                                                              []string
	Runs                                                                   []benchResult
}

func point(x float64) *float64 { return &x }
func (r *benchResult) forecasts() {
	var sum float64
	var n int
	for i, p := range r.Forecasts {
		actual := r.ExecutionS - p.ElapsedS
		r.Forecasts[i].ActualExecutionS = actual
		if p.LowerS != nil && p.UpperS != nil && actual > 0 {
			r.ETARangeSamples++
			total := actual + r.ArtifactS
			if total >= float64(*p.LowerS) && total <= float64(*p.UpperS) {
				r.ETARangeHits++
			}
		}
		if p.ExecutionS != nil && actual > 0 {
			sum += math.Abs(float64(*p.ExecutionS) - actual)
			n++
		}
	}
	r.ETAPointSamples = n
	if n > 0 {
		r.ETAMeanAbsoluteErrorS = point(sum / float64(n))
	}
}
func (b *benchReport) add(r benchResult) {
	r.forecasts()
	for _, base := range b.Runs {
		if base.Trial != r.Trial || base.Operation != r.Operation || base.InputSHA256 != r.InputSHA256 || base.ArtifactSHA256 != r.ArtifactSHA256 || base.CheckpointEvery != 0 || base.Scenario != "scale" {
			continue
		}
		if r.Scenario == "checkpoint" && base.ConfiguredAgents == r.ConfiguredAgents && r.Contributors == base.Contributors {
			r.CheckpointDeltaS = point(r.WallS - base.WallS)
		}
		if (r.Scenario == "scale" || r.Scenario == "heterogeneous") && base.ConfiguredAgents == 1 && base.Contributors == 1 && r.Contributors == r.ConfiguredAgents && r.WallS > 0 {
			r.Speedup = point(base.WallS / r.WallS)
		}
	}
	b.Runs = append(b.Runs, r)
}
func pretty(n *float64) string {
	if n == nil {
		return "—"
	}
	return fmt.Sprintf("%.3f", *n)
}
func (b benchReport) markdown() string {
	var w strings.Builder
	fmt.Fprintf(&w, "# GRID local benchmarks\n\n%s. %s, %s/%s, %d logical CPUs, %s.\n\nImage `%s`. %d partitions, %d repetition(s), %s scheduling, %d ms between initial agent launches.\n\n", b.Environment, b.Go, b.OS, b.Architecture, b.HostLogicalCPUs, b.StartedUTC, b.ImageID, b.Partitions, b.Repetitions, b.Policy, b.InitialStaggerMS)
	w.WriteString("All rows passed independent byte comparison and SHA-256 checks. Agents share one host. Peak active counts overlapping successful attempts. A dash indicates no comparable observation. Times include submission through artifact download. Speedup compares matched trials with one local agent.\n\n")
	w.WriteString("| Trial | Scenario | Operation | Contributing / configured | Peak active | Wall s | Speedup × | Records/s | MiB/s | Claim ms | Transfer ms | Checkpoint ms | Δ wall s | Recovery s | ETA MAE s | ETA range hits | CPU % | RAM peak % |\n|---:|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	for _, r := range b.Runs {
		cp := "—"
		if r.CheckpointWrites > 0 {
			cp = pretty(&r.CheckpointMS)
		}
		fmt.Fprintf(&w, "| %d | %s | %s | %d / %d | %d | %.3f | %s | %.2f | %.3f | %.3f | %s | %s | %s | %s | %s | %d/%d | %s | %s |\n", r.Trial, r.Scenario, r.Operation, r.Contributors, r.ConfiguredAgents, r.PeakActive, r.WallS, pretty(r.Speedup), r.RecordsPerS, r.MiBPerS, r.ClaimMS, pretty(r.TransferMS), cp, pretty(r.CheckpointDeltaS), pretty(r.RecoveryS), pretty(r.ETAMeanAbsoluteErrorS), r.ETARangeHits, r.ETARangeSamples, pretty(r.HostMeanCPUPercent), pretty(r.HostPeakRAMPercent))
	}
	w.WriteString("\nClaim and checkpoint columns sum successful RPC round trips. Transfer sums controller input streaming time including storage and validation. These intervals can overlap. CPU and RAM are host-wide. Recovery ends at the replacement lease. The JSON contains raw forecasts, counts and checksums.\n")
	if b.Repetitions > 1 {
		groups := map[string][]float64{}
		for _, r := range b.Runs {
			key := fmt.Sprintf("%s / %s / %d of %d agents", r.Scenario, r.Operation, r.Contributors, r.ConfiguredAgents)
			groups[key] = append(groups[key], r.WallS)
		}
		var keys []string
		for k := range groups {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		w.WriteString("\n## Total times across trials\n\n| Configuration | Runs | Min s | Median s | Max s |\n|---|---:|---:|---:|---:|\n")
		for _, k := range keys {
			v := groups[k]
			sort.Float64s(v)
			n := len(v)
			fmt.Fprintf(&w, "| %s | %d | %.3f | %.3f | %.3f |\n", k, n, v[0], (v[(n-1)/2]+v[n/2])/2, v[n-1])
		}
	}
	return w.String()
}
func (b benchReport) save(t *testing.T, dir string) {
	t.Helper()
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{"report.json": append(data, '\n'), "report.md": []byte(b.markdown())} {
		tmp := filepath.Join(dir, name+".tmp")
		if err = os.WriteFile(tmp, body, 0600); err != nil {
			t.Fatal(err)
		}
		if err = os.Rename(tmp, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
}
func TestBenchmarkReport(t *testing.T) {
	var b benchReport
	base := benchResult{Operation: "text.words", Scenario: "scale", Trial: 1, ConfiguredAgents: 1, Contributors: 1, WallS: 4, InputSHA256: "x", ArtifactSHA256: "y"}
	b.add(base)
	parallel := base
	parallel.ConfiguredAgents = 2
	parallel.Contributors = 2
	parallel.WallS = 2
	parallel.ExecutionS = 1.8
	seconds := int64(2)
	lower, upper := int64(1), int64(2)
	parallel.Forecasts = []benchForecast{{ElapsedS: 0.3, ExecutionS: &seconds}, {ElapsedS: 0.4, LowerS: &lower, UpperS: &upper}}
	b.add(parallel)
	if b.Runs[1].ETARangeHits != 1 || b.Runs[1].ETARangeSamples != 1 || b.Runs[1].ETAPointSamples != 1 || *b.Runs[1].Speedup != 2 || *b.Runs[1].ETAMeanAbsoluteErrorS != 0.5 {
		t.Fatal("invalid timing math")
	}
	parallel.Contributors = 1
	b.add(parallel)
	parallel.Contributors = 2
	parallel.Trial = 2
	b.add(parallel)
	parallel.Trial = 1
	parallel.InputSHA256 = "changed"
	b.add(parallel)
	for _, r := range b.Runs[2:] {
		if r.Speedup != nil {
			t.Fatal("invalid comparison")
		}
	}
	base.Scenario = "checkpoint"
	base.CheckpointEvery = 256
	base.WallS = 3.5
	b.add(base)
	if *b.Runs[5].CheckpointDeltaS != -.5 || b.Runs[5].ETAMeanAbsoluteErrorS != nil {
		t.Fatal("invalid missing value or delta")
	}
	b.Repetitions = 2
	dir := t.TempDir()
	b.save(t, dir)
	data, err := os.ReadFile(filepath.Join(dir, "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	var roundtrip benchReport
	if json.Unmarshal(data, &roundtrip) != nil || roundtrip.markdown() != b.markdown() {
		t.Fatal("report not reproducible")
	}
}

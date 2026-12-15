package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func (r benchResult) checkEvidence() error {
	if r.ConfiguredAgents < 1 || r.ConfiguredAgents > 4 || len(r.Profiles) != r.ConfiguredAgents || len(r.SuccessfulPartitions) != r.ConfiguredAgents {
		return fmt.Errorf("worker count")
	}
	seen := make(map[string]bool)
	for _, profile := range r.Profiles {
		if n, ok := r.SuccessfulPartitions[profile.Agent]; !ok || n < 0 || profile.Agent == "" || seen[profile.Agent] {
			return fmt.Errorf("worker distribution")
		}
		seen[profile.Agent] = true
	}
	if r.Scenario == "scale" || r.Scenario == "heterogeneous" {
		if r.CheckpointEvery != 0 || r.CheckpointWrites != 0 {
			return fmt.Errorf("unexpected checkpoints")
		}
	} else if r.CheckpointEvery != benchRows/2 || r.CheckpointWrites != r.Partitions || r.Operation != "text.words" {
		return fmt.Errorf("checkpoint interval")
	}
	switch r.Scenario {
	case "scale", "heterogeneous", "checkpoint":
		if r.FaultAtS != nil || r.RecoveryS != nil || r.Attempts != r.Partitions || r.Registrations != r.ConfiguredAgents || r.RestoredBatches != 0 {
			return fmt.Errorf("clean scenario")
		}
	case "join":
		if r.FaultAtS == nil || r.ConfiguredAgents != 2 || r.Registrations != 2 || r.Contributors != 2 || r.RecoveryS != nil || r.Attempts != r.Partitions || r.RestoredBatches != 0 {
			return fmt.Errorf("join")
		}
	case "network", "restart", "reconnect", "shutdown", "battery":
		if r.FaultAtS == nil || r.RecoveryS == nil || *r.RecoveryS < 0 || r.RestoredBatches != 1 || r.Registrations < 2 || r.Attempts != r.Partitions+1 {
			return fmt.Errorf("recovery")
		}
	default:
		return fmt.Errorf("unrecognized scenario")
	}
	return nil
}

func TestBenchmarkRejectMissingEvidence(t *testing.T) {
	r := benchResult{
		Scenario: "reconnect", Operation: "text.words", ConfiguredAgents: 1,
		Profiles: []benchLimit{{Agent: "agent"}}, SuccessfulPartitions: map[string]int{"agent": 8},
		Registrations: 2, Partitions: 8, Attempts: 9, FaultAtS: point(1), RecoveryS: point(12),
		RestoredBatches: 1, CheckpointEvery: benchRows / 2, CheckpointWrites: 8,
	}
	if err := r.checkEvidence(); err != nil {
		t.Fatal(err)
	}
	r.RestoredBatches = 0
	if r.checkEvidence() == nil {
		t.Fatal("missing restore accepted")
	}
	r.Scenario = "join"
	r.Attempts, r.RecoveryS, r.Contributors = 8, nil, 1
	if r.checkEvidence() == nil {
		t.Fatal("missing second worker accepted")
	}
	r.Scenario, r.FaultAtS, r.Registrations = "checkpoint", nil, 1
	r.CheckpointWrites = 0
	if r.checkEvidence() == nil {
		t.Fatal("missing checkpoint publications accepted")
	}
}

// Recompute hashes and derived fields from a previously exported run. This
// detects inconsistent results. It cannot authenticate a benchmark operator.
func verifyBenchReport(t *testing.T, root string) {
	t.Helper()
	name := os.Getenv("GRID_BENCH_RUN")
	if !filepath.IsLocal(name) || name != filepath.Base(name) || name == "." {
		t.Fatal("set GRID_BENCH_RUN to a benchmark directory name")
	}
	dir := filepath.Join(root, name)
	data, err := os.ReadFile(filepath.Join(dir, "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	var report benchReport
	if err = json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if report.Schema != "grid-bench/v1" || report.Partitions < 4 || report.Partitions > 16 || report.Repetitions < 1 || report.Repetitions > 10 || report.MaxAgents < 1 || report.MaxAgents > 4 {
		t.Fatal("unsupported report or settings")
	}
	cases := benchFixtures(t, report.Partitions)
	byKind := map[string]benchCase{}
	for _, c := range cases {
		byKind[c.Kind] = c
		path := filepath.Join(dir, "fixtures", c.Kind)
		check := func(file string, want []byte) {
			got, err := os.ReadFile(filepath.Join(path, file))
			if err != nil || !bytes.Equal(got, want) {
				t.Fatal("changed fixture", c.Kind, file)
			}
		}
		for _, f := range c.Files {
			check(filepath.Join("inputs", f.Name), f.Data)
		}
		check("reference.bin", c.Reference)
		check("reference.sha256", []byte(digest(c.Reference)+"  reference.bin\n"))
		check("job.json", []byte(c.body(0)+"\n"))
		if c.Kind == "text.words" {
			check("checkpoint.json", []byte(c.body(benchRows/2)+"\n"))
		}
	}
	var want []string
	for trial := 1; trial <= report.Repetitions; trial++ {
		for _, s := range report.Scenarios {
			key := func(scenario, kind string) string { return fmt.Sprintf("%d/%s/%s", trial, scenario, kind) }
			if strings.HasPrefix(s, "scale-") || s == "heterogeneous" {
				for _, c := range cases {
					want = append(want, key(s, c.Kind))
					if c.Kind == "text.words" && s != "heterogeneous" {
						want = append(want, key("checkpoint", c.Kind))
					}
				}
			} else {
				want = append(want, key(s, "text.words"))
			}
		}
	}
	if len(report.Runs) == 0 || len(report.Runs) != len(want) {
		t.Fatal("incomplete benchmark matrix")
	}
	rebuilt := report
	rebuilt.Runs = nil
	for i, original := range report.Runs {
		r := original
		scenario := r.Scenario
		if scenario == "scale" {
			scenario = fmt.Sprintf("scale-%d", r.ConfiguredAgents)
		}
		if fmt.Sprintf("%d/%s/%s", r.Trial, scenario, r.Operation) != want[i] {
			t.Fatal("unexpected run", i)
		}
		c := byKind[r.Operation]
		input, size := c.input()
		var compact bytes.Buffer
		if err := json.Compact(&compact, r.Request); err != nil || compact.String() != c.body(r.CheckpointEvery) {
			t.Fatal("wrong job configuration", i)
		}
		if r.InputSHA256 != input || r.InputBytes != size || r.ReferenceSHA256 != digest(c.Reference) || r.ArtifactSHA256 != r.ReferenceSHA256 || r.OutputBytes != len(c.Reference) || r.Records != c.Records {
			t.Fatal("wrong digest or workload size", i)
		}
		if r.WallS <= 0 || r.ExecutionS <= 0 || r.Partitions != report.Partitions || r.SuccessfulClaims != r.Attempts || r.PeakActive < 1 || r.PeakActive > r.Contributors {
			t.Fatal("invalid execution measurements", i)
		}
		if err := r.checkEvidence(); err != nil {
			t.Fatal("invalid evidence", i, err)
		}
		completed, workers := 0, 0
		for _, n := range r.SuccessfulPartitions {
			completed += n
			if n > 0 {
				workers++
			}
		}
		if workers != r.Contributors || completed != r.Partitions {
			t.Fatal("invalid partition distribution", i)
		}
		r.Forecasts = append([]benchForecast(nil), r.Forecasts...)
		r.ETARangeHits = 0
		r.ETARangeSamples = 0
		r.Speedup = nil
		r.CheckpointDeltaS = nil
		r.ETAMeanAbsoluteErrorS = nil
		r.RecordsPerS = float64(c.Records) / r.WallS
		r.MiBPerS = float64(size) / (1 << 20) / r.WallS
		rebuilt.add(r)
		if !reflect.DeepEqual(rebuilt.Runs[i], original) {
			t.Fatal("inconsistent derived measurements", i)
		}
	}
	md, err := os.ReadFile(filepath.Join(dir, "report.md"))
	if err != nil || string(md) != rebuilt.markdown() {
		t.Fatal("report.md differs from report.json")
	}
	t.Log("verified", len(report.Runs), "runs and", len(cases), "fixture sets")
}

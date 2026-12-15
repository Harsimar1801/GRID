package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"grid.local/grid/internal/hardware"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/scheduler"
)

func benchInt(t *testing.T, key string, defaultValue, minimum, maximum int) int {
	t.Helper()
	raw := os.Getenv(key)
	if raw == "" {
		return defaultValue
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < minimum || n > maximum {
		t.Fatalf("%s must be %d..%d", key, minimum, maximum)
	}
	return n
}

func benchDir(t *testing.T, mode string) string {
	t.Helper()
	root, err := filepath.Abs("../../.tools/benchmarks")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(root, mode+"-")
	if err != nil {
		t.Fatal(err)
	}
	t.Log("benchmark report directory", dir)
	return dir
}

func TestGRIDBench(t *testing.T) {
	mode := os.Getenv("GRID_BENCH")
	if mode == "" {
		t.Skip("opt in with GRID_BENCH=all, matrix or faults")
	}
	if mode == "verify" {
		verifyBenchReport(t, "../../.tools/benchmarks")
		return
	}
	if mode == "fixtures" {
		parts := benchInt(t, "GRID_BENCH_PARTITIONS", 8, 4, 16)
		exportBenchFixtures(t, benchDir(t, mode), benchFixtures(t, parts))
		return
	}
	if mode != "all" && mode != "matrix" && mode != "faults" {
		t.Fatal("invalid GRID_BENCH")
	}
	image := os.Getenv("GRID_TEST_IMAGE_ID")
	if os.Getenv("GRID_TEST_CLUSTER") != "true" || os.Getenv("GRID_TEST_DATABASE_URL") == "" || image == "" {
		t.Fatal("set GRID_TEST_CLUSTER=true, GRID_TEST_DATABASE_URL and GRID_TEST_IMAGE_ID")
	}
	cap := benchInt(t, "GRID_BENCH_AGENTS", 4, 1, 4)
	if mode != "matrix" && cap < 2 {
		t.Fatal("fault suite requires at least two agents")
	}
	parts := benchInt(t, "GRID_BENCH_PARTITIONS", 8, 4, 16)
	stagger := benchInt(t, "GRID_BENCH_STAGGER_MS", 100, 0, 500)
	repeats := benchInt(t, "GRID_BENCH_TRIALS", 1, 1, 10)
	scenarios := []string{}
	if mode != "faults" {
		for i := 1; i <= cap; i++ {
			scenarios = append(scenarios, fmt.Sprintf("scale-%d", i))
		}
		if cap > 1 {
			scenarios = append(scenarios, "heterogeneous")
		}
	}
	if mode != "matrix" {
		scenarios = append(scenarios, "shutdown", "reconnect", "join", "network", "battery", "restart")
	}
	host := hardware.New(".")
	info := host.Sample(t.Context())
	policy := scheduler.Defaults()
	report := benchReport{
		Schema: "grid-bench/v1", Environment: "Local Go agents with simulated profiles, real TLS and Docker on one shared host",
		StartedUTC: time.Now().UTC().Format(time.RFC3339),
		Go:         runtime.Version(), OS: runtime.GOOS, Architecture: runtime.GOARCH,
		HostLogicalCPUs: runtime.NumCPU(), HostRAMBytes: info.RamTotalBytes,
		ImageID: image, Policy: string(policy.Strategy),
		Repetitions: repeats, Partitions: parts, MaxAgents: cap,
		InitialStaggerMS: stagger, Scenarios: scenarios,
	}
	dir := benchDir(t, mode)
	cases := benchFixtures(t, parts)
	exportBenchFixtures(t, dir, cases)
	var textCase benchCase
	for _, c := range cases {
		if c.Kind == "text.words" {
			textCase = c
		}
	}
	engines := make(map[uint32][]*sandbox.Docker)
	engine := func(i int, ram uint32) *sandbox.Docker {
		for len(engines[ram]) <= i {
			d, err := sandbox.New(t.Context(), image, 1, ram, 1)
			if err != nil {
				t.Fatal(err)
			}
			if !d.SupportsPredefined() {
				t.Fatal("build the current GRID workload image")
			}
			engines[ram] = append(engines[ram], d)
		}
		return engines[ram][i]
	}
	finished := 0
	for trial := 1; trial <= repeats; trial++ {
		for index, name := range scenarios {
			ok := t.Run(fmt.Sprintf("trial-%02d/%s", trial, name), func(t *testing.T) {
				cfg := storageConfig(t)
				cfg.Scheduling = policy
				cfg.DatasetMaxFile = 4 << 20
				cfg.DatasetQuota = 64 << 20
				scenario := name
				count := 1
				fault := false
				switch name {
				case "scale-1", "scale-2", "scale-3", "scale-4":
					scenario = "scale"
					count = int(name[len(name)-1] - '0')
				case "heterogeneous":
					count = min(cap, 3)
				default:
					fault = true
					cfg.LeaseSeconds = 12
					if name == "join" || name == "battery" || name == "shutdown" {
						count = 2
					}
				}
				var pool []*sandbox.Docker
				for i := 0; i < count; i++ {
					if scenario == "heterogeneous" {
						pool = append(pool, engine(0, 128<<i))
					} else {
						pool = append(pool, engine(i, 128))
					}
				}
				b := benchCluster{live: start(t, cfg), db: credentialStore(t, cfg), host: host, stagger: time.Duration(stagger) * time.Millisecond}
				defer b.clean(t)
				finished++
				profiles := benchNodes(t, b.live, index, pool, scenario == "heterogeneous")
				run := func(c benchCase, which string) {
					var nodes []*benchNode
					for _, p := range profiles {
						nodes = append(nodes, &benchNode{benchProfile: p, hit: make(chan string, 1), release: make(chan struct{})})
					}
					r := b.run(t, c, nodes, which, trial, parts, fault)
					report.add(r)
					t.Logf("verified %s %s: %d/%d agents, %.3f seconds", which, c.Kind, r.Contributors, r.ConfiguredAgents, r.WallS)
				}
				if fault {
					run(textCase, scenario)
					return
				}
				for _, c := range cases {
					run(c, scenario)
					if scenario == "scale" && c.Kind == "text.words" {
						run(c, "checkpoint")
					}
				}
			})
			if !ok {
				t.Fatal("benchmark aborted, no complete report published")
			}
		}
	}
	if finished != len(scenarios)*repeats {
		t.Fatal("incomplete run: use GRID_BENCH to select scenarios, not a subtest filter")
	}
	report.save(t, dir)
}

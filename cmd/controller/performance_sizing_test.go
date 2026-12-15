package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"grid.local/grid/internal/hardware"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/scheduler"
)

func TestThroughputPartitionProfile(t *testing.T) {
	cfg := storageConfig(t)
	b := benchCluster{live: start(t, cfg), db: credentialStore(t, cfg)}
	defer b.clean(t)
	ds := b.upload(t, benchCase{Format: "text", Files: []benchFile{{"input.txt", []byte(strings.Repeat("value\n", 2000))}}})
	raw := func(op, extra string, checkpoint int) string {
		return fmt.Sprintf(`{"operation":{"kind":%q},"checkpoint_records":%d%s}`, op, checkpoint, extra)
	}
	for _, tc := range []struct {
		request       string
		status, parts int
	}{
		{raw("text.lines", "", 0), 201, 2},
		{raw("text.lines", `,"partition_profile":"throughput"`, 0), 201, 1},
		{raw("text.lines", `,"partition_profile":"throughput","max_records":1000`, 0), 201, 2},
		{raw("text.lines", `,"partition_profile":"throughput"`, 500), 400, 0},
		{raw("text.words", `,"partition_profile":"throughput"`, 0), 400, 0},
		{raw("text.stats", `,"partition_profile":"unknown"`, 0), 400, 0},
	} {
		var got struct{ Partitions int }
		if err := b.request("POST", ds+"/jobs", tc.request, tc.status, &got); err != nil || got.Partitions != tc.parts {
			t.Fatalf("request %s: got %+v, err %v", tc.request, got, err)
		}
	}
}

// Measure the existing submission and the opt-in profile back to back with
// actual Docker execution and a byte-exact independent text reference.
func TestPerformancePartitionSizing(t *testing.T) {
	if os.Getenv("GRID_PERF_SIZING") != "true" {
		t.Skip("set GRID_PERF_SIZING=true for the live partition-size comparison")
	}
	cfg := storageConfig(t)
	cfg.DatasetMaxFile, cfg.DatasetQuota = 4<<20, 64<<20
	cfg.Scheduling = scheduler.Defaults()
	b := benchCluster{live: start(t, cfg), db: credentialStore(t, cfg), host: hardware.New("."), stagger: 100 * time.Millisecond}
	defer b.clean(t)
	image := os.Getenv("GRID_TEST_IMAGE_ID")
	engines := make([]*sandbox.Docker, 2)
	for i := range engines {
		d, err := sandbox.New(t.Context(), image, 1, 128, 1)
		if err != nil {
			t.Fatal(err)
		}
		engines[i] = d
	}
	for _, records := range []int{512, 16384} {
		line := strings.Repeat("a", 127) + "\n"
		length := records * len(line)
		c := benchCase{Kind: "text.stats", Format: "text", Records: records,
			Files:     []benchFile{{"input.txt", []byte(strings.Repeat(line, records))}},
			Reference: fmt.Appendf(nil, `{"lines":%d,"words":%d,"runes":%d,"bytes":%d}`+"\n", records, records, length, length)}
		for trial := 1; trial <= 3; trial++ {
			for j := 0; j < 2; j++ {
				wide := (j+trial)%2 == 0
				parts := (records + 999) / 1000
				extra := ""
				if wide {
					extra = `,"partition_profile":"throughput"`
					parts = 1
					if records == 16384 {
						parts = 8
					}
				}
				profiles := benchNodes(t, b.live, trial*10+j+records, engines, false)
				var nodes []*benchNode
				for _, profile := range profiles {
					nodes = append(nodes, &benchNode{benchProfile: profile, hit: make(chan string, 1), release: make(chan struct{})})
				}
				body := `{"operation":{"kind":"text.stats"},"checkpoint_records":0` + extra + `}`
				r := b.runRequest(t, c, nodes, "scale", trial, parts, false, body)
				data, err := json.Marshal(r)
				if err != nil {
					t.Fatal(err)
				}
				t.Logf("PERF_SIZING %s", data)
			}
		}
	}
}

// Recheck an outlying matrix cell without building the console or profiling
// during the trial. Alternate launch order. Record actual contributors even
// when the second poller never receives a task.
func TestPerformanceSortScaling(t *testing.T) {
	if os.Getenv("GRID_PERF_SORT") != "true" {
		t.Skip("set GRID_PERF_SORT=true for the repeated sort comparison")
	}
	const parts = 4
	cfg := storageConfig(t)
	cfg.DatasetMaxFile, cfg.DatasetQuota = 4<<20, 64<<20
	cfg.Scheduling = scheduler.Defaults()
	engines := make([]*sandbox.Docker, 2)
	for i := range engines {
		d, err := sandbox.New(t.Context(), os.Getenv("GRID_TEST_IMAGE_ID"), 1, 128, 1)
		if err != nil {
			t.Fatal(err)
		}
		engines[i] = d
	}
	var c benchCase
	for _, fixture := range benchFixtures(t, parts) {
		if fixture.Kind == "csv.sort" {
			c = fixture
		}
	}
	if c.Kind == "" {
		t.Fatal("missing sort fixture")
	}
	for trial := 1; trial <= 3; trial++ {
		for j := range 2 {
			n := 1 + (trial+j)%2
			t.Run(fmt.Sprintf("trial-%d/agents-%d", trial, n), func(t *testing.T) {
				cluster := benchCluster{live: start(t, cfg), db: credentialStore(t, cfg), host: hardware.New("."), stagger: 100 * time.Millisecond}
				defer cluster.clean(t)
				var nodes []*benchNode
				for _, profile := range benchNodes(t, cluster.live, trial*10+n, engines[:n], false) {
					nodes = append(nodes, &benchNode{benchProfile: profile, hit: make(chan string, 1), release: make(chan struct{})})
				}
				r := cluster.run(t, c, nodes, "scale", trial, parts, false)
				if r.TransferMS == nil {
					t.Fatal("missing transfer measurement")
				}
				t.Logf("PERF_SORT trial=%d agents=%d contributors=%d overlap=%d wall_s=%.4f claim_ms=%.2f transfer_ms=%.2f artifact_ms=%.2f", trial, n, r.Contributors, r.PeakActive, r.WallS, r.ClaimMS, *r.TransferMS, r.ArtifactS*1000)
			})
		}
	}
}

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/transport"
	"grid.local/grid/internal/worker"
	"grid.local/grid/internal/workload/buildjob"
)

func TestBuildWorkerEndToEnd(t *testing.T) {
	image, datasetImage := os.Getenv("GRID_TEST_BUILD_IMAGE"), os.Getenv("GRID_TEST_IMAGE_ID")
	if image == "" || datasetImage == "" {
		t.Skip("requires reviewed build and dataset images")
	}
	cfg := isolated(t)
	ctx, cancel := context.WithTimeout(t.Context(), 70*time.Second)
	defer cancel()
	registry, err := runtimeprofile.NewRegistry([]runtimeprofile.Profile{{Kind: runtimeprofile.Node, ImageID: image}})
	if err != nil {
		t.Fatal(err)
	}
	cache, err := sandbox.NewRuntimeCache(t.TempDir(), registry, 4<<30)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cache.Clean(t.Context(), runtimeprofile.Node); err != nil {
			t.Error(err)
		}
	}()
	cap, err := cache.Prepare(ctx, runtimeprofile.Node, image)
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := os.Create(filepath.Join(t.TempDir(), "node.zip"))
	if err != nil {
		t.Fatal(err)
	}
	if err = projectbundle.PackDirectory(bundle, "../../examples/build/node"); err != nil {
		bundle.Close()
		t.Fatal(err)
	}
	if err = bundle.Close(); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(bundle.Name())
	if err != nil {
		t.Fatal(err)
	}
	a := &buildjob.Approval{Worker: "build-owner", Package: fmt.Sprintf("%x", sha256.Sum256(body)), Image: image, Version: cap.Version, Profile: runtimeprofile.Node, CPU: 50, RAM: 512, Seconds: 30}
	cfg.BuildApproval = a
	cfg.RuntimeProfiles = registry
	l := start(t, cfg)
	request := fmt.Sprintf(`{"version":1,"category":"software-build","runtime":{"adapter":{"name":"grid.build","version":1},"project_sha256":%q},"inputs":[{"kind":"project-package","ref":%q}]}`, a.ID(), a.Package)

	if err := l.request("POST", "/v1/workloads/specifications", strings.Replace(request, a.ID(), strings.Repeat("0", 64), 1), 403, nil); err != nil {
		t.Fatal(err)
	}
	conn, err := transport.DialWorker(issue(t, l.cfg, a.Worker, true))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	exec, err := sandbox.NewProfile(ctx, datasetImage, 1, 512, 1, t.TempDir(), a.Worker)
	if err != nil {
		t.Fatal(err)
	}
	defer exec.Close()
	agent := &worker.Agent{Hardware: runtimeTestHost{}, Executor: exec, RuntimeInventory: cache.Discover, Build: &sandbox.Build{Cache: cache, Approval: a, Bundle: bundle.Name()},
		Connection: conn, Offer: scheduler.Offer{WorkerID: a.Worker, CPU: 1, MemoryMiB: 512}, MaxConcurrentTasks: 1, ExecutionTimeout: 45 * time.Second}
	work, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); agent.Run(work) }()
	defer func() { stop(); <-done }()

	db := credentialStore(t, cfg)
	for index, hit := range []bool{false, true, true} {
		if hit {
			// Wait for the asynchronous locality report, independently of the
			// previous attempt's result acknowledgment.
			for {
				observed, e := db.RuntimeCapabilities(ctx, a.Worker)
				if e != nil {
					t.Fatal(e)
				}
				if observed.Fresh && len(observed.Profiles) == 1 && observed.Profiles[0].BuildCached {
					break
				}
				if ctx.Err() != nil {
					t.Fatal("missing verified build cache report")
				}
				time.Sleep(100 * time.Millisecond)
			}
		}
		var job struct {
			ID string `json:"job_id"`
		}
		submittedAt := time.Now()
		if err = l.request("POST", "/v1/workloads/specifications", request, 201, &job); err != nil {
			t.Fatal(err)
		}
		for {
			var progress struct{ State string }
			if err = l.request("GET", "/v1/jobs/"+job.ID, "", 200, &progress); err != nil {
				t.Fatal(err)
			}
			if progress.State == "succeeded" {
				break
			}
			if ctx.Err() != nil || progress.State == "failed" {
				t.Fatal(progress, ctx.Err())
			}
			time.Sleep(200 * time.Millisecond)
		}
		elapsed := time.Since(submittedAt)

		var task string
		if err = db.Pool.QueryRow(ctx, "SELECT id FROM tasks WHERE job_id=$1", job.ID).Scan(&task); err != nil {
			t.Fatal(err)
		}

		page, e := db.ExecutionPage(ctx, job.ID, task, 0)
		if e != nil {
			t.Fatal(e)
		}
		var cached, output bool
		for _, raw := range page.Rows {
			var event struct{ Kind, Text string }
			if json.Unmarshal(raw, &event) != nil {
				t.Fatal("invalid event")
			}
			cached = cached || event.Text == "cache_hit"
			output = output || event.Kind == "stdout" && event.Text == "Built grid.js"
		}
		if cached != hit || output == hit {
			t.Fatal("unexpected build log reuse", cached, output, hit)
		}
		stored, e := db.Task(ctx, task)
		var decision scheduler.Decision
		if e != nil || json.Unmarshal(stored.SchedulingDecision, &decision) != nil || decision.Runtime == nil ||
			decision.Runtime.BuildCached != hit || decision.Runtime.ProjectBytes != int64(len(body)) || decision.Runtime.Samples != max(0, index-1) {
			t.Fatal("invalid build locality or historical sample count", decision.Runtime, e)
		}
		var report buildjob.Result
		path := "/v1/tasks/" + task
		if err := l.request("GET", path+"/result", "", 200, &report); err != nil {
			t.Fatal(err)
		}
		if report.CacheHit != hit || report.Artifact == nil || !report.Artifact.Valid() || report.Approval != a.ID() || (!hit && string(report.Build.Stdout) != "Built grid.js\n") || hit && (len(report.Build.Stdout) != 0 || len(report.Build.Stderr) != 0) {
			t.Fatal("incorrect receipt", hit)
		}
		req, err := http.NewRequestWithContext(ctx, "GET", "http://"+l.cfg.HTTP+path+"/artifacts/grid.js", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+l.cfg.Token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 || resp.Header.Get("X-Checksum-SHA256") != report.Artifact.SHA256 || string(data) != "export default [1,4,9,16];\n" {
			t.Fatal("incorrect download", resp.StatusCode, err)
		}
		if os.Getenv(measureRuntime) == "true" {
			t.Logf("timing node cache_hit=%t submit_to_success=%s bytes=%d sha256=%s", hit, elapsed, len(data), report.Artifact.SHA256)
		}
	}
}

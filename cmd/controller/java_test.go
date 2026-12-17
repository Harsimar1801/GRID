package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/transport"
	"grid.local/grid/internal/worker"
	"grid.local/grid/internal/workload/javajob"
	"grid.local/grid/internal/workload/nativejob"
)

func TestJavaWorkerEndToEnd(t *testing.T) {
	image, datasetImage := os.Getenv("GRID_TEST_JAVA_IMAGE"), os.Getenv("GRID_TEST_IMAGE_ID")
	if image == "" || datasetImage == "" {
		t.Skip("requires reviewed JDK and dataset images")
	}
	cfg := isolated(t)
	ctx, cancel := context.WithTimeout(t.Context(), 70*time.Second)
	defer cancel()
	registry, err := runtimeprofile.NewRegistry([]runtimeprofile.Profile{{Kind: runtimeprofile.Java, ImageID: image}})
	if err != nil {
		t.Fatal(err)
	}
	cache, err := sandbox.NewRuntimeCache(t.TempDir(), registry, 2<<30)
	if err != nil {
		t.Fatal(err)
	}
	cap, err := cache.Prepare(ctx, runtimeprofile.Java, image)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cache.Clean(t.Context(), runtimeprofile.Java); err != nil {
			t.Error(err)
		}
	}()
	bundle, err := os.Create(filepath.Join(t.TempDir(), "matrix.zip"))
	if err != nil {
		t.Fatal(err)
	}
	if err = projectbundle.PackDirectory(bundle, "../../examples/java/matrix"); err != nil {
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
	a := &javajob.Approval{Worker: "java-owner", Package: fmt.Sprintf("%x", sha256.Sum256(body)), Image: image, Version: cap.Version, MainClass: "demo.Main", CPU: 50, RAM: 256, Heap: 64, BuildSeconds: 25, RunSeconds: 15}
	cfg.RuntimeProfiles = registry
	cfg.JavaApproval = a
	l := start(t, cfg)
	request := fmt.Sprintf(`{"version":1,"category":"java","runtime":{"adapter":{"name":"grid.java","version":1},"project_sha256":%q},"inputs":[{"kind":"project-package","ref":%q}]}`, a.ID(), a.Package)
	var job struct {
		ID string `json:"job_id"`
	}
	if err = l.request("POST", "/v1/workloads/specifications", request, 201, &job); err != nil {
		t.Fatal(err)
	}
	conn, err := transport.DialWorker(issue(t, l.cfg, a.Worker, true))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	exec, err := sandbox.NewProfile(ctx, datasetImage, 1, 256, 1, t.TempDir(), a.Worker)
	if err != nil {
		t.Fatal(err)
	}
	defer exec.Close()
	agent := &worker.Agent{Hardware: runtimeTestHost{}, Executor: exec, RuntimeInventory: cache.Discover, Java: &sandbox.Java{Cache: cache, Approval: a, Bundle: bundle.Name()},
		Connection: conn, Offer: scheduler.Offer{WorkerID: a.Worker, CPU: 1, MemoryMiB: 256}, MaxConcurrentTasks: 1, ExecutionTimeout: 45 * time.Second}
	work, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); agent.Run(work) }()
	defer func() { stop(); <-done }()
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
	db := credentialStore(t, cfg)
	var task string
	if err = db.Pool.QueryRow(ctx, "SELECT id FROM tasks WHERE job_id=$1", job.ID).Scan(&task); err != nil {
		t.Fatal(err)
	}
	var report nativejob.Result
	if err = l.request("GET", "/v1/tasks/"+task+"/result", "", 200, &report); err != nil {
		t.Fatal(err)
	}
	if report.Run == nil || *report.Run.Exit != 0 || string(report.Run.Stdout) != "32\n" ||
		len(report.Artifacts) != 1 || string(report.Artifacts[0].Data) != "32\n" || !report.Artifacts[0].Valid() {
		t.Fatal("unexpected reference output", report.Run, report.Artifacts)
	}
}

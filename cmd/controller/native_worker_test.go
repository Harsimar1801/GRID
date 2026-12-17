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
	"grid.local/grid/internal/workload/nativejob"
)

func TestNativeWorkerEndToEnd(t *testing.T) {
	for _, tc := range []struct {
		compiler                              runtimeprofile.Kind
		adapter, name, standard, sample, want string
	}{
		{runtimeprofile.GCC, nativejob.C, "grid.c", "c17", "c-sum", "8\n"},
		{runtimeprofile.Clang, nativejob.CPP, "grid.cpp", "c++17", "cpp-dot", "32\n"},
	} {
		t.Run(string(tc.compiler), func(t *testing.T) {
			nativeWorker(t, tc.compiler, tc.adapter, tc.name, tc.standard, tc.sample, tc.want)
		})
	}
}

func nativeWorker(t *testing.T, compiler runtimeprofile.Kind, adapter, name, standard, sample, want string) {
	t.Helper()
	image, datasetImage := os.Getenv("GRID_TEST_NATIVE_IMAGE"), os.Getenv("GRID_TEST_IMAGE_ID")
	if image == "" || datasetImage == "" {
		t.Skip("requires reviewed native and dataset images")
	}
	cfg := isolated(t)
	ctx, cancel := context.WithTimeout(t.Context(), 70*time.Second)
	defer cancel()
	registry, err := runtimeprofile.NewRegistry([]runtimeprofile.Profile{{Kind: compiler, ImageID: image}})
	if err != nil {
		t.Fatal(err)
	}
	cache, err := sandbox.NewRuntimeCache(t.TempDir(), registry, 2<<30)
	if err != nil {
		t.Fatal(err)
	}
	cap, err := cache.Prepare(ctx, compiler, image)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cache.Clean(t.Context(), compiler); err != nil {
			t.Error(err)
		}
	}()
	bundle, err := os.Create(filepath.Join(t.TempDir(), "native.zip"))
	if err != nil {
		t.Fatal(err)
	}
	if err = projectbundle.PackDirectory(bundle, filepath.Join("../../examples/native", sample)); err != nil {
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
	a := &nativejob.Approval{Adapter: adapter, Worker: "build-owner", Package: fmt.Sprintf("%x", sha256.Sum256(body)),
		Compiler: compiler, Image: image, Version: cap.Version, Standard: standard, Flags: []string{"-Wall", "-O2"},
		Run: true, CPU: 50, RAM: 256, BuildSeconds: 20, RunSeconds: 15}
	cfg.RuntimeProfiles = registry
	cfg.NativeApproval = a
	l := start(t, cfg)
	request := fmt.Sprintf(`{"version":1,"category":"c-cpp","runtime":{"adapter":{"name":%q,"version":1},"project_sha256":%q},"inputs":[{"kind":"project-package","ref":%q}]}`, name, a.ID(), a.Package)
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
	agent := &worker.Agent{Hardware: runtimeTestHost{}, Executor: exec, RuntimeInventory: cache.Discover, Native: &sandbox.Native{Cache: cache, Approval: a, Bundle: bundle.Name()},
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
	if report.Run == nil || *report.Run.Exit != 0 || string(report.Run.Stdout) != want ||
		len(report.Artifacts) != 1 || string(report.Artifacts[0].Data) != want || !report.Artifacts[0].Valid() {
		t.Fatal("unexpected reference output", report.Run, report.Artifacts)
	}
}

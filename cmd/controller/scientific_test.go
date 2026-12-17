package main

import (
	"context"
	"fmt"
	"os"
	osexec "os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/storage"
	"grid.local/grid/internal/transport"
	"grid.local/grid/internal/worker"
	"grid.local/grid/internal/workload/sciencejob"
)

const measureRuntime = "GRID_TEST_RUNTIME_TIMINGS"

func TestScientificWorkerEndToEnd(t *testing.T) {
	scientificWorker(t, false, false)
}

func TestScientificRecoveryAcrossControllerRestart(t *testing.T) {
	scientificWorker(t, true, false)
}

func TestStudioBrowser(t *testing.T) {
	if os.Getenv("GRID_TEST_WEB") != "true" {
		t.Skip("set GRID_TEST_WEB to run the scientific studio browser test")
	}
	scientificWorker(t, false, true)
}

func scientificWorker(t *testing.T, recoverPrefix, browser bool) {
	image, datasetImage := os.Getenv("GRID_TEST_SCIENTIFIC_IMAGE"), os.Getenv("GRID_TEST_IMAGE_ID")
	if image == "" || datasetImage == "" {
		t.Skip("requires reviewed scientific and dataset images")
	}
	setup := isolated
	if browser {
		setup = storageConfig
	}
	cfg := setup(t)
	if browser {
		cfg.HTTP = "127.0.0.1:55052"
		cfg.Scheduling = scheduler.Defaults()
	}
	ctx, cancel := context.WithTimeout(t.Context(), 70*time.Second)
	defer cancel()
	registry, err := runtimeprofile.NewRegistry([]runtimeprofile.Profile{{Kind: runtimeprofile.Scientific, ImageID: image}})
	if err != nil {
		t.Fatal(err)
	}
	cache, err := sandbox.NewRuntimeCache(t.TempDir(), registry, 4<<30)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cache.Clean(t.Context(), runtimeprofile.Scientific); err != nil {
			t.Error(err)
		}
	}()
	prepareStarted := time.Now()
	cap, err := cache.Prepare(ctx, runtimeprofile.Scientific, image)
	if err != nil {
		t.Fatal(err)
	}
	coldPreparation := time.Since(prepareStarted)
	a := &sciencejob.Approval{Worker: "science-owner", Image: image, Version: cap.Version, CPU: 50, RAM: 512, Seconds: 30,
		Operation: sciencejob.Operation{Multiply: &sciencejob.Multiply{Left: [][]float64{{1, 2}, {3, 4}}, Right: [][]float64{{5}, {6}}}}}
	// The actual enrolled worker is an explicitly approved alternative.
	enrolled := a.Worker
	a.Worker = "primary"
	a.AdditionalWorkers = []string{enrolled}
	measure := os.Getenv(measureRuntime) == "true" && !browser
	if measure && !recoverPrefix {
		prepareStarted = time.Now()
		warm, err := cache.Prepare(ctx, runtimeprofile.Scientific, image)
		if err != nil || warm.Version != cap.Version || warm.Status != runtimeprofile.Ready {
			t.Fatalf("cannot reuse prepared runtime: %v, %s", err, warm.Status)
		}
		t.Logf("timing scientific image=%s version=%s cold_prepare=%s warm_prepare=%s",
			image, cap.Version, coldPreparation, time.Since(prepareStarted))
		before := time.Now()
		local := sandbox.Scientific{Cache: cache, Approval: a}
		raw, err := local.Execute(ctx)
		duration := time.Since(before)
		report, verifyErr := a.Verify(raw)
		if err != nil || verifyErr != nil || !slices.Equal(report.Values, []float64{17, 39}) {
			t.Fatalf("local reference: %v, %v", err, verifyErr)
		}
		t.Logf("timing scientific local_sandbox=%s", duration)
	}
	var submittedAt, recoveryStarted time.Time
	if recoverPrefix {
		seed := uint32(42)
		a.Operation = sciencejob.Operation{MonteCarlo: &sciencejob.MonteCarlo{Samples: 1572865, Seed: &seed}}
		cfg.LeaseSeconds = 10
	}
	cfg.ScientificApproval = a
	cfg.RuntimeProfiles = registry
	l := start(t, cfg)
	request := fmt.Sprintf(`{"version":1,"category":"scientific","runtime":{"adapter":{"name":"grid.scientific","version":1},"project_sha256":%q},"inputs":[{"kind":"scientific-config","ref":%q}]}`, a.ID(), a.ID())
	if err := l.request("POST", "/v1/workloads/specifications", strings.Replace(request, a.ID(), strings.Repeat("0", 64), 1), 403, nil); err != nil {
		t.Fatal(err)
	}
	type listing struct {
		Runtime   string `json:"runtime"`
		ID        string `json:"project_sha256"`
		Operation string `json:"operation"`
	}
	var entries []listing
	if err := l.request("GET", "/v1/runtimes", "", 200, &entries); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(entries, func(entry listing) bool {
		return entry.Runtime == sciencejob.Name && entry.ID == a.ID() && entry.Operation == a.Operation.Kind()
	}) {
		t.Fatal("missing approval")
	}
	override := strings.Replace(request, `"inputs":`, `"execution":{"operation":{"statistics":{"values":[1]}}},"inputs":`, 1)
	if err := l.request("POST", "/v1/workloads/specifications", override, 400, nil); err != nil {
		t.Fatal(err)
	}
	db := credentialStore(t, cfg)
	var job struct {
		ID string `json:"job_id"`
	}
	if recoverPrefix {
		// The first identity is a scripted mTLS peer. Lose it after a known
		// reference prefix, then use the real Go agent and NumPy for the tail.
		const path = "/v1/workloads/specifications"
		if err := l.request("POST", path, strings.Replace(request, `"inputs":`, `"retry":{"max_attempts":2},"inputs":`, 1), 400, nil); err != nil {
			t.Fatal(err)
		}
		request = strings.Replace(request, `"inputs":`, `"retry":{"max_attempts":2,"side_effect_free":true},"inputs":`, 1)
		if err := l.request("POST", path, request, 201, &job); err != nil {
			t.Fatal(err)
		}
		client := workerClient(t, issue(t, l.cfg, a.Worker, true))
		reg, e := client.RegisterWorker(ctx, &pb.RegisterWorkerRequest{WorkerId: a.Worker, CpuSlots: 1, MemoryMib: 512})
		if e != nil {
			t.Fatal(e)
		}
		profile := &pb.RuntimeCapability{Kind: "scientific", ImageId: image, ImageArchitecture: runtime.GOARCH, ReadyApprovalSha256: a.ID(), Status: "ready", Version: a.Version, SizeBytes: 100}
		if _, e = client.ReportRuntimeCapabilities(ctx, &pb.ReportRuntimeCapabilitiesRequest{WorkerId: a.Worker, SessionId: reg.SessionId, Profiles: []*pb.RuntimeCapability{profile}, UsedBytes: 100, LimitBytes: 200}); e != nil {
			t.Fatal(e)
		}
		if e = db.SaveTelemetry(ctx, a.Worker, reg.SessionId, []byte(fmt.Sprintf(`{"cpu_architecture":%q,"logical_cores":4,"storage_available_bytes":"1073741824","ram_available_bytes":"1073741824","limits":{"cpu_slots":1,"memory_mib":512,"concurrent_tasks":1}}`, runtime.GOARCH))); e != nil {
			t.Fatal(e)
		}
		lease, e := client.Claim(ctx, &pb.ClaimRequest{SupportsFencing: true, WorkerId: a.Worker, SessionId: reg.SessionId, CpuSlots: 1, MemoryMib: 512, PredefinedOperations: true, ProjectSha256: a.ID()})
		if e != nil || lease.GetAssignment() == nil || !lease.Assignment.RetryAvailable {
			t.Fatal("first claim", e)
		}
		task := lease.Assignment
		r := &pb.ReportRequest{TaskId: task.TaskId, LeaseId: task.LeaseId, AttemptId: task.AttemptId, FencingToken: task.FencingToken, Outcome: &pb.ReportRequest_Started{Started: true}}
		if _, e = client.Report(ctx, r); e != nil {
			t.Fatal(e)
		}
		r.Outcome = &pb.ReportRequest_Simulation{Simulation: &pb.SimulationCheckpoint{Version: 1, Samples: 524288, Hits: 411618}}
		if _, e = client.Report(ctx, r); e != nil {
			t.Fatal(e)
		}
		recoveryStarted = time.Now()
		l.stop()
		cfg.LeaseSeconds = 60
		l = start(t, cfg)
	}
	conn, err := transport.DialWorker(issue(t, l.cfg, enrolled, true))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	exec, err := sandbox.NewProfile(ctx, datasetImage, 1, 512, 1, t.TempDir(), enrolled)
	if err != nil {
		t.Fatal(err)
	}
	defer exec.Close()
	agent := &worker.Agent{Hardware: runtimeTestHost{}, Executor: exec, RuntimeInventory: cache.Discover, Scientific: &sandbox.Scientific{Cache: cache, Approval: a},
		Connection: conn, Offer: scheduler.Offer{WorkerID: enrolled, CPU: 1, MemoryMiB: 512}, MaxConcurrentTasks: 1, ExecutionTimeout: 45 * time.Second}
	work, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); agent.Run(work) }()
	defer func() { stop(); <-done }()

	if browser {
		objects, err := storage.Connect(cfg.Objects)
		if err != nil {
			t.Fatal(err)
		}
		registerArtifactCleanup(t, db, objects)
		cmd := osexec.CommandContext(ctx, "node", "node_modules/@playwright/test/cli.js", "test", "--config", "apps/web/playwright.config.ts", "--grep", "real scientific studio")
		cmd.Dir = filepath.Join("..", "..")
		cmd.Env = append(os.Environ(), "GRID_TEST_STUDIO_TOKEN="+cfg.Token)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
		return
	}
	if !recoverPrefix {
		if measure {
			for {
				observation, e := db.RuntimeCapabilities(ctx, enrolled)
				if e == nil && observation.Fresh && slices.ContainsFunc(observation.Profiles, func(p runtimeprofile.Capability) bool {
					return p.Status == runtimeprofile.Ready && p.ReadyApproval == a.ID()
				}) {
					break
				}
				if ctx.Err() != nil {
					t.Fatal("waiting for ready worker inventory", ctx.Err())
				}
				time.Sleep(100 * time.Millisecond)
			}
		}
		submittedAt = time.Now()
		if err = l.request("POST", "/v1/workloads/specifications", request, 201, &job); err != nil {
			t.Fatal(err)
		}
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
	observedSuccess := time.Now()

	var task string
	if err = db.Pool.QueryRow(ctx, "SELECT id FROM tasks WHERE job_id=$1", job.ID).Scan(&task); err != nil {
		t.Fatal(err)
	}

	var report sciencejob.Result
	if err := l.request("GET", "/v1/tasks/"+task+"/result", "", 200, &report); err != nil {
		t.Fatal(err)
	}
	want := []float64{17, 39}
	if recoverPrefix {
		want = []float64{4 * float64(1235397) / 1572865, 1235397}
		var restored, saved int
		if e := db.Pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE restored AND samples=524288),count(*) FILTER(WHERE NOT restored AND samples=1048576)
 FROM simulation_checkpoints c JOIN task_attempts a ON a.id=c.attempt_id
 WHERE c.task_id=$1 AND a.worker_id=$2 AND a.ordinal=2 AND a.outcome='success'`, task, enrolled).Scan(&restored, &saved); e != nil || restored != 1 || saved != 1 {
			t.Fatal("missing resume evidence", restored, saved, e)
		}
	}
	if report.Approval != a.ID() || report.Operation != a.Operation.Kind() || !slices.Equal(report.Values, want) {
		t.Fatal(report)
	}
	if measure {
		var queued, started, ended time.Time
		err := db.Pool.QueryRow(ctx, `SELECT j.created_at,a.leased_at,a.ended_at
 FROM jobs j JOIN tasks t ON t.job_id=j.id JOIN task_attempts a ON a.id=t.attempt_id
 WHERE t.id=$1 AND a.outcome='success'`, task).Scan(&queued, &started, &ended)
		if err != nil {
			t.Fatal(err)
		}
		if recoverPrefix {
			t.Logf("timing scientific restart_to_replacement_claim=%s restart_to_observed_success=%s",
				started.Sub(recoveryStarted), observedSuccess.Sub(recoveryStarted))
		} else {
			t.Logf("timing scientific remote_submit_to_success=%s queue_to_claim=%s lease_to_commit=%s",
				observedSuccess.Sub(submittedAt), started.Sub(queued), ended.Sub(started))
		}
	}
}

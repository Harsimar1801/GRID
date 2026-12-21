package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/config"
	"grid.local/grid/internal/pki"
	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/storage"
	"grid.local/grid/internal/worker"
	"grid.local/grid/internal/workload/nativejob"
	"grid.local/grid/internal/workload/renderjob"
)

type graphWorkerFixture struct {
	name           string
	cancel         context.CancelFunc
	done           chan struct{}
	gate           atomic.Bool
	checkpointOnly atomic.Bool
	targetTask     atomic.Pointer[string]
	hit            chan string
	release        chan struct{}
}

func runtimeGraphFixture(t *testing.T, kind runtimeprofile.Kind, image string, configure func(*config.Config, string, runtimeprofile.Placement, string), setup func(*worker.Agent, *sandbox.RuntimeCache)) (context.Context, benchCluster, []*graphWorkerFixture) {
	t.Helper()
	cfg := storageConfig(t)
	cfg.Scheduling = scheduler.Defaults()
	cfg.LeaseSeconds = 24
	ctx, cancel := context.WithTimeout(t.Context(), 175*time.Second)
	t.Cleanup(cancel)
	registry, e := runtimeprofile.NewRegistry([]runtimeprofile.Profile{{Kind: kind, ImageID: image}})
	if e != nil {
		t.Fatal(e)
	}
	cfg.RuntimeProfiles = registry
	names := []string{"phase65-owner", "phase65-backup"}
	caches := make([]*sandbox.RuntimeCache, 2)
	var version string
	for i := range names {
		c, e := sandbox.NewRuntimeCache(t.TempDir(), registry, 3<<30)
		if e != nil {
			t.Fatal(e)
		}
		caches[i] = c
		profile, e := c.Prepare(ctx, kind, image)
		if e != nil {
			t.Fatal(e)
		}
		version = profile.Version
		t.Cleanup(func() {
			if e := c.Clean(context.Background(), kind); e != nil {
				t.Error(e)
			}
		})
	}
	configure(&cfg, names[0], runtimeprofile.Placement{Architecture: runtime.GOARCH, AdditionalWorkers: names[1:]}, version)
	b := benchCluster{live: start(t, cfg), db: credentialStore(t, cfg)}
	objects, e := storage.Connect(cfg.Objects)
	if e != nil {
		t.Fatal(e)
	}
	registerArtifactCleanup(t, b.db, objects)
	var agents []*graphWorkerFixture
	datasetImage := os.Getenv("GRID_TEST_IMAGE_ID")
	for i, name := range names {
		n := &graphWorkerFixture{name: name, done: make(chan struct{}), hit: make(chan string, 1), release: make(chan struct{})}
		run, stop := context.WithCancel(ctx)
		n.cancel = stop
		agents = append(agents, n)
		bundle := issue(t, b.cfg, name, true)
		roots, e := pki.Roots(bundle.TLSDir)
		if e != nil {
			t.Fatal(e)
		}
		cert, e := pki.Pair(bundle.TLSDir, "worker")
		if e != nil {
			t.Fatal(e)
		}
		security := credentials.NewTLS(&tls.Config{RootCAs: roots, Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13})
		conn, e := grpc.NewClient(bundle.RPC, grpc.WithTransportCredentials(security), grpc.WithUnaryInterceptor(
			func(ctx context.Context, method string, req, reply any, conn *grpc.ClientConn, next grpc.UnaryInvoker, opts ...grpc.CallOption) error {
				e := next(ctx, method, req, reply, conn, opts...)
				target := n.targetTask.Load()
				if r, ok := req.(*pb.ReportRequest); ok && e == nil && (target == nil || r.TaskId == *target) && (n.checkpointOnly.Load() && r.GetSimulation() != nil ||
					!n.checkpointOnly.Load() && (r.GetRuntimeStage() == "run" || r.GetRuntimeStage() == "compile")) && n.gate.CompareAndSwap(true, false) {
					n.hit <- r.TaskId
					select {
					case <-n.release:
					case <-run.Done():
						return run.Err()
					}
				}
				return e
			}))
		if e != nil {
			t.Fatal(e)
		}
		executor, e := sandbox.NewProfile(ctx, datasetImage, 1, 1024, 1, t.TempDir(), name)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { executor.Close() })
		agent := &worker.Agent{Hardware: runtimeTestHost{}, Executor: executor, RuntimeInventory: caches[i].Discover, Connection: conn,
			Offer: scheduler.Offer{WorkerID: name, CPU: 1, MemoryMiB: 1024}, MaxConcurrentTasks: 1, ExecutionTimeout: 55 * time.Second}
		setup(agent, caches[i])
		go func() { defer close(n.done); defer conn.Close(); agent.Run(run) }()
		t.Cleanup(func() { n.cancel(); <-n.done })
	}
	return ctx, b, agents
}

func submitPhase65(t *testing.T, b benchCluster, mode, category, adapter, approval, inputKind, ref string) string {
	t.Helper()
	spec := fmt.Sprintf(`{"version":1,"category":%q,"runtime":{"adapter":{"name":%q,"version":1},"project_sha256":%q},"inputs":[{"kind":%q,"ref":%q}],"retry":{"max_attempts":3,"side_effect_free":true}}`, category, adapter, approval, inputKind, ref)
	var job struct {
		ID string `json:"job_id"`
	}
	if err := b.request("POST", "/v1/workloads/specifications?execution="+mode, spec, 201, &job); err != nil {
		t.Fatal(err)
	}
	return job.ID
}

func waitPhase65Ready(t *testing.T, ctx context.Context, b benchCluster, digest string) {
	t.Helper()
	for {
		peers, e := b.db.MediaWorkers(ctx, digest, 10, 64)
		if e != nil {
			t.Fatal(e)
		}
		if len(peers) == 2 {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal("approved fleet unavailable")
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func interruptGraphWorker(t *testing.T, ctx context.Context, b benchCluster, job string, nodes []*graphWorkerFixture) string {
	t.Helper()
	var tasks []string
	for _, w := range nodes {
		select {
		case id := <-w.hit:
			tasks = append(tasks, id)
		case <-ctx.Done():
			t.Fatal("no overlapping runtime tasks")
		}
	}
	var count int
	if e := b.db.Pool.QueryRow(ctx, "SELECT count(DISTINCT worker_id) FROM tasks WHERE job_id=$1 AND state='running'", job).Scan(&count); e != nil || count != 2 || tasks[0] == tasks[1] {
		t.Fatal(tasks, count, e)
	}
	nodes[0].cancel()
	<-nodes[0].done
	close(nodes[1].release)
	return tasks[0]
}

func phase65Reassigned(t *testing.T, ctx context.Context, b benchCluster, id, owner string) {
	t.Helper()
	var replay bool
	if e := b.db.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM task_attempts WHERE task_id=$1 AND worker_id=$2 AND ordinal=2 AND outcome='success')`, id, owner).Scan(&replay); e != nil || !replay {
		t.Fatal("no attempt-two recovery", e)
	}
}

func TestDistributedNativeGraph(t *testing.T) {
	image := os.Getenv("GRID_TEST_NATIVE_IMAGE")
	if image == "" || os.Getenv("GRID_TEST_IMAGE_ID") == "" {
		t.Skip("set native and dataset image pins")
	}
	f, e := os.Create(filepath.Join(t.TempDir(), "project.zip"))
	if e != nil {
		t.Fatal(e)
	}
	e = projectbundle.PackDirectory(f, "../../examples/native/cpp-dot")
	if closeErr := f.Close(); e != nil || closeErr != nil {
		t.Fatal(e, closeErr)
	}
	bundle, e := os.ReadFile(f.Name())
	if e != nil {
		t.Fatal(e)
	}
	var approval *nativejob.Approval
	ctx, b, nodes := runtimeGraphFixture(t, runtimeprofile.Clang, image, func(c *config.Config, owner string, placement runtimeprofile.Placement, version string) {
		approval = &nativejob.Approval{Placement: placement, Adapter: nativejob.CPP, Worker: owner, Package: digest(bundle),
			Compiler: runtimeprofile.Clang, Image: image, Version: version, Standard: "c++17", Flags: []string{"-O2", "-Wall"},
			Run: true, CPU: 100, RAM: 512, BuildSeconds: 30, RunSeconds: 20, Units: []string{"dot.cpp", "main.cpp"}}
		c.NativeApproval = approval
	}, func(a *worker.Agent, cache *sandbox.RuntimeCache) {
		a.Native = &sandbox.Native{Cache: cache, Approval: approval, Bundle: f.Name()}
	})
	waitPhase65Ready(t, ctx, b, approval.ID())
	submit := func(mode string) string {
		return submitPhase65(t, b, mode, "c-cpp", "grid.cpp", approval.ID(), "project-package", approval.Package)
	}
	verify := func(task string) {
		t.Helper()
		raw, _ := mediaRequest(t, ctx, b.live, "GET", "/v1/tasks/"+task+"/result", "", nil, 200)
		result, e := nativejob.ParseResult(raw)
		if e != nil || result.Executable == nil || result.Run == nil || *result.Run.Exit != 0 || string(result.Run.Stdout) != "32\n" {
			t.Fatal("unexpected executable", e)
		}
		exe, headers := mediaRequest(t, ctx, b.live, "GET", "/v1/tasks/"+task+"/artifacts/program.elf", "", nil, http.StatusOK)
		if digest(exe) != result.Executable.SHA256 || headers.Get("X-Checksum-SHA256") != result.Executable.SHA256 {
			t.Fatal("download checksum")
		}
	}
	start := time.Now()
	single := waitMediaJob(t, ctx, b.live, submit("single"), 1)
	one := time.Since(start)
	verify(single[0].ID)
	waitPhase65Ready(t, ctx, b, approval.ID())
	start = time.Now()
	parallel := waitMediaJob(t, ctx, b.live, submit("parallel"), 3)
	two := time.Since(start)
	verify(parallel[2].ID)
	t.Logf("same-host Clang compile/link/run, one task %v, two unit tasks and link %v", one, two)
	waitPhase65Ready(t, ctx, b, approval.ID())
	for _, n := range nodes {
		n.gate.Store(true)
	}
	job := submit("parallel")
	lost := interruptGraphWorker(t, ctx, b, job, nodes)
	result := waitMediaJob(t, ctx, b.live, job, 3)
	phase65Reassigned(t, ctx, b, lost, nodes[1].name)
	verify(result[2].ID)
}

func TestDistributedBlenderGraph(t *testing.T) {
	image := os.Getenv("GRID_TEST_BLENDER_IMAGE")
	if image == "" || os.Getenv("GRID_TEST_IMAGE_ID") == "" {
		t.Skip("set Blender and dataset image pins")
	}
	var approval *renderjob.Approval
	ctx, b, nodes := runtimeGraphFixture(t, runtimeprofile.Blender, image, func(c *config.Config, owner string, placement runtimeprofile.Placement, version string) {
		approval = &renderjob.Approval{Placement: placement, Worker: owner, Image: image, Version: version, Scene: renderjob.Scene,
			Frames: 4, Batch: 2, Width: 48, Height: 48, Samples: 1, CPU: 100, RAM: 1024, Seconds: 50}
		c.RenderApproval = approval
	}, func(a *worker.Agent, cache *sandbox.RuntimeCache) {
		a.Render = &sandbox.Render{Cache: cache, Approval: approval}
	})
	waitPhase65Ready(t, ctx, b, approval.ID())
	submit := func(mode string) string {
		return submitPhase65(t, b, mode, "render", "grid.render", approval.ID(), renderjob.InputKind, approval.ID())
	}
	output := func(task string) renderjob.Result {
		t.Helper()
		raw, _ := mediaRequest(t, ctx, b.live, "GET", "/v1/tasks/"+task+"/result", "", nil, 200)
		r, e := renderjob.ParseResult(raw)
		if e != nil || r.First != 1 || r.End != 5 {
			t.Fatal("incorrect frames", e)
		}
		return r
	}
	start := time.Now()
	single := waitMediaJob(t, ctx, b.live, submit("single"), 1)
	one := time.Since(start)
	baseline := output(single[0].ID)
	waitPhase65Ready(t, ctx, b, approval.ID())
	start = time.Now()
	parallel := waitMediaJob(t, ctx, b.live, submit("parallel"), 3)
	two := time.Since(start)
	assembled := output(parallel[2].ID)
	if !bytes.Equal(baseline.Archive, assembled.Archive) {
		t.Fatal("single and distributed CPU frames differ")
	}
	t.Logf("same-host Blender four-frame animation, one task %v, two frame tasks and archive %v", one, two)
	waitPhase65Ready(t, ctx, b, approval.ID())
	for _, n := range nodes {
		n.gate.Store(true)
	}
	job := submit("parallel")
	lost := interruptGraphWorker(t, ctx, b, job, nodes)
	tasks := waitMediaJob(t, ctx, b.live, job, 3)
	phase65Reassigned(t, ctx, b, lost, nodes[1].name)
	recovered := output(tasks[2].ID)
	if recovered.SHA256 != baseline.SHA256 {
		t.Fatal("recovery changed archive")
	}
	raw, h := mediaRequest(t, ctx, b.live, "GET", "/v1/tasks/"+tasks[2].ID+"/artifacts/frames.zip", "", nil, 200)
	if !bytes.Equal(raw, baseline.Archive) || h.Get("X-Checksum-SHA256") != recovered.SHA256 {
		t.Fatal("artifact retrieval")
	}
	var progress struct {
		Completed int
		State     string
		Result    json.RawMessage
	}
	if e := b.request("GET", "/v1/jobs/"+job+"/application", "", 200, &progress); e != nil || progress.Completed != 3 || progress.State != "succeeded" || len(progress.Result) == 0 {
		t.Fatal(progress, e)
	}
}

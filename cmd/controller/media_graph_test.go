package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/pki"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/storage"
	"grid.local/grid/internal/worker"
	"grid.local/grid/internal/workload/videojob"
)

func mediaRequest(t *testing.T, ctx context.Context, l live, method, path, contentType string, body io.Reader, want int) ([]byte, http.Header) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, method, "http://"+l.cfg.HTTP+path, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+l.cfg.Token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != want {
		t.Fatalf("%s returned %d: %s (%v)", path, resp.StatusCode, data, err)
	}
	return data, resp.Header
}

func waitMediaJob(t *testing.T, ctx context.Context, l live, id string, want int) []execution.Task {
	t.Helper()
	path := "/v1/jobs/" + id
	for {
		var j execution.Job
		if err := l.request("GET", path, "", 200, &j); err != nil {
			t.Fatal(err)
		}
		if j.State == execution.Succeeded {
			var tasks []execution.Task
			if err := l.request("GET", path+"/tasks", "", 200, &tasks); err != nil || len(tasks) != want {
				t.Fatal(tasks, err)
			}
			return tasks
		}
		if j.State == execution.Cancelled || j.State == execution.Failed {
			t.Fatal("media job", j)
		}
		select {
		case <-ctx.Done():
			t.Fatal("media job timed out", j)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func TestDistributedVideo(t *testing.T) {
	imageID, datasetImage := os.Getenv("GRID_TEST_VIDEO_IMAGE"), os.Getenv("GRID_TEST_IMAGE_ID")
	if imageID == "" || datasetImage == "" {
		t.Skip("set reviewed local FFmpeg and dataset images")
	}
	cfg := storageConfig(t)
	cfg.Scheduling = scheduler.Defaults()
	cfg.LeaseSeconds = 24
	// This budget covers cold Docker setup, four jobs, lease expiry and
	// independent playback validation. Each task keeps its own execution limit.
	ctx, stop := context.WithTimeout(t.Context(), 4*time.Minute)
	defer stop()
	reg, err := runtimeprofile.NewRegistry([]runtimeprofile.Profile{{Kind: runtimeprofile.FFmpeg, ImageID: imageID}})
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"segment-a", "segment-b"}
	caches := make([]*sandbox.RuntimeCache, 0, 2)
	for range names {
		cache, err := sandbox.NewRuntimeCache(t.TempDir(), reg, 2<<30)
		if err != nil {
			t.Fatal(err)
		}
		caches = append(caches, cache)
		t.Cleanup(func() {
			if e := cache.Clean(context.Background(), runtimeprofile.FFmpeg); e != nil {
				t.Error(e)
			}
		})
	}
	var version string
	for _, cache := range caches {
		snapshot, err := cache.Prepare(ctx, runtimeprofile.FFmpeg, imageID)
		if err != nil {
			t.Fatal(err)
		}
		version = snapshot.Version
	}
	input, err := os.ReadFile("../../examples/video/sample.mp4")
	if err != nil {
		t.Fatal(err)
	}
	p := &videojob.Approval{Placement: runtimeprofile.Placement{AdditionalWorkers: names[1:]}, Worker: names[0], Input: digest(input), Image: imageID, Version: version, Distributed: true, CPU: 100, RAM: 512, Seconds: 22, Operation: videojob.Operation{Kind: videojob.Resize, Width: 160, Height: 90}}
	cfg.VideoApproval, cfg.RuntimeProfiles = p, reg
	l := start(t, cfg)
	db := credentialStore(t, cfg)
	objects, err := storage.Connect(cfg.Objects)
	if err != nil {
		t.Fatal(err)
	}
	registerArtifactCleanup(t, db, objects)
	t.Cleanup(func() {
		if err := objects.Delete(context.Background(), "media/v1/inputs/"+p.Input); err != nil {
			t.Error(err)
		}
	})
	mediaRequest(t, ctx, l, "POST", "/v1/media", "video/mp4", bytes.NewReader(input), 201)
	type agentTest struct {
		cancel  context.CancelFunc
		done    chan struct{}
		hit     chan string
		release chan struct{}
		owned   atomic.Bool
	}
	agents := make([]*agentTest, 0, 2)
	for i, name := range names {
		n := &agentTest{done: make(chan struct{}), hit: make(chan string, 1), release: make(chan struct{})}
		agents = append(agents, n)
		node, stop := context.WithCancel(ctx)
		n.cancel = stop
		bundle := issue(t, l.cfg, name, true)
		roots, err := pki.Roots(bundle.TLSDir)
		if err != nil {
			t.Fatal(err)
		}
		cert, err := pki.Pair(bundle.TLSDir, "worker")
		if err != nil {
			t.Fatal(err)
		}
		security := credentials.NewTLS(&tls.Config{RootCAs: roots, Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13})
		conn, err := grpc.NewClient(bundle.RPC, grpc.WithTransportCredentials(security), grpc.WithUnaryInterceptor(func(ctx context.Context, method string, request, reply any, conn *grpc.ClientConn, next grpc.UnaryInvoker, opts ...grpc.CallOption) error {
			err := next(ctx, method, request, reply, conn, opts...)
			if r, ok := request.(*pb.ReportRequest); ok && err == nil && r.GetVideoPercent() == 1 && n.owned.CompareAndSwap(true, false) {
				n.hit <- r.TaskId
				select {
				case <-n.release:
				case <-node.Done():
					return node.Err()
				}
			}
			return err
		}))
		if err != nil {
			t.Fatal(err)
		}
		executor, err := sandbox.NewProfile(ctx, datasetImage, 1, 512, 1, t.TempDir(), name)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { executor.Close() })
		agent := worker.Agent{Hardware: runtimeTestHost{}, Executor: executor, RuntimeInventory: caches[i].Discover,
			Video: &sandbox.Video{Cache: caches[i], Approval: p}, Connection: conn, Offer: scheduler.Offer{WorkerID: name, CPU: 1, MemoryMiB: 512},
			MaxConcurrentTasks: 1, ExecutionTimeout: 23 * time.Second}
		go func() { defer close(n.done); defer conn.Close(); agent.Run(node) }()
		defer func() { n.cancel(); <-n.done }()
	}
	waitReady := func() {
		for {
			workers, err := db.MediaWorkers(ctx, p.ID(), p.CPU, p.RAM)
			if err != nil {
				t.Fatal(err)
			}
			if len(workers) == 2 {
				break
			}
			select {
			case <-ctx.Done():
				t.Fatal("workers unavailable")
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	waitReady()
	submit := func(mode string) (string, time.Time) {
		t.Helper()
		started := time.Now()
		var job struct {
			ID string `json:"job_id"`
		}
		spec := fmt.Sprintf(`{"version":1,"category":"video","runtime":{"adapter":{"name":"grid.video","version":1},"project_sha256":%q},"inputs":[{"kind":"video-sha256","ref":%q}],"retry":{"max_attempts":3,"side_effect_free":true}}`, p.ID(), p.Input)
		if err := l.request("POST", "/v1/workloads/specifications?execution="+mode, spec, 201, &job); err != nil {
			t.Fatal(err)
		}
		return job.ID, started
	}
	single, started := submit("single")
	waitMediaJob(t, ctx, l, single, 1)
	one := time.Since(started)
	waitReady()
	parallel, started := submit("parallel")
	waitMediaJob(t, ctx, l, parallel, 3)
	two := time.Since(started)
	waitReady()
	t.Logf("local 3s clip, warm prepared runtimes: one task %v; two segments and assembly %v", one, two)
	for _, n := range agents {
		n.owned.Store(true)
	}
	failed, started := submit("parallel")
	var hits []string
	for _, n := range agents {
		select {
		case id := <-n.hit:
			hits = append(hits, id)
		case <-ctx.Done():
			t.Fatal("no overlap")
		}
	}
	if hits[0] == hits[1] {
		t.Fatal("duplicate active task")
	}
	var n int
	if err := db.Pool.QueryRow(ctx, "SELECT count(*) FROM tasks WHERE job_id=$1 AND state='running'", failed).Scan(&n); err != nil || n != 2 {
		t.Fatal("expected two running segments", n, err)
	}
	agents[0].cancel()
	<-agents[0].done
	close(agents[1].release)
	tasks := waitMediaJob(t, ctx, l, failed, 3)
	if tasks[2].Attempts != 1 || (tasks[0].Attempts+tasks[1].Attempts) != 3 {
		t.Fatal("unexpected attempts", tasks)
	}
	var reassigned bool
	if err := db.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM task_attempts WHERE task_id=$1 AND worker_id=$2 AND ordinal=2 AND outcome='success')`, hits[0], names[1]).Scan(&reassigned); err != nil || !reassigned {
		t.Fatal("no reassignment", err)
	}
	t.Logf("local recovery trial %v, including lease expiry", time.Since(started))
	path := "/v1/tasks/" + tasks[2].ID
	raw, _ := mediaRequest(t, ctx, l, "GET", path+"/result", "", nil, 200)
	result, err := p.Verify(raw)
	if err != nil || result.Segment == nil || !result.Segment.Assembly() || result.Frames != 36 || result.DurationMS != 3000 || !result.Audio {
		t.Fatal(result, err)
	}
	media, header := mediaRequest(t, ctx, l, "GET", path+"/artifacts/video.mp4", "", nil, 200)
	if digest(media) != result.SHA256 || header.Get("X-Checksum-SHA256") != result.SHA256 {
		t.Fatal("download hash")
	}
	validateVideoPlayback(t, ctx, imageID, input, media)
	fallback, _ := submit("auto")
	waitMediaJob(t, ctx, l, fallback, 1)
}

func TestAdaptiveImageBatches(t *testing.T) {
	datasetImage := os.Getenv("GRID_TEST_IMAGE_ID")
	if datasetImage == "" {
		t.Skip("set approved dataset image")
	}
	cfg := storageConfig(t)
	cfg.DatasetMaxFile = 1 << 20
	cfg.DatasetQuota = 4 << 20
	cfg.Scheduling = scheduler.Defaults()
	ctx, cancel := context.WithTimeout(t.Context(), 75*time.Second)
	defer cancel()
	b := benchCluster{live: start(t, cfg), db: credentialStore(t, cfg)}
	defer b.clean(t)
	var files []benchFile
	for i := range 8 {
		img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
		for y := range 16 {
			for x := range 16 {
				img.SetNRGBA(x, y, color.NRGBA{R: uint8(i * 25), G: uint8(x), B: uint8(y), A: 255})
			}
		}
		var raw bytes.Buffer
		if err := png.Encode(&raw, img); err != nil {
			t.Fatal(err)
		}
		files = append(files, benchFile{fmt.Sprintf("%02d.png", i), raw.Bytes()})
	}
	path := b.upload(t, benchCase{Format: "images", Files: files})
	request := `{"operation":{"kind":"image.resize","image":{"width":8,"height":8,"format":"png"}},"partition_profile":"adaptive-images"}`
	var job struct {
		ID         string `json:"job_id"`
		Partitions int
	}
	if err := b.request("POST", path+"/jobs", request, 201, &job); err != nil || job.Partitions != 2 {
		t.Fatal(job, err)
	}
	var engines []*sandbox.Docker
	for range 2 {
		engine, err := sandbox.New(ctx, datasetImage, 1, 128, 1)
		if err != nil {
			t.Fatal(err)
		}
		engines = append(engines, engine)
		defer engine.Close()
	}
	var agents []*benchNode
	for _, profile := range benchNodes(t, b.live, 0, engines, false) {
		n := &benchNode{benchProfile: profile, gateAt: 1, hit: make(chan string, 1), release: make(chan struct{})}
		n.launch(t, ctx)
		defer n.shutdown(t)
		agents = append(agents, n)
	}
	var first string
	for _, agent := range agents {
		select {
		case id := <-agent.hit:
			if first == id {
				t.Fatal("workers processed the same batch")
			}
			first = id
		case <-ctx.Done():
			t.Fatal("no batch overlap")
		}
	}
	for _, agent := range agents {
		close(agent.release)
	}
	waitMediaJob(t, ctx, b.live, job.ID, 2)
	route := "/v1/jobs/" + job.ID + "/artifact"
	raw, _ := mediaRequest(t, ctx, b.live, "GET", route, "", nil, 200)
	again, _ := mediaRequest(t, ctx, b.live, "GET", route, "", nil, 200)
	if !bytes.Equal(raw, again) {
		t.Fatal("archive bytes changed")
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || len(z.File) != 8 {
		t.Fatal("archive", err)
	}
	for i, item := range z.File {
		if item.Name != fmt.Sprintf("%06d.png", i+1) || strings.Contains(item.Name, "/") {
			t.Fatal(item.Name)
		}
		src, e := item.Open()
		if e != nil {
			t.Fatal(e)
		}
		img, e := png.Decode(src)
		src.Close()
		if e != nil || img.Bounds() != image.Rect(0, 0, 8, 8) {
			t.Fatal("image shape", e)
		}
		for y := range 8 {
			for x := range 8 {
				if got := color.NRGBAModel.Convert(img.At(x, y)); got != (color.NRGBA{R: uint8(i * 25), G: uint8(x * 2), B: uint8(y * 2), A: 255}) {
					t.Fatal("wrong image, order or pixel", i, x, y, got)
				}
			}
		}
	}
}

func validateVideoPlayback(t *testing.T, ctx context.Context, imageID string, source, output []byte) {
	t.Helper()
	dir := t.TempDir()
	for name, data := range map[string][]byte{"source.mp4": source, "output.mp4": output} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	script := `import json,subprocess
def output(*args):
 return subprocess.check_output(args)
p=json.loads(output("ffprobe","-v","error","-count_frames","-show_streams","-show_format","-of","json","/verify/output.mp4"))
v,a=p["streams"]
assert v["codec_name"]=="h264" and (v["width"],v["height"])==(160,90) and int(v["nb_read_frames"])==36
assert float(v["duration"])==3 and float(a["start_time"])==0 and abs(float(a["duration"])-3)<0.001
def audio(file):
 return output("ffmpeg","-v","error","-xerror","-i","/verify/"+file,"-map","0:a:0","-f","s16le","-")
assert audio("source.mp4")==audio("output.mp4")
def frames(file):
 return output("ffmpeg","-v","error","-xerror","-i","/verify/"+file,"-map","0:v:0","-vf","scale=32:18:flags=lanczos,format=gray","-f","rawvideo","-threads","1","-")
source, result = frames("source.mp4"), frames("output.mp4")
stride=32*18
assert len(source)==len(result)==stride*36
for i in range(0,len(result),stride):
 # Resampling and lossy compression can perturb brightness by a few levels.
 assert sum(abs(a-b) for a,b in zip(source[i:i+stride],result[i:i+stride]))/stride < 6
`
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "--pull=never", "--network=none", "--read-only", "--user", "65532:65532", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--ipc=none", "--pids-limit=64", "--cpus=1", "--memory=512m", "--mount", "type=bind,source="+dir+",target=/verify,readonly", "--entrypoint=python3", imageID, "-I", "-S", "-B", "-c", script)
	if data, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("independent playback and decoded audio comparison: %v %s", e, data)
	}
}

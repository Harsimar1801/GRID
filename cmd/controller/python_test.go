package main

import (
	"archive/zip"
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/artifact"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/storage"
	"grid.local/grid/internal/transport"
	"grid.local/grid/internal/worker"
	"grid.local/grid/internal/workload/pythonjob"
)

func TestPythonAdapter(t *testing.T) {
	image, datasetImage := os.Getenv("GRID_TEST_RUNTIME_PYTHON_IMAGE"), os.Getenv("GRID_TEST_IMAGE_ID")
	if image == "" || datasetImage == "" {
		t.Skip("set reviewed Python and GRID dataset image IDs")
	}
	cfg := storageConfig(t)
	cfg.Scheduling = scheduler.Defaults()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	active := t.TempDir()
	cache, err := sandbox.NewRuntimeCache(active, runtimeRegistry(t, image), 2<<30)
	if err != nil {
		t.Fatal(err)
	}
	cap, err := cache.Prepare(ctx, runtimeprofile.Python, image)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cache.Clean(t.Context(), runtimeprofile.Python); err != nil {
			t.Error(err)
		}
	}()
	bundle, err := os.Create(filepath.Join(active, "work.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer bundle.Close()
	z := zip.NewWriter(bundle)
	for name, data := range map[string]string{
		"grid.json": `{"version":1,"runtime":"python","entry_point":"main.py","inputs":[],"dependencies":[]}`,
		"main.py": `import csv, os, sys
from pathlib import Path
cg = Path("/sys/fs/cgroup")
assert (cg / "cpu.max").read_text().split() == ["50000", "100000"]
assert int((cg / "memory.max").read_text()) == 128 * 1024**2
assert int((cg / "pids.max").read_text()) == 32
assert set(os.listdir("/sys/class/net")) == {"lo"}
assert not Path("/var/run/docker.sock").exists()
assert os.getuid() == 65532
assert sys.argv[1:] == ["--value", "7"]
with open(os.environ["GRID_INPUT"]) as source:
    count = sum(int(row["amount"]) for row in csv.DictReader(source))
print(count)
import time
time.sleep(4)
print("processed", file=sys.stderr)
print("password=private-fixture", file=sys.stderr)
Path(os.environ["GRID_OUTPUT"], "total.txt").write_text(str(count))
sys.exit(7)
`,
	} {
		f, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(f, data); err != nil {
			t.Fatal(err)
		}
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(bundle.Name())
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("amount\n3\n5\n")
	a := &pythonjob.Approval{Worker: "py-approved", Package: fmt.Sprintf("%x", sha256.Sum256(raw)), Image: image,
		Version: cap.Version, Input: fmt.Sprintf("%x", sha256.Sum256(data)), Args: []string{"--value", "7"}, CPU: 50, RAM: 128, Seconds: 30}
	if _, err = cache.PrepareDependencies(ctx, bundleAtStart(t, bundle), a.Package, a.Image); err != nil {
		t.Fatal(err)
	}
	cfg.RuntimeProfiles = runtimeRegistry(t, image)
	cfg.PythonApproval = a
	b := benchCluster{live: start(t, cfg), db: credentialStore(t, cfg)}
	defer b.clean(t)
	datasetPath := b.upload(t, benchCase{Format: "csv", Files: []benchFile{{"values.csv", data}}})
	spec := fmt.Sprintf(`{"version":1,"category":"python","runtime":{"adapter":{"name":"grid.python","version":1},"project_sha256":%q},"inputs":[{"kind":"dataset","ref":%q}]}`, a.ID(), strings.TrimPrefix(datasetPath, "/v1/datasets/"))
	var job struct {
		ID string `json:"job_id"`
	}
	if err = b.request("POST", "/v1/workloads/specifications", strings.Replace(spec, a.ID(), "bad", 1), 403, nil); err != nil {
		t.Fatal(err)
	}
	if err = b.request("POST", "/v1/workloads/specifications", spec, 201, &job); err != nil {
		t.Fatal(err)
	}
	other, err := transport.DialWorker(issue(t, b.cfg, "py-other", true))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	client := pb.NewGridServiceClient(other)
	reg, err := client.RegisterWorker(ctx, registration("py-other"))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Claim(ctx, &pb.ClaimRequest{WorkerId: "py-other", SessionId: reg.SessionId, SupportsFencing: true, PredefinedOperations: true, ProjectSha256: a.ID(), CpuSlots: 1, MemoryMib: 128})
	if err != nil || resp.GetAssignment() != nil {
		t.Fatal("unapproved claim", err)
	}
	conn, err := transport.DialWorker(issue(t, b.cfg, a.Worker, true))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	exec, err := sandbox.NewProfile(ctx, datasetImage, 1, 128, 1, t.TempDir(), a.Worker)
	if err != nil {
		t.Fatal(err)
	}
	defer exec.Close()
	agent := &worker.Agent{Hardware: runtimeTestHost{}, Executor: exec, RuntimeInventory: cache.Discover, Python: &sandbox.Python{Cache: cache, Approval: a, Bundle: bundle.Name()},
		Connection: conn, Offer: scheduler.Offer{WorkerID: a.Worker, CPU: 1, MemoryMiB: 128}, MaxConcurrentTasks: 1, ExecutionTimeout: 45 * time.Second}
	work, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); agent.Run(work) }()
	defer func() { stop(); <-done }()
	var task string
	if err = b.db.Pool.QueryRow(ctx, "SELECT id FROM tasks WHERE job_id=$1", job.ID).Scan(&task); err != nil {
		t.Fatal(err)
	}
	// Exercise the same operator stream as the console. A worker with a
	// different certificate cannot write even when given the exact proof.
	open := func(jobID, after string, auth bool, want int) *http.Response {
		t.Helper()
		req, e := http.NewRequestWithContext(ctx, "GET", "http://"+b.cfg.HTTP+"/v1/jobs/"+jobID+"/tasks/"+task+"/events", nil)
		if e != nil {
			t.Fatal(e)
		}
		if auth {
			req.Header.Set("Authorization", "Bearer "+b.cfg.Token)
		}
		if after != "" {
			req.Header.Set("Last-Event-ID", after)
		}
		res, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		if res.StatusCode != want {
			res.Body.Close()
			t.Fatal("unexpected stream status", res.StatusCode)
		}
		return res
	}
	open(job.ID, "", false, 401).Body.Close()
	open(task, "", true, 404).Body.Close()
	open(job.ID, "-1", true, 400).Body.Close()
	open(job.ID, "1000000", true, 409).Body.Close()
	live := open(job.ID, "", true, 200)
	defer live.Body.Close()
	scan := bufio.NewScanner(live.Body)
	var cursor int
	var deps, usage bool
	for scan.Scan() {
		line := scan.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var ev struct {
			Seq        int
			Kind, Text string
			Memory     uint64 `json:"memory_bytes"`
		}
		if e := json.Unmarshal([]byte(line[6:]), &ev); e != nil {
			t.Fatal(e)
		}
		if ev.Text == "dependencies_ready" {
			deps = true
		}
		if ev.Kind == "usage" && ev.Memory > 0 {
			usage = true
		}
		if ev.Kind == "stdout" && ev.Text == "8" {
			cursor = ev.Seq
			break
		}
	}
	live.Body.Close()
	if cursor < 1 || !deps || !usage {
		t.Fatal("missing live events", cursor, deps, usage, scan.Err())
	}
	var next uint32
	forged := &pb.ReportRequest{TaskId: task}
	if e := b.db.Pool.QueryRow(ctx, "SELECT attempt_id,lease_id,attempts,last_batch+1 FROM tasks t JOIN execution_streams s ON s.task_id=t.id WHERE t.id=$1 AND state='running'", task).Scan(&forged.AttemptId, &forged.LeaseId, &forged.FencingToken, &next); e != nil {
		t.Fatal("expected stdout before exit", e)
	}
	forged.Outcome = &pb.ReportRequest_ExecutionUpdate{ExecutionUpdate: &pb.ExecutionUpdate{Sequence: next, Samples: []*pb.ExecutionSample{{Stage: "run", Kind: "stdout", Text: "foreign"}}}}
	if _, e := client.Report(ctx, forged); status.Code(e) != codes.FailedPrecondition {
		t.Fatal("foreign event", e)
	}
	resumed := open(job.ID, strconv.Itoa(cursor), true, 200)
	dataAfter, e := io.ReadAll(resumed.Body)
	resumed.Body.Close()
	text := string(dataAfter)
	for _, frame := range strings.Split(text, "\n\n") {
		if !strings.Contains(frame, "event: execution\n") {
			continue
		}
		cursor++
		if !strings.HasPrefix(frame, "id: "+strconv.Itoa(cursor)+"\n") {
			t.Fatal("expected contiguous replay", cursor)
		}
	}
	if e != nil || !strings.Contains(text, "event: end") || !strings.Contains(text, "processed") || !strings.Contains(text, "[redacted]") || strings.Contains(text, "private-fixture") || strings.Contains(text, "foreign") || !strings.Contains(text, "exit_code") {
		t.Fatal("incorrect replay", e)
	}
	for {
		var progress struct{ State string }
		if err = b.request("GET", "/v1/jobs/"+job.ID, "", 200, &progress); err != nil {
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
	objects, e := storage.Connect(cfg.Objects)
	if e != nil {
		t.Fatal(e)
	}
	registerArtifactCleanup(t, b.db, objects)
	path := "/v1/jobs/" + job.ID + "/tasks/" + task + "/artifacts"
	var m, replay artifact.Manifest
	if e = b.request("GET", path, "", 200, &m); e != nil {
		t.Fatal(e)
	}
	if e = b.request("GET", path, "", 200, &replay); e != nil || !m.ExpiresAt.Equal(replay.ExpiresAt) {
		t.Fatal("unrepeatable manifest", e)
	}
	entries := map[string]artifact.Entry{}
	for _, item := range m.Entries {
		entries[item.ID] = item
	}
	if entries["file-0"].SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte("8"))) || entries["report"].Kind != "report" || entries["events"].Kind != "log" || entries["run-stderr"].Kind != "log" {
		t.Fatal(m)
	}
	if e = b.request("GET", "/v1/tasks/"+task+"/artifacts/total.txt", "", 200, nil); e != nil {
		t.Fatal(e)
	}
	var report pythonjob.Result
	if err = b.request("GET", "/v1/tasks/"+task+"/result", "", 200, &report); err != nil {
		t.Fatal(err)
	}
	if report.Exit != 7 || string(report.Stdout) != "8\n" || string(report.Stderr) != "processed\n[redacted]\n" ||
		len(report.Artifacts) != 1 || report.Artifacts[0].Name != "total.txt" || string(report.Artifacts[0].Data) != "8" {
		t.Fatalf("%+v", report)
	}

	// A second submission uses the same approved program. Cancel it while
	// the actual worker is running after observing a new stdout event.
	if err = b.request("POST", "/v1/workloads/specifications", spec, 201, &job); err != nil {
		t.Fatal(err)
	}
	if err = b.db.Pool.QueryRow(ctx, "SELECT id FROM tasks WHERE job_id=$1", job.ID).Scan(&task); err != nil {
		t.Fatal(err)
	}
	stream := open(job.ID, "", true, 200)
	defer stream.Body.Close()
	activeOutput := false
	scan = bufio.NewScanner(stream.Body)
	for scan.Scan() {
		line := scan.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var event struct{ Kind, Text string }
		if err := json.Unmarshal([]byte(line[6:]), &event); err != nil {
			t.Fatal(err)
		}
		if event.Kind == "stdout" && event.Text == "8" {
			activeOutput = true
			break
		}
	}
	if !activeOutput {
		t.Fatal("did not observe second invocation running", scan.Err())
	}
	if err = b.request("POST", "/v1/jobs/"+job.ID+"/cancel", "", 204, nil); err != nil {
		t.Fatal(err)
	}
	var state string
	var successes int
	if err = b.db.Pool.QueryRow(ctx, `SELECT state,(SELECT count(*) FROM task_attempts WHERE task_id=t.id AND outcome='success')
 FROM tasks t WHERE id=$1`, task).Scan(&state, &successes); err != nil || state != "cancelled" || successes != 0 {
		t.Fatalf("cancelled attempt state=%q successful attempts=%d: %v", state, successes, err)
	}
}

func bundleAtStart(t *testing.T, f *os.File) *os.File {
	t.Helper()
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	return f
}

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/project"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/storage"
	"grid.local/grid/internal/transport"
	"grid.local/grid/internal/worker"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/predefined"
)

func runWorker(t *testing.T, l live, executor worker.Executor, timeout time.Duration) {
	t.Helper()
	runApprovedWorker(t, l, executor, timeout, nil)
}

func runApprovedWorker(t *testing.T, l live, executor worker.Executor, timeout time.Duration, pkg *project.Package) {
	t.Helper()
	bundle := issue(t, l.cfg, "isolated", true)
	conn, err := transport.DialWorker(bundle)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	ctx, cancel := context.WithCancel(t.Context())
	agent := worker.Agent{Project: pkg, Connection: conn, Offer: scheduler.Offer{WorkerID: "isolated", CPU: 1, MemoryMiB: 64}, MaxConcurrentTasks: 1, Executor: executor, ExecutionTimeout: timeout}
	stopped := make(chan struct{})
	go func() { defer close(stopped); agent.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-stopped:
		case <-time.After(15 * time.Second):
			t.Error("worker did not stop")
		}
	})
}

func TestIsolatedWorker(t *testing.T) {
	id := os.Getenv("GRID_TEST_IMAGE_ID")
	if id == "" {
		t.Skip("set GRID_TEST_IMAGE_ID to the trusted local image")
	}
	cfg := storageConfig(t)
	cfg.Scheduling = scheduler.Defaults()
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	binary := filepath.Join(t.TempDir(), "worker.exe")
	if err := exec.CommandContext(ctx, "go", "build", "-o", binary, "../worker").Run(); err != nil {
		t.Fatal("worker build", err)
	}
	objects, err := storage.Connect(cfg.Objects)
	if err != nil {
		t.Fatal(err)
	}
	if err = objects.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	key := "datasets/isolated-" + uuid.NewString()
	content := strings.Repeat("one\n二\n", 20000) + "end"
	if err = objects.Put(ctx, key, strings.NewReader(content), int64(len(content))); err != nil {
		t.Fatal(err)
	}
	defer objects.Delete(ctx, key)
	bootstrap := cfg
	bootstrap.LeaseSeconds = 5
	l := start(t, bootstrap)
	managedID := submitManagedFixture(t, l)
	interruptBatchWorker(t, ctx, l)
	l.stop()
	l = start(t, cfg)
	job, err := l.rpc.Submit(ctx, &pb.SubmitRequest{InputKeys: []string{key}, MaxAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := l.request("DELETE", "/v1/datasets/"+managedID.dataset, "", 204, nil); err != nil {
			t.Error(err)
		}
	}()
	bundle := issue(t, l.cfg, "isolated", true)
	process := exec.CommandContext(ctx, binary)
	process.Dir = t.TempDir()
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(entry), "GRID_") {
			process.Env = append(process.Env, entry)
		}
	}
	process.Env = append(process.Env, "GRID_PARTICIPATE=true", "GRID_WORKER_ID=isolated", "GRID_RPC_ADDR="+bundle.RPC,
		"GRID_TLS_DIR="+bundle.TLSDir, "GRID_EXECUTION_IMAGE_ID="+id, "GRID_CPU_SLOTS=1", "GRID_MEMORY_MIB=64")
	var logs bytes.Buffer
	process.Stderr = &logs
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- process.Wait() }()
	for {
		select {
		case err := <-exited:
			t.Fatal("worker exited early", err)
		default:
		}
		progress, err := l.rpc.Inspect(ctx, &pb.InspectRequest{JobId: job.JobId})
		if err != nil {
			t.Fatal(err)
		}
		if progress.State == string(execution.Succeeded) {
			if progress.Lines != 40001 || progress.Completed != 1 {
				t.Fatal(progress)
			}
			break
		}
		if progress.State == string(execution.Failed) {
			t.Fatal("isolated execution failed")
		}
		time.Sleep(100 * time.Millisecond)
	}
	verifyManagedFixture(t, ctx, l, managedID)
	if err := credentialStore(t, cfg).Revoke(ctx, "isolated"); err != nil {
		t.Fatal(err)
	}
	tasks, err := credentialStore(t, cfg).Tasks(ctx, job.JobId)
	if err != nil || len(tasks) != 1 || !bytes.Contains(tasks[0].SchedulingDecision, []byte("completion_time")) {
		t.Fatal("missing durable scheduling decision", err)
	}
	var size, transferred int
	err = credentialStore(t, cfg).Pool.QueryRow(ctx, `SELECT t.input_bytes,a.transfer_bytes
	FROM tasks t JOIN task_attempts a ON a.id=t.attempt_id WHERE t.id=$1 AND a.transfer_seconds>0`, tasks[0].ID).
		Scan(&size, &transferred)
	if err != nil || size != len(content) || transferred != size {
		t.Fatal("missing size hint or measured transfer", err)
	}
	if err := <-exited; err != nil {
		t.Fatal("worker shutdown", err)
	}
	if !strings.Contains(logs.String(), "partition resumed") || !strings.Contains(logs.String(), "checkpoint published") || strings.Count(logs.String(), `"event":"completed"`) < 2 || strings.Contains(logs.String(), "lease_id") ||
		strings.Contains(logs.String(), "session_id") || strings.Contains(logs.String(), cfg.Token) || strings.Contains(logs.String(), key) {
		t.Fatal("missing execution events or private log data")
	}
}

type managedFixture struct{ dataset, job string }

// Stop the first client immediately after the remote publication. The real
// compiled replacement must skip that batch after a controller restart.
func interruptBatchWorker(t *testing.T, ctx context.Context, l live) {
	t.Helper()
	conn, err := transport.DialWorker(issue(t, l.cfg, "first", true))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	client := pb.NewGridServiceClient(conn)
	reg, err := client.RegisterWorker(ctx, registration("first"))
	if err != nil {
		t.Fatal(err)
	}
	reply, err := client.Claim(ctx, &pb.ClaimRequest{SupportsFencing: true, WorkerId: "first", SessionId: reg.SessionId, CpuSlots: 1, MemoryMib: 128, PredefinedOperations: true, CheckpointVersion: 1})
	if err != nil || len(reply.GetAssignment().GetBatchPlan().GetEnds()) != 2 {
		t.Fatal("no batch plan", err)
	}
	a := reply.Assignment
	if _, err = client.Report(ctx, &pb.ReportRequest{TaskId: a.TaskId, LeaseId: a.LeaseId, AttemptId: a.AttemptId, FencingToken: a.FencingToken, Outcome: &pb.ReportRequest_Started{Started: true}}); err != nil {
		t.Fatal(err)
	}
	input, err := client.FetchInput(ctx, &pb.FetchInputRequest{TaskId: a.TaskId, LeaseId: a.LeaseId, AttemptId: a.AttemptId, FencingToken: a.FencingToken})
	if err != nil {
		t.Fatal(err)
	}
	var data bytes.Buffer
	for {
		chunk, err := input.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data.Write(chunk.Data)
	}
	c, err := predefined.Decode(a.OperationConfig)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := predefined.Run(ctx, c, io.LimitReader(&data, a.BatchPlan.Ends[0]))
	if err != nil {
		t.Fatal(err)
	}
	req := &pb.ReportRequest{TaskId: a.TaskId, LeaseId: a.LeaseId, AttemptId: a.AttemptId, FencingToken: a.FencingToken, Outcome: &pb.ReportRequest_Batch{Batch: &pb.BatchResult{Version: 1, Ordinal: 1, Output: raw}}}
	if _, err = client.Report(ctx, req); err != nil {
		t.Fatal(err)
	}
	var progress struct {
		Records int64  `json:"completed_records"`
		Digest  string `json:"checkpoint_sha256"`
	}
	if err := l.request("GET", "/v1/tasks/"+a.TaskId+"/checkpoint", "", 200, &progress); err != nil || progress.Records != 1 || len(progress.Digest) != 64 {
		t.Fatal(progress, err)
	}
}

func submitManagedFixture(t *testing.T, l live) managedFixture {
	t.Helper()
	var data bytes.Buffer
	mp := multipart.NewWriter(&data)
	part, err := mp.CreateFormFile("file", "input.csv")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("team,value\nb,2.5\na,10\nb,0.5\na,2.5\n")); err != nil {
		t.Fatal(err)
	}
	if err := mp.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+l.cfg.HTTP+"/v1/datasets?name=managed&format=csv", &data)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+l.cfg.Token)
	req.Header.Set("Content-Type", mp.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var dataset struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&dataset); err != nil || resp.StatusCode != 201 || dataset.ID == "" {
		t.Fatal(resp.StatusCode, err)
	}
	path := "/v1/datasets/" + dataset.ID
	var job struct {
		ID string `json:"job_id"`
	}
	if err := l.request("POST", path+"/jobs", `{"operation":{"kind":"csv.group","column":"value","group_by":["team"]},"max_records":2,"checkpoint_records":1}`, 201, &job); err != nil {
		t.Fatal(err)
	}
	if err := l.request("DELETE", path, "", 409, nil); err != nil {
		t.Fatal(err)
	}
	if err := l.request("GET", "/v1/jobs/"+job.ID+"/result", "", 409, nil); err != nil {
		t.Fatal(err)
	}
	if err := l.request("GET", "/v1/jobs/"+job.ID+"/artifact", "", 409, nil); err != nil {
		t.Fatal(err)
	}
	return managedFixture{dataset.ID, job.ID}
}

func verifyManagedFixture(t *testing.T, ctx context.Context, l live, fixture managedFixture) {
	t.Helper()
	for {
		progress, err := l.rpc.Inspect(ctx, &pb.InspectRequest{JobId: fixture.job})
		if err != nil {
			t.Fatal(err)
		}
		if progress.State == string(execution.Succeeded) {
			break
		}
		if progress.State == string(execution.Failed) {
			t.Fatal("managed job failed")
		}
		time.Sleep(100 * time.Millisecond)
	}
	var tasks []execution.Task
	if err := l.request("GET", "/v1/jobs/"+fixture.job+"/tasks", "", 200, &tasks); err != nil || len(tasks) != 2 {
		t.Fatal(tasks, err)
	}
	for _, task := range tasks {
		var output predefined.Result
		if err := l.request("GET", "/v1/tasks/"+task.ID+"/result", "", 200, &output); err != nil ||
			output.Scope != "partition" || output.Metrics.RecordsIn != 2 || output.Metrics.InputBytes == 0 {
			t.Fatal(output, err)
		}
	}
	var global predefined.Result
	if err := l.request("GET", "/v1/jobs/"+fixture.job+"/result", "", 200, &global); err != nil ||
		global.Scope != "global" || global.Metrics.RecordsIn != 4 {
		t.Fatal(global, err)
	}
	var groups []predefined.Group
	if err := json.Unmarshal(global.Data, &groups); err != nil || len(groups) != 2 || groups[0].Summary.Sum != "25/2" || groups[1].Summary.Sum != "3" {
		t.Fatal(string(global.Data), err)
	}
	path := "/v1/jobs/" + fixture.job + "/artifact"
	var previous []byte
	for i := 0; i < 2; i++ {
		req, err := http.NewRequestWithContext(ctx, "GET", "http://"+l.cfg.HTTP+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+l.cfg.Token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(res.Body)
		res.Body.Close()
		var got []predefined.Group
		if err != nil || res.StatusCode != 200 || res.Header.Get("X-Checksum-SHA256") != fmt.Sprintf("%x", sha256.Sum256(data)) ||
			json.Unmarshal(data, &got) != nil || len(got) != 2 || got[0].Summary.Mean != "25/4" || got[1].Summary.Mean != "3/2" ||
			i > 0 && !bytes.Equal(data, previous) {
			t.Fatal("bad artifact", res.StatusCode, err)
		}
		previous = data
	}
	// Exercise corruption in this test's disposable schema only.
	pool := credentialStore(t, l.cfg).Pool
	for _, sql := range []string{
		"UPDATE result_manifests SET partitions=partitions[1:1] WHERE job_id=$1",
		"UPDATE result_manifests SET partitions=ARRAY[partitions[1],partitions[1]] WHERE job_id=$1",
		"UPDATE result_manifests SET partitions=(SELECT array_agg(input_key ORDER BY input_ordinal) FROM tasks WHERE job_id=$1)||ARRAY['missing'] WHERE job_id=$1",
	} {
		if _, err := pool.Exec(ctx, sql, fixture.job); err != nil {
			t.Fatal(err)
		}
		if err := l.request("GET", path, "", 422, nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, "UPDATE result_manifests SET partitions=(SELECT array_agg(input_key ORDER BY input_ordinal) FROM tasks WHERE job_id=$1) WHERE job_id=$1", fixture.job); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE result_receipts SET digest=sha256('broken'::bytea) WHERE attempt_id=(SELECT attempt_id FROM tasks WHERE id=$1)", tasks[0].ID); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{path, "/v1/tasks/" + tasks[0].ID + "/result", "/v1/jobs/" + fixture.job + "/result"} {
		if err := l.request("GET", target, "", 422, nil); err != nil {
			t.Fatal(err)
		}
	}
}

// Block until the worker cancels its execution context. This tests the
// controller's cancellation path independently of Docker startup speed.
type blockingExecution struct {
	started chan struct{}
	stopped chan error
}

func (b blockingExecution) Execute(ctx context.Context, _ workload.Partition, _ sandbox.Stage) (workload.Result, error) {
	close(b.started)
	<-ctx.Done()
	b.stopped <- ctx.Err()
	return workload.Result{}, ctx.Err()
}

func TestWorkerCancellationAndTimeout(t *testing.T) {
	for _, cancelJob := range []bool{true, false} {
		l := start(t, isolated(t))
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		job, err := l.rpc.Submit(ctx, &pb.SubmitRequest{InputKeys: []string{"datasets/sample"}, MaxAttempts: 1})
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		executor := blockingExecution{make(chan struct{}), make(chan error, 1)}
		timeout := time.Second
		expected := context.DeadlineExceeded
		terminal := execution.Failed
		if cancelJob {
			timeout = 30 * time.Second
			expected = context.Canceled
			terminal = execution.Cancelled
		}
		runWorker(t, l, executor, timeout)
		select {
		case <-executor.started:
		case <-ctx.Done():
			cancel()
			t.Fatal("execution never started")
		}
		if cancelJob {
			if _, err := l.rpc.Cancel(ctx, &pb.CancelRequest{JobId: job.JobId}); err != nil {
				cancel()
				t.Fatal(err)
			}
		}
		select {
		case err := <-executor.stopped:
			if err != expected {
				cancel()
				t.Fatal(err)
			}
		case <-ctx.Done():
			cancel()
			t.Fatal("execution not interrupted")
		}
		for {
			state, err := l.rpc.Inspect(ctx, &pb.InspectRequest{JobId: job.JobId})
			if err != nil {
				cancel()
				t.Fatal(err)
			}
			if state.State == string(terminal) {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		cancel()
	}
}

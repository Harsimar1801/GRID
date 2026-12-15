package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/config"
	"grid.local/grid/internal/execution"
)

// Run in a child process so a hard kill bypasses graceful shutdown. Supply
// the isolated database configuration through stdin, never the command line.
func TestQueueCrashRecovery(t *testing.T) {
	if os.Getenv("GRID_QUEUE_TEST_CHILD") == "1" {
		var cfg config.Config
		if err := json.NewDecoder(os.Stdin).Decode(&cfg); err != nil {
			t.Fatal("bad child configuration")
		}
		if err := run(t.Context(), cfg, false, func(e endpoints) { _ = json.NewEncoder(os.Stdout).Encode(e) }); err != nil {
			t.Fatal(err)
		}
		return
	}
	cfg := isolated(t)
	cfg.LeaseSeconds = 5
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.CommandContext(ctx, binary, "-test.run=^TestQueueCrashRecovery$")
	child.Env = append(os.Environ(), "GRID_QUEUE_TEST_CHILD=1")
	input, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	child.Stdin = bytes.NewReader(input)
	output, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if child.ProcessState == nil {
			_ = child.Process.Kill()
			_ = child.Wait()
		}
	}()
	var addresses endpoints
	if err := json.NewDecoder(output).Decode(&addresses); err != nil {
		t.Fatal("child controller startup failed", err)
	}
	remote := cfg
	remote.HTTP, remote.RPC = addresses.HTTP, addresses.RPC
	client := live{cfg: remote}
	var job struct {
		ID string `json:"job_id"`
	}
	if err := client.request("POST", "/v1/jobs", `{"input_keys":["datasets/a","datasets/b"],"priority":75,"max_attempts":2,"retry_seconds":1}`, 201, &job); err != nil {
		t.Fatal(err)
	}
	bundle := issue(t, remote, "desk", true)
	worker := workerClient(t, bundle)
	reg, err := worker.RegisterWorker(ctx, registration("desk"))
	if err != nil {
		t.Fatal(err)
	}
	offer := &pb.ClaimRequest{SupportsFencing: true, WorkerId: "desk", SessionId: reg.SessionId, CpuSlots: 1, MemoryMib: 128}
	take := func() *pb.Assignment {
		response, err := worker.Claim(ctx, offer)
		if err != nil || response.Assignment == nil {
			t.Fatal("claim failed", err)
		}
		return response.Assignment
	}
	first := take()
	saved := &pb.ReportRequest{TaskId: first.TaskId, LeaseId: first.LeaseId, AttemptId: first.AttemptId, FencingToken: first.FencingToken, Outcome: &pb.ReportRequest_CheckpointLines{CheckpointLines: 4}}
	if _, err := worker.Report(ctx, saved); err != nil {
		t.Fatal(err)
	}
	// Hold an advisory lock in this test's disposable schema. The child
	// will have written both the result and attempt outcome when it blocks.
	db := credentialStore(t, cfg)
	if _, err := db.Pool.Exec(ctx, `CREATE FUNCTION block_commit() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN PERFORM pg_advisory_xact_lock(hashtextextended(current_schema(), 0)); RETURN NEW; END $$;
 CREATE TRIGGER block_commit AFTER UPDATE ON task_attempts FOR EACH ROW
 WHEN (NEW.outcome='success') EXECUTE FUNCTION block_commit()`); err != nil {
		t.Fatal(err)
	}
	barrier, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer barrier.Rollback(context.Background())
	if _, err := barrier.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended(current_schema(),0))"); err != nil {
		t.Fatal(err)
	}
	lost := take()
	interrupted := make(chan error, 1)
	go func() {
		_, err := worker.Report(ctx, &pb.ReportRequest{TaskId: lost.TaskId, LeaseId: lost.LeaseId, AttemptId: lost.AttemptId, FencingToken: lost.FencingToken, Outcome: &pb.ReportRequest_Lines{Lines: 999}})
		interrupted <- err
	}()
	for {
		var blocked bool
		if err := barrier.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_locks WHERE locktype='advisory'
 AND NOT granted AND pg_backend_pid()=ANY(pg_blocking_pids(pid)))`).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		select {
		case err := <-interrupted:
			t.Fatal("report did not reach commit barrier", err)
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if child.Wait() == nil {
		t.Fatal("expected abrupt termination")
	}
	if err := <-interrupted; err == nil {
		t.Fatal("acknowledged an interrupted write")
	}
	if err := barrier.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	// DROP waits for PostgreSQL to finish aborting the dead connection.
	if _, err := db.Pool.Exec(ctx, "DROP TRIGGER block_commit ON task_attempts"); err != nil {
		t.Fatal(err)
	}
	var clean bool
	if err := db.Pool.QueryRow(ctx, `SELECT t.result IS NULL AND a.outcome IS NULL AND a.ended_at IS NULL
 FROM tasks t JOIN task_attempts a ON a.id=t.attempt_id WHERE t.id=$1`, lost.TaskId).Scan(&clean); err != nil || !clean {
		t.Fatal("partial commit", err)
	}
	task, err := db.Task(ctx, lost.TaskId)
	if err != nil || task.State != execution.Leased || task.Priority != 75 || task.MaxAttempts != 2 {
		t.Fatal(task, err)
	}
	// Let the database clock pass the lease while the controller is offline.
	if _, err := db.Pool.Exec(ctx, `SELECT pg_sleep(greatest(0,extract(epoch FROM expires_at-clock_timestamp())::float8)+0.05) FROM tasks WHERE id=$1`, lost.TaskId); err != nil {
		t.Fatal(err)
	}
	restarted := start(t, cfg)
	bundle.RPC = restarted.cfg.RPC
	worker = workerClient(t, bundle)
	if _, err := worker.Report(ctx, saved); err != nil {
		t.Fatal(err)
	}
	stale := &pb.ReportRequest{TaskId: lost.TaskId, LeaseId: lost.LeaseId, AttemptId: lost.AttemptId, FencingToken: lost.FencingToken, Outcome: &pb.ReportRequest_Lines{Lines: 90}}
	_, err = worker.Report(ctx, stale)
	requireCode(t, err, codes.FailedPrecondition)
	for {
		reply, err := worker.Claim(ctx, offer)
		if err != nil {
			t.Fatal(err)
		}
		if next := reply.Assignment; next != nil {
			if next.FencingToken != lost.FencingToken+1 || next.TaskId != lost.TaskId || next.AttemptId == lost.AttemptId || next.LeaseId == lost.LeaseId {
				t.Fatal("incorrect recovery assignment")
			}
			stale.LeaseId = next.LeaseId
			_, err = worker.Report(ctx, stale)
			requireCode(t, err, codes.FailedPrecondition)
			stale.AttemptId, stale.FencingToken = next.AttemptId, next.FencingToken
			if _, err := worker.Report(ctx, stale); err != nil {
				t.Fatal(err)
			}
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	state, err := db.Inspect(ctx, job.ID)
	if err != nil || state.State != execution.Succeeded || state.Lines != 94 || state.Completed != 2 {
		t.Fatal(state, err)
	}
}

func TestTaskCancellation(t *testing.T) {
	l := start(t, isolated(t))
	ctx := t.Context()
	if err := l.request("POST", "/v1/jobs", `{"input_keys":["datasets/a"],"priority":101}`, 400, nil); err != nil {
		t.Fatal(err)
	}
	job, err := l.rpc.Submit(ctx, &pb.SubmitRequest{InputKeys: []string{"datasets/a", "datasets/b"}, Priority: 9})
	if err != nil {
		t.Fatal(err)
	}
	db := credentialStore(t, l.cfg)
	tasks, err := db.Tasks(ctx, job.JobId)
	if err != nil || len(tasks) != 2 || tasks[0].State != execution.Pending || tasks[0].Priority != 9 {
		t.Fatal(tasks, err)
	}
	for _, task := range tasks {
		for range 2 {
			if err := l.request("POST", "/v1/tasks/"+task.ID+"/cancel", "", 204, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	state, err := db.Inspect(ctx, job.JobId)
	if err != nil || state.State != execution.Cancelled {
		t.Fatal(state, err)
	}
}

package main

import (
	"context"
	"strconv"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/transport"
)

// Drop the real authenticated transport mid-attempt. No unregister, failure
// report, test clock or manual recovery call should be needed.
func TestAutomaticRecoveryAfterTransportLoss(t *testing.T) {
	cfg := isolated(t)
	cfg.LeaseSeconds = 5
	cfg.Health = execution.HealthPolicy{Interval: time.Second, SuspectAfter: 2, OfflineAfter: 3}
	cfg.Scheduling = scheduler.Defaults()
	l := start(t, cfg)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	job, err := l.rpc.Submit(ctx, &pb.SubmitRequest{InputKeys: []string{"datasets/input"}, MaxAttempts: 2})
	if err != nil {
		t.Fatal(err)
	}
	bundle := issue(t, l.cfg, "lost", true)
	bundle.RPC = l.cfg.RPC
	conn, err := transport.DialWorker(bundle)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	client := pb.NewGridServiceClient(conn)
	register := func(c pb.GridServiceClient, id string) *pb.ClaimRequest {
		t.Helper()
		r, err := c.RegisterWorker(ctx, registration(id))
		if err != nil {
			t.Fatal(err)
		}
		return &pb.ClaimRequest{SupportsFencing: true, WorkerId: id, SessionId: r.SessionId, CpuSlots: 1, MemoryMib: 128}
	}
	offer := register(client, "lost")
	first, err := client.Claim(ctx, offer)
	if err != nil || first.Assignment == nil {
		t.Fatal(err)
	}
	a := first.Assignment
	if _, err := client.Report(ctx, &pb.ReportRequest{TaskId: a.TaskId, LeaseId: a.LeaseId, AttemptId: a.AttemptId, FencingToken: a.FencingToken, Outcome: &pb.ReportRequest_Started{Started: true}}); err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	path := "/v1/jobs/" + job.JobId + "/recovery"
	if err := l.request("GET", path+"?after=-1", "", 400, nil); err != nil {
		t.Fatal(err)
	}
	db := credentialStore(t, cfg)
	for {
		task, err := db.Task(ctx, a.TaskId)
		if err != nil {
			t.Fatal(err)
		}
		if task.State == execution.Retrying {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	var events []execution.RecoveryEvent
	if err := l.request("GET", path, "", 200, &events); err != nil || len(events) != 2 || events[0].Event != "lease_retained" ||
		events[1].Event != "retry_queued" || events[1].Reason != "worker_unavailable" {
		t.Fatal(events, err)
	}
	// Keep the task queued through another restart, with no workers available.
	l.stop()
	l = start(t, cfg)
	peer := workerClient(t, issue(t, l.cfg, "peer", true))
	nextOffer := register(peer, "peer")
	var next *pb.Assignment
	for next == nil {
		reply, err := peer.Claim(ctx, nextOffer)
		if err != nil {
			t.Fatal(err)
		}
		next = reply.Assignment
		if next == nil {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if next.TaskId != a.TaskId || next.AttemptId == a.AttemptId || next.LeaseId == a.LeaseId {
		t.Fatal("wrong reassignment")
	}
	bundle.RPC = l.cfg.RPC
	old := workerClient(t, bundle)
	_, err = old.Report(ctx, &pb.ReportRequest{TaskId: a.TaskId, LeaseId: a.LeaseId, AttemptId: a.AttemptId, FencingToken: a.FencingToken, Outcome: &pb.ReportRequest_Lines{Lines: 999}})
	requireCode(t, err, codes.FailedPrecondition)
	for range 2 {
		if _, err := peer.Report(ctx, &pb.ReportRequest{TaskId: next.TaskId, LeaseId: next.LeaseId, AttemptId: next.AttemptId, FencingToken: next.FencingToken, Outcome: &pb.ReportRequest_Lines{Lines: 7}}); err != nil {
			t.Fatal(err)
		}
	}
	var tail []execution.RecoveryEvent
	if err := l.request("GET", path+"?after="+strconv.FormatInt(events[1].ID, 10), "", 200, &tail); err != nil || len(tail) != 2 || tail[0].Event != "reassigned" || tail[1].Event != "recovered" || tail[1].WorkerID != "peer" {
		t.Fatal(err, tail)
	}
	result, err := db.Inspect(ctx, job.JobId)
	if err != nil || result.State != execution.Succeeded || result.Lines != 7 {
		t.Fatal(err, result)
	}
}

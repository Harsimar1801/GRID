package main

import (
	"encoding/json"
	"testing"
	"time"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/eta"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/scheduler"
)

func TestElasticAuthenticatedRedistribution(t *testing.T) {
	c := isolated(t)
	c.Scheduling = scheduler.Defaults()
	live := start(t, c)
	ctx := t.Context()
	job, err := live.rpc.Submit(ctx, &pb.SubmitRequest{InputKeys: []string{"datasets/a", "datasets/b", "datasets/c", "datasets/d"}})
	if err != nil {
		t.Fatal(err)
	}
	claim := func(name string) (pb.GridServiceClient, *pb.Assignment) {
		t.Helper()
		client := workerClient(t, issue(t, live.cfg, name, true))
		reg, err := client.RegisterWorker(ctx, registration(name))
		if err != nil {
			t.Fatal(err)
		}
		reply, err := client.Claim(ctx, &pb.ClaimRequest{SupportsFencing: true, WorkerId: name, SessionId: reg.SessionId, CpuSlots: 1, MemoryMib: 128})
		if err != nil || reply.Assignment == nil {
			t.Fatal(err)
		}
		return client, reply.Assignment
	}
	first, active := claim("original")
	if _, err := first.Report(ctx, &pb.ReportRequest{TaskId: active.TaskId, LeaseId: active.LeaseId, AttemptId: active.AttemptId, FencingToken: active.FencingToken, Outcome: &pb.ReportRequest_Started{Started: true}}); err != nil {
		t.Fatal(err)
	}
	path := "/v1/jobs/" + job.JobId + "/eta"
	var before eta.Estimate
	if err := live.request("GET", path, "", 200, &before); err != nil || before.Active != 1 || before.EligibleSlots != 1 {
		t.Fatal(before, err)
	}
	_, stolen := claim("arrival")
	if stolen.TaskId == active.TaskId {
		t.Fatal("interrupted existing owner")
	}
	var item execution.Task
	if err := live.request("GET", "/v1/tasks/"+stolen.TaskId, "", 200, &item); err != nil {
		t.Fatal(err)
	}
	var d scheduler.Decision
	if err := json.Unmarshal(item.SchedulingDecision, &d); err != nil || d.Balance == nil || d.Balance.Action != "stolen" || d.Balance.From != "original" {
		t.Fatal(d, err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; {
		var history []eta.Sample
		if err := live.request("GET", path+"/history", "", 200, &history); err != nil {
			t.Fatal(err)
		}
		if len(history) > 0 && history[len(history)-1].Active == 2 && history[len(history)-1].EligibleSlots == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("ETA did not refresh", history)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, err := first.Report(ctx, &pb.ReportRequest{TaskId: active.TaskId, LeaseId: active.LeaseId, AttemptId: active.AttemptId, FencingToken: active.FencingToken, Outcome: &pb.ReportRequest_Lines{Lines: 3}}); err != nil {
		t.Fatal(err)
	}
}

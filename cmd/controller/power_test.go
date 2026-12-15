package main

import (
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/proto"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/eta"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/scheduler"
)

func TestPowerTelemetryAdmissionAndYield(t *testing.T) {
	cfg := isolated(t)
	cfg.Scheduling = scheduler.Defaults()
	l := start(t, cfg)
	ctx := t.Context()
	w := workerClient(t, issue(t, l.cfg, "battery", true))
	registration, err := w.RegisterWorker(ctx, registration("battery"))
	if err != nil {
		t.Fatal(err)
	}
	job, err := l.rpc.Submit(ctx, &pb.SubmitRequest{InputKeys: []string{"datasets/power"}, MaxAttempts: 2})
	if err != nil {
		t.Fatal(err)
	}
	profile := &pb.HardwareProfile{OperatingSystem: "simulated", CpuArchitecture: "amd64", Limits: &pb.ContributionLimits{CpuSlots: 1, MemoryMib: 128, ConcurrentTasks: 1}}
	update := func(state pb.PowerParticipation, charging bool, percent uint32) error {
		profile.PowerParticipation = state
		profile.Charging = proto.Bool(charging)
		profile.BatteryPercent = proto.Uint32(percent)
		_, err := w.ReportTelemetry(ctx, &pb.ReportTelemetryRequest{WorkerId: "battery", SessionId: registration.SessionId, Profile: profile})
		return err
	}
	requireCode(t, update(pb.PowerParticipation(99), true, 50), codes.InvalidArgument)
	if err = update(pb.PowerParticipation_POWER_PARTICIPATION_RESTRICTED, false, 30); err != nil {
		t.Fatal(err)
	}
	offer := &pb.ClaimRequest{SupportsFencing: true, WorkerId: "battery", SessionId: registration.SessionId, CpuSlots: 1, MemoryMib: 128}
	if r, err := w.Claim(ctx, offer); err != nil || r.GetAssignment() != nil {
		t.Fatal(r, err)
	}
	if err = update(pb.PowerParticipation_POWER_PARTICIPATION_READY, true, 60); err != nil {
		t.Fatal(err)
	}
	r, err := w.Claim(ctx, offer)
	a := r.GetAssignment()
	if err != nil || !a.GetRetryAvailable() {
		t.Fatal(r, err)
	}
	if err = update(pb.PowerParticipation_POWER_PARTICIPATION_DRAINING, false, 24); err != nil {
		t.Fatal(err)
	}
	var workers []execution.Worker
	if err = l.request("GET", "/v1/workers", "", 200, &workers); err != nil || len(workers) != 1 || workers[0].Health != execution.Draining {
		t.Fatal(workers, err)
	}
	if _, err = w.Report(ctx, &pb.ReportRequest{TaskId: a.TaskId, LeaseId: a.LeaseId, AttemptId: a.AttemptId, FencingToken: a.FencingToken, Outcome: &pb.ReportRequest_Failure{Failure: &pb.Failure{Retryable: true, Classification: pb.FailureClass_FAILURE_CLASS_POWER_POLICY}}}); err != nil {
		t.Fatal(err)
	}
	var e eta.Estimate
	if err = l.request("GET", "/v1/jobs/"+job.JobId+"/eta", "", 200, &e); err != nil || e.Recovering != 1 || e.Active != 0 || e.EligibleSlots != 0 {
		t.Fatal(e, err)
	}
}

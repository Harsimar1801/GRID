package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/transport"
	"grid.local/grid/internal/workload/nativejob"
)

func TestNativeTaskLifecycle(t *testing.T) {
	cfg := isolated(t)
	hash := strings.Repeat("a", 64)
	a := &nativejob.Approval{Adapter: nativejob.CPP, Worker: "native-owner", Package: hash, Compiler: runtimeprofile.Clang,
		Image: "sha256:" + hash, Version: "14.0.6", Standard: "c++17", Flags: []string{"-Wall"}, CPU: 50, RAM: 128, BuildSeconds: 20}
	cfg.NativeApproval = a
	cfg.RuntimeProfiles, _ = runtimeprofile.NewRegistry([]runtimeprofile.Profile{{Kind: a.Compiler, ImageID: a.Image}})
	l := start(t, cfg)
	request := fmt.Sprintf(`{"version":1,"category":"c-cpp","runtime":{"adapter":{"name":"grid.cpp","version":1},"project_sha256":%q},"inputs":[{"kind":"project-package","ref":%q}]}`, a.ID(), a.Package)
	if err := l.request("POST", "/v1/workloads/specifications", strings.Replace(request, a.Package, strings.Repeat("b", 64), 1), 403, nil); err != nil {
		t.Fatal(err)
	}
	var job struct {
		ID string `json:"job_id"`
	}
	if err := l.request("POST", "/v1/workloads/specifications", request, 201, &job); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	claim := func(id string) (pb.GridServiceClient, *pb.Assignment) {
		t.Helper()
		conn, err := transport.DialWorker(issue(t, l.cfg, id, true))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		client := pb.NewGridServiceClient(conn)
		reg, err := client.RegisterWorker(ctx, registration(id))
		if err != nil {
			t.Fatal(err)
		}
		host := runtimeTestHost{}.Sample(ctx)
		host.Limits = &pb.ContributionLimits{CpuSlots: 1, MemoryMib: 128, ConcurrentTasks: 1}
		if _, err = client.ReportTelemetry(ctx, &pb.ReportTelemetryRequest{WorkerId: id, SessionId: reg.SessionId, Profile: host}); err != nil {
			t.Fatal(err)
		}
		if _, err = client.ReportRuntimeCapabilities(ctx, &pb.ReportRuntimeCapabilitiesRequest{WorkerId: id, SessionId: reg.SessionId, UsedBytes: 1, LimitBytes: 1, Profiles: []*pb.RuntimeCapability{{Kind: string(a.Compiler), ImageId: a.Image, Version: a.Version, Status: "ready", SizeBytes: 1, ImageArchitecture: host.CpuArchitecture, ReadyApprovalSha256: a.ID(), ProjectBytes: 1024}}}); err != nil {
			t.Fatal(err)
		}
		r, err := client.Claim(ctx, &pb.ClaimRequest{WorkerId: id, SessionId: reg.SessionId, CpuSlots: 1, MemoryMib: 128,
			SupportsFencing: true, PredefinedOperations: true, ProjectSha256: a.ID()})
		if err != nil {
			t.Fatal(err)
		}
		return client, r.GetAssignment()
	}
	if _, task := claim("native-other"); task != nil {
		t.Fatal("unapproved worker claimed task")
	}
	client, task := claim(a.Worker)
	if task == nil || task.Adapter != a.Adapter || task.InputKey != a.Package || string(task.OperationConfig) != string(a.Bytes()) {
		t.Fatal("unexpected native assignment", task)
	}
	report := &pb.ReportRequest{TaskId: task.TaskId, AttemptId: task.AttemptId, LeaseId: task.LeaseId, FencingToken: task.FencingToken,
		Outcome: &pb.ReportRequest_Started{Started: true}}
	if _, err := client.Report(ctx, report); err != nil {
		t.Fatal(err)
	}
	exit := 0
	fixture := []byte("\x7fELFsimulated receipt")
	result := nativejob.Result{Adapter: a.Adapter, Compile: nativejob.StageResult{Exit: &exit, Stdout: []byte{}, Stderr: []byte{}},
		Executable: &nativejob.Artifact{Name: "program.elf", SHA256: fmt.Sprintf("%x", sha256.Sum256(fixture)), Data: fixture}, Artifacts: []nativejob.Artifact{}}
	tampered := result
	tampered.Executable = &nativejob.Artifact{Name: "program.elf", SHA256: result.Executable.SHA256, Data: []byte("\x7fELFwrong")}
	bad, _ := json.Marshal(tampered)
	report.Outcome = &pb.ReportRequest_StructuredResult{StructuredResult: bad}
	_, badErr := client.Report(ctx, report)
	requireCode(t, badErr, codes.InvalidArgument)
	raw, _ := json.Marshal(result)
	report.Outcome = &pb.ReportRequest_StructuredResult{StructuredResult: raw}
	if _, err := client.Report(ctx, report); err != nil {
		t.Fatal(err)
	}
	var slot nativejob.Result
	if err := l.request("GET", "/v1/tasks/"+task.TaskId+"/result", "", 200, &slot); err != nil || slot.Executable == nil || !slot.Executable.Valid() {
		t.Fatal(slot, err)
	}
}

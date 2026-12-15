package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/config"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/pki"
	"grid.local/grid/internal/transport"
)

func registration(id string) *pb.RegisterWorkerRequest {
	return &pb.RegisterWorkerRequest{WorkerId: id, CpuSlots: 1, MemoryMib: 128}
}

func requireCode(t *testing.T, err error, code codes.Code) {
	t.Helper()
	if status.Code(err) != code {
		t.Fatalf("got %s, expected %s", status.Code(err), code)
	}
}

func TestWorkerAuthentication(t *testing.T) {
	l := start(t, isolated(t))
	ctx := t.Context()
	_, err := l.rpc.RegisterWorker(ctx, registration("desk"))
	requireCode(t, err, codes.Unauthenticated)
	bundle := issue(t, l.cfg, "desk", true)
	client := workerClient(t, bundle)
	_, err = client.RegisterWorker(ctx, registration("someone-else"))
	requireCode(t, err, codes.PermissionDenied)
	_, err = client.Submit(ctx, &pb.SubmitRequest{InputKeys: []string{"datasets/a"}})
	requireCode(t, err, codes.Unauthenticated)
	// Signed by the same CA with the same ID, but a different key and fingerprint.
	rogue := workerClient(t, issue(t, l.cfg, "desk", false))
	_, err = rogue.RegisterWorker(ctx, registration("desk"))
	requireCode(t, err, codes.PermissionDenied)
	_, err = client.RegisterWorker(ctx, registration("desk"))
	requireCode(t, err, codes.OK)
	db := credentialStore(t, l.cfg)
	if _, err := db.Pool.Exec(ctx, "UPDATE worker_credentials SET enroll_before=now()-interval '1 minute'"); err != nil {
		t.Fatal(err)
	}
	_, err = workerClient(t, bundle).RegisterWorker(ctx, registration("desk"))
	requireCode(t, err, codes.OK)
	expired := workerClient(t, issue(t, l.cfg, "expired", true))
	if _, err := db.Pool.Exec(ctx, "UPDATE worker_credentials SET enroll_before=now()-interval '1 minute' WHERE worker_id='expired'"); err != nil {
		t.Fatal(err)
	}
	_, err = expired.RegisterWorker(ctx, registration("expired"))
	requireCode(t, err, codes.PermissionDenied)
}

func TestRejectWrongCAAndServerName(t *testing.T) {
	l := start(t, isolated(t))
	other := config.Config{TLSDir: t.TempDir(), RPC: l.cfg.RPC}
	if err := pki.Init(other.TLSDir); err != nil {
		t.Fatal(err)
	}
	conn, err := transport.Dial(other)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	_, err = pb.NewGridServiceClient(conn).Inspect(ctx, &pb.InspectRequest{})
	requireCode(t, err, codes.Unavailable)
	roots, err := pki.Roots(l.cfg.TLSDir)
	if err != nil {
		t.Fatal(err)
	}
	test := &tls.Dialer{Config: &tls.Config{RootCAs: roots, ServerName: "other.grid.invalid", MinVersion: tls.VersionTLS13}}
	wrong, err := test.DialContext(t.Context(), "tcp", l.cfg.RPC)
	if err == nil {
		wrong.Close()
		t.Fatal("accepted wrong SAN")
	}
	var mismatch x509.HostnameError
	if !errors.As(err, &mismatch) {
		t.Fatal("expected hostname verification failure")
	}
}

func pulse(id, session string, seq uint64) *pb.WorkerStreamRequest {
	return &pb.WorkerStreamRequest{WorkerId: id, SessionId: session, Sequence: seq,
		Payload: &pb.WorkerStreamRequest_Heartbeat{Heartbeat: &pb.Heartbeat{}}}
}

func TestStreamValidationAndRevocation(t *testing.T) {
	l := start(t, isolated(t))
	db := credentialStore(t, l.cfg)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	bundle := issue(t, l.cfg, "desk", true)
	client := workerClient(t, bundle)
	reg, err := client.RegisterWorker(ctx, registration("desk"))
	if err != nil {
		t.Fatal(err)
	}
	frames := []struct {
		frame *pb.WorkerStreamRequest
		code  codes.Code
	}{
		{pulse("other", reg.SessionId, 1), codes.PermissionDenied},
		{pulse("desk", reg.SessionId, 2), codes.InvalidArgument},
		{pulse("desk", "bad", 1), codes.InvalidArgument},
		{pulse("desk", "00000000-0000-0000-0000-000000000000", 1), codes.FailedPrecondition},
		{&pb.WorkerStreamRequest{WorkerId: "desk", SessionId: reg.SessionId, Sequence: 1}, codes.InvalidArgument},
	}
	for _, tc := range frames {
		stream, err := client.WorkerStream(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := stream.Send(tc.frame); err != nil {
			t.Fatal(err)
		}
		_, err = stream.Recv()
		requireCode(t, err, tc.code)
	}
	stream, err := client.WorkerStream(ctx)
	if err != nil {
		t.Fatal(err)
	}
	send := func(frame *pb.WorkerStreamRequest, want codes.Code) {
		t.Helper()
		if err := stream.Send(frame); err != nil {
			t.Fatal(err)
		}
		ack, err := stream.Recv()
		requireCode(t, err, want)
		if want == codes.OK && ack.Sequence != frame.Sequence {
			t.Fatal("wrong acknowledgement")
		}
	}
	send(pulse("desk", reg.SessionId, 1), codes.OK)
	profile := &pb.HardwareProfile{OperatingSystem: "linux", CpuArchitecture: "amd64", Limits: &pb.ContributionLimits{CpuSlots: 1, MemoryMib: 128, ConcurrentTasks: 1}}
	frame := pulse("desk", reg.SessionId, 2)
	frame.Payload = &pb.WorkerStreamRequest_Telemetry{Telemetry: profile}
	send(frame, codes.OK)
	var workers []execution.Worker
	if err := l.request("GET", "/v1/workers", "", 200, &workers); err != nil {
		t.Fatal(err)
	}
	if len(workers) != 1 || workers[0].HeartbeatAt == nil || workers[0].TelemetryReceivedAt == nil {
		t.Fatal("missing heartbeat or telemetry")
	}
	if err := db.Revoke(ctx, "desk"); err != nil {
		t.Fatal(err)
	}
	send(pulse("desk", reg.SessionId, 3), codes.PermissionDenied)
	_, err = client.RegisterWorker(ctx, registration("desk"))
	requireCode(t, err, codes.PermissionDenied)
	l.stop()
	l = start(t, l.cfg)
	_, err = workerClient(t, bundle).RegisterWorker(ctx, registration("desk"))
	requireCode(t, err, codes.PermissionDenied)
	replacement := workerClient(t, issue(t, l.cfg, "desk", true))
	_, err = replacement.RegisterWorker(ctx, registration("desk"))
	requireCode(t, err, codes.OK)
	_, err = workerClient(t, bundle).RegisterWorker(ctx, registration("desk"))
	requireCode(t, err, codes.PermissionDenied)
}

func TestReportRequiresLeaseOwner(t *testing.T) {
	l := start(t, isolated(t))
	ctx := t.Context()
	first := workerClient(t, issue(t, l.cfg, "first", true))
	second := workerClient(t, issue(t, l.cfg, "second", true))
	reg, err := first.RegisterWorker(ctx, registration("first"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = second.RegisterWorker(ctx, registration("second")); err != nil {
		t.Fatal(err)
	}
	if _, err = l.rpc.Submit(ctx, &pb.SubmitRequest{InputKeys: []string{"datasets/sample"}}); err != nil {
		t.Fatal(err)
	}
	result, err := first.Claim(ctx, &pb.ClaimRequest{SupportsFencing: true, WorkerId: "first", SessionId: reg.SessionId, CpuSlots: 1, MemoryMib: 128})
	if err != nil || result.Assignment == nil {
		t.Fatal("claim failed", err)
	}
	request := &pb.ReportRequest{TaskId: result.Assignment.TaskId, LeaseId: result.Assignment.LeaseId, AttemptId: result.Assignment.AttemptId, FencingToken: result.Assignment.FencingToken, Outcome: &pb.ReportRequest_Lines{Lines: 5}}
	_, err = first.Report(ctx, &pb.ReportRequest{TaskId: request.TaskId, LeaseId: request.LeaseId, AttemptId: request.AttemptId, FencingToken: request.FencingToken, Outcome: &pb.ReportRequest_Started{Started: true}})
	requireCode(t, err, codes.OK)
	stream, err := second.FetchInput(ctx, &pb.FetchInputRequest{TaskId: request.TaskId, LeaseId: request.LeaseId, AttemptId: request.AttemptId, FencingToken: request.FencingToken})
	if err == nil {
		_, err = stream.Recv()
	}
	requireCode(t, err, codes.FailedPrecondition)
	_, err = second.Report(ctx, request)
	requireCode(t, err, codes.FailedPrecondition)
	_, err = first.Report(ctx, request)
	requireCode(t, err, codes.OK)
}

func TestInputRechecksCancellationAfterRegistrationWait(t *testing.T) {
	l := start(t, isolated(t))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	client := workerClient(t, issue(t, l.cfg, "reader", true))
	reg, err := client.RegisterWorker(ctx, registration("reader"))
	if err != nil {
		t.Fatal(err)
	}
	job, err := l.rpc.Submit(ctx, &pb.SubmitRequest{InputKeys: []string{"datasets/read"}})
	if err != nil {
		t.Fatal(err)
	}
	claim, err := client.Claim(ctx, &pb.ClaimRequest{SupportsFencing: true, WorkerId: "reader", SessionId: reg.SessionId, CpuSlots: 1, MemoryMib: 128})
	if err != nil || claim.GetAssignment() == nil {
		t.Fatal("claim", err)
	}
	a := claim.Assignment
	_, err = client.Report(ctx, &pb.ReportRequest{TaskId: a.TaskId, LeaseId: a.LeaseId, AttemptId: a.AttemptId, FencingToken: a.FencingToken, Outcome: &pb.ReportRequest_Started{Started: true}})
	requireCode(t, err, codes.OK)
	db := credentialStore(t, l.cfg)
	lock, err := db.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(context.Background())
	if _, err = lock.Exec(ctx, "SELECT id FROM workers WHERE id='reader' FOR NO KEY UPDATE"); err != nil {
		t.Fatal(err)
	}
	stream, err := client.FetchInput(ctx, &pb.FetchInputRequest{TaskId: a.TaskId, LeaseId: a.LeaseId, AttemptId: a.AttemptId, FencingToken: a.FencingToken})
	if err != nil {
		t.Fatal(err)
	}
	for {
		var blocked bool
		if err := lock.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_locks WHERE NOT granted AND pg_backend_pid()=ANY(pg_blocking_pids(pid)))`).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err = l.rpc.Cancel(ctx, &pb.CancelRequest{JobId: job.JobId}); err != nil {
		t.Fatal(err)
	}
	if err = lock.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	// No object store is configured. Stale input must be denied before
	// reaching even the object-store availability check.
	_, err = stream.Recv()
	requireCode(t, err, codes.FailedPrecondition)
}

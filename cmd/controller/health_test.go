package main

import (
	"context"
	"testing"
	"time"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/execution"
)

func TestInterruptedStreamDrainAndReconnect(t *testing.T) {
	cfg := isolated(t)
	cfg.Health = execution.HealthPolicy{Interval: time.Second, SuspectAfter: 3, OfflineAfter: 5}
	l := start(t, cfg)
	ctx := t.Context()
	client := workerClient(t, issue(t, l.cfg, "desk", true))
	register := func() string {
		t.Helper()
		reg, err := client.RegisterWorker(ctx, registration("desk"))
		if err != nil || reg.HeartbeatIntervalSeconds != 1 {
			t.Fatal(err)
		}
		return reg.SessionId
	}
	session := register()
	link, disconnect := context.WithCancel(ctx)
	defer disconnect()
	stream, err := client.WorkerStream(link)
	if err != nil {
		t.Fatal(err)
	}
	if err := stream.Send(pulse("desk", session, 1)); err != nil {
		t.Fatal(err)
	}
	if _, err := stream.Recv(); err != nil {
		t.Fatal(err)
	}
	disconnect() // no Unregister on a broken transport
	expect := func(want execution.Health) {
		t.Helper()
		var list []execution.Worker
		if err := l.request("GET", "/v1/workers", "", 200, &list); err != nil || len(list) != 1 || list[0].Health != want {
			t.Fatal(err, list)
		}
	}
	expect(execution.Online)
	db := credentialStore(t, l.cfg)
	if _, err := db.Pool.Exec(ctx, "UPDATE workers SET heartbeat_at=clock_timestamp()-interval '6 seconds' WHERE id='desk'"); err != nil {
		t.Fatal(err)
	}
	expect(execution.Offline)
	register()
	expect(execution.Online)
	path := "/v1/workers/desk/drain"
	if err := l.request("PUT", path, "", 204, nil); err != nil {
		t.Fatal(err)
	}
	expect(execution.Draining)
	session = register()
	expect(execution.Draining)
	if _, err := l.rpc.Submit(ctx, &pb.SubmitRequest{InputKeys: []string{"datasets/input"}}); err != nil {
		t.Fatal(err)
	}
	offer := &pb.ClaimRequest{SupportsFencing: true, WorkerId: "desk", SessionId: session, CpuSlots: 1, MemoryMib: 128}
	if reply, err := client.Claim(ctx, offer); err != nil || reply.GetAssignment() != nil {
		t.Fatal("assigned during drain", err)
	}
	if err := l.request("DELETE", path, "", 204, nil); err != nil {
		t.Fatal(err)
	}
	if reply, err := client.Claim(ctx, offer); err != nil || reply.GetAssignment() == nil {
		t.Fatal("not resumed", err)
	}
	expect(execution.Busy)
	if _, err := client.UnregisterWorker(ctx, &pb.UnregisterWorkerRequest{WorkerId: "desk", SessionId: session}); err != nil {
		t.Fatal(err)
	}
	expect(execution.Offline)
}

package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/transport"
	"grid.local/grid/internal/worker"
)

func runtimeRegistry(t *testing.T, image string) runtimeprofile.Registry {
	t.Helper()
	r, err := runtimeprofile.NewRegistry([]runtimeprofile.Profile{{Kind: runtimeprofile.Python, ImageID: image}})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRuntimeInventoryAuthorization(t *testing.T) {
	cfg := isolated(t)
	image := "sha256:" + strings.Repeat("a", 64)
	cfg.RuntimeProfiles = runtimeRegistry(t, image)
	l := start(t, cfg)
	client := workerClient(t, issue(t, l.cfg, "rt-test", true))
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	request := registration("rt-test")
	reg, err := client.RegisterWorker(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	target := "/v1/workers/rt-test/runtimes"
	var got runtimeprofile.Observation
	if err = l.request("GET", target, "", 200, &got); err != nil || got.Fresh || len(got.Profiles) != 0 {
		t.Fatal(got, err)
	}
	p := &pb.RuntimeCapability{Kind: "python", ImageId: image, Status: "ready", Version: "3.13.2", SizeBytes: 100}
	report := &pb.ReportRuntimeCapabilitiesRequest{WorkerId: "rt-test", SessionId: reg.SessionId, Profiles: []*pb.RuntimeCapability{p}, UsedBytes: 100, LimitBytes: 200}
	_, err = l.rpc.ReportRuntimeCapabilities(ctx, report)
	requireCode(t, err, codes.Unauthenticated)
	report.WorkerId = "someone-else"
	_, err = client.ReportRuntimeCapabilities(ctx, report)
	requireCode(t, err, codes.PermissionDenied)
	report.WorkerId = "rt-test"
	p.ImageId = "sha256:" + strings.Repeat("b", 64)
	_, err = client.ReportRuntimeCapabilities(ctx, report)
	requireCode(t, err, codes.PermissionDenied)
	p.ImageId = image
	report.UsedBytes = 10
	_, err = client.ReportRuntimeCapabilities(ctx, report)
	requireCode(t, err, codes.InvalidArgument)
	report.UsedBytes = 100
	if _, err = client.ReportRuntimeCapabilities(ctx, report); err != nil {
		t.Fatal(err)
	}
	if err = l.request("GET", target, "", 200, &got); err != nil || !got.Fresh || len(got.Profiles) != 1 || got.Profiles[0].Version != "3.13.2" {
		t.Fatal(got, err)
	}
	db := credentialStore(t, cfg)
	if _, err = db.Pool.Exec(ctx, "UPDATE workers SET runtime_observed_at=statement_timestamp()-interval '4 minutes' WHERE id='rt-test'"); err != nil {
		t.Fatal(err)
	}
	if err = l.request("GET", target, "", 200, &got); err != nil || got.Fresh || len(got.Profiles) != 0 {
		t.Fatal(got, err)
	}
	fresh, err := client.RegisterWorker(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.ReportRuntimeCapabilities(ctx, report)
	requireCode(t, err, codes.FailedPrecondition)
	got = runtimeprofile.Observation{}
	if err = l.request("GET", target, "", 200, &got); err != nil || got.Fresh || got.ObservedAt != nil {
		t.Fatal(got, err)
	}
	report.SessionId = fresh.SessionId
	if _, err = client.ReportRuntimeCapabilities(ctx, report); err != nil {
		t.Fatal(err)
	}
	if err = db.Revoke(ctx, request.WorkerId); err != nil {
		t.Fatal(err)
	}
	_, err = client.ReportRuntimeCapabilities(ctx, report)
	requireCode(t, err, codes.PermissionDenied)
	if err = l.request("GET", target, "", 200, &got); err != nil || got.Fresh || len(got.Profiles) != 0 {
		t.Fatal(got, err)
	}
}

func TestRuntimePreparationAndAgentReport(t *testing.T) {
	image := os.Getenv("GRID_TEST_RUNTIME_PYTHON_IMAGE")
	if image == "" {
		t.Skip("set GRID_TEST_RUNTIME_PYTHON_IMAGE to an existing approved Python image ID")
	}
	cfg := isolated(t)
	cfg.RuntimeProfiles = runtimeRegistry(t, image)
	cache, err := sandbox.NewRuntimeCache(t.TempDir(), cfg.RuntimeProfiles, 2<<30)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	t.Cleanup(func() {
		clean, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		if err := cache.Clean(clean, runtimeprofile.Python); err != nil {
			t.Error(err)
		}
	})
	if s := cache.Discover(ctx); len(s.Profiles) != 1 || s.Profiles[0].Status != runtimeprofile.Unprepared {
		t.Fatal(s)
	}
	cap, err := cache.Prepare(ctx, runtimeprofile.Python, image)
	if err != nil || !runtimeprofile.ValidVersion(cap.Version) {
		t.Fatal(cap, err)
	}
	t.Logf("detected Python version %s", cap.Version)
	l := start(t, cfg)
	conn, err := transport.DialWorker(issue(t, l.cfg, "python-test", true))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	session, stop := context.WithCancel(ctx)
	agent := worker.Agent{Connection: conn, Offer: scheduler.Offer{WorkerID: "python-test", CPU: 1, MemoryMiB: 128}, RuntimeInventory: cache.Discover}
	done := make(chan struct{})
	go func() { defer close(done); agent.Run(session) }()
	defer func() { stop(); <-done }()
	for ctx.Err() == nil {
		var inventory runtimeprofile.Observation
		err = l.request("GET", "/v1/workers/python-test/runtimes", "", 200, &inventory)
		if err == nil && inventory.Fresh && len(inventory.Profiles) == 1 {
			if inventory.Profiles[0] != cap || inventory.Used != cap.Size {
				t.Fatal(inventory)
			}
			if err = cache.Clean(ctx, runtimeprofile.Python); err != nil {
				t.Fatal(err)
			}
			if s := cache.Discover(ctx); s.Used != 0 || len(s.Profiles) != 1 || s.Profiles[0].Status != runtimeprofile.Unprepared {
				t.Fatal(s)
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("worker did not report prepared runtime", err)
}

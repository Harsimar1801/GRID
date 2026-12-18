package worker

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/config"
	"grid.local/grid/internal/pki"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/transport"
)

const testToken = "worker-test-token"
const firstSession = "c2e36fba-967c-47e7-9579-a2254a418c00"
const secondSession = "c2e36fba-967c-47e7-9579-a2254a418c01"

type registry struct {
	pb.UnimplementedGridServiceServer
	roundTrips    chan uint32
	heartbeats    chan time.Time
	registrations chan *pb.RegisterWorkerRequest
	departures    chan *pb.UnregisterWorkerRequest
	telemetry     chan *pb.ReportTelemetryRequest
	session       string
	tried         bool
	rejectFirst   bool
	mu            sync.Mutex
}

func (r *registry) RegisterWorker(_ context.Context, req *pb.RegisterWorkerRequest) (*pb.RegisterWorkerResponse, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.registrations <- req
	if r.rejectFirst && !r.tried {
		r.tried = true
		return nil, status.Error(codes.Unavailable, "temporarily unavailable")
	}
	return &pb.RegisterWorkerResponse{SessionId: r.session, HeartbeatIntervalSeconds: 1, ClusterId: "c2e36fba-967c-47e7-9579-a2254a418c02"}, nil
}
func (r *registry) UnregisterWorker(_ context.Context, req *pb.UnregisterWorkerRequest) (*pb.UnregisterWorkerResponse, error) {
	r.departures <- req
	return &pb.UnregisterWorkerResponse{}, nil
}

func (r *registry) ReportTelemetry(_ context.Context, req *pb.ReportTelemetryRequest) (*pb.ReportTelemetryResponse, error) {
	select {
	case r.telemetry <- req:
	default:
	}
	return &pb.ReportTelemetryResponse{}, nil
}

type mockHardware struct{}

func (mockHardware) Sample(context.Context) *pb.HardwareProfile {
	level := uint32(0)
	return &pb.HardwareProfile{OperatingSystem: "test", CpuArchitecture: "amd64", BatteryPercent: &level}
}

func (r *registry) WorkerStream(stream grpc.BidiStreamingServer[pb.WorkerStreamRequest, pb.WorkerStreamResponse]) error {
	for {
		frame, err := stream.Recv()
		if err != nil {
			return err
		}
		if frame.GetHeartbeat() != nil {
			if r.roundTrips != nil {
				time.Sleep(35 * time.Millisecond)
				select {
				case r.roundTrips <- frame.GetHeartbeat().RoundTripMicros:
				default:
				}
			}
			select {
			case r.heartbeats <- time.Now():
			default:
			}
		}
		if profile := frame.GetTelemetry(); profile != nil {
			_, _ = r.ReportTelemetry(stream.Context(), &pb.ReportTelemetryRequest{WorkerId: frame.WorkerId, SessionId: frame.SessionId, Profile: profile})
		}
		if err := stream.Send(&pb.WorkerStreamResponse{Sequence: frame.Sequence}); err != nil {
			return err
		}
	}
}

func serve(t *testing.T, dir, address, session string, rejectFirst bool) (string, *registry, func()) {
	t.Helper()
	return serveRegistry(t, dir, address, session, rejectFirst, nil)
}

func serveRegistry(t *testing.T, dir, address, session string, rejectFirst bool, samples chan uint32) (string, *registry, func()) {
	t.Helper()
	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	server, err := transport.Server(config.Config{TLSDir: dir, Token: testToken})
	if err != nil {
		t.Fatal(err)
	}
	r := &registry{roundTrips: samples, heartbeats: make(chan time.Time, 8), registrations: make(chan *pb.RegisterWorkerRequest, 8), departures: make(chan *pb.UnregisterWorkerRequest, 8), telemetry: make(chan *pb.ReportTelemetryRequest, 8), session: session, rejectFirst: rejectFirst}
	pb.RegisterGridServiceServer(server, r)
	go server.Serve(listener)
	t.Cleanup(server.Stop)
	return listener.Addr().String(), r, server.Stop
}

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(12 * time.Second):
		t.Fatal("timed out waiting for event")
	}
	panic("unreachable")
}

func awaitState(t *testing.T, a *Agent, want State) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if a.State() == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("state %s, wanted %s", a.State(), want)
}

func TestRegistrationReconnectAndShutdown(t *testing.T) {
	dir := t.TempDir()
	if err := pki.Init(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := pki.Issue(dir, dir+"/desk", "desk"); err != nil {
		t.Fatal(err)
	}
	address, first, shutdown := serve(t, dir, "127.0.0.1:0", firstSession, true)
	conn, err := transport.DialWorker(config.Config{RPC: address, TLSDir: dir + "/desk"})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	a := Agent{Connection: conn, Offer: scheduler.Offer{WorkerID: "desk", CPU: 4, MemoryMiB: 256}, MaxConcurrentTasks: 3, Hardware: mockHardware{}, TelemetryInterval: 20 * time.Millisecond}
	go func() { a.Run(ctx); close(done) }()
	for range 2 {
		req := receive(t, first.registrations)
		if req.WorkerId != "desk" || req.CpuSlots != 1 || req.MemoryMib != 256 {
			t.Fatal(req)
		}
	}
	awaitState(t, &a, Registered)
	for range 2 {
		sample := receive(t, first.telemetry)
		if sample.SessionId != firstSession || sample.Profile.GetLimits().GetCpuSlots() != 4 ||
			sample.Profile.GetLimits().GetConcurrentTasks() != 3 || sample.Profile.BatteryPercent == nil ||
			sample.Profile.CpuUtilizationPercent != nil {
			t.Fatal(sample)
		}
	}
	shutdown()
	awaitState(t, &a, Reconnecting)
	_, second, _ := serve(t, dir, address, secondSession, false)
	req := receive(t, second.registrations)
	if req.WorkerId != "desk" {
		t.Fatal(req)
	}
	awaitState(t, &a, Registered)
	if sample := receive(t, second.telemetry); sample.SessionId != secondSession {
		t.Fatal(sample)
	}
	cancel()
	left := receive(t, second.departures)
	if left.WorkerId != "desk" || left.SessionId != secondSession {
		t.Fatal(left)
	}
	receive(t, done)
	awaitState(t, &a, Stopped)
}

func TestShutdownWhileConnecting(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	dir := t.TempDir()
	if err := pki.Init(dir); err != nil {
		t.Fatal(err)
	}
	conn, err := transport.Dial(config.Config{RPC: listener.Addr().String(), Token: testToken, TLSDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	agent := Agent{Connection: conn}
	go func() { agent.Run(ctx); close(done) }()
	accepted := make(chan net.Conn, 1)
	go func() { c, _ := listener.Accept(); accepted <- c }()
	peer := receive(t, accepted)
	if peer == nil {
		t.Fatal("connection was not attempted")
	}
	defer peer.Close()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cancelled connection attempt did not stop promptly")
	}
}

func TestBackoffJitter(t *testing.T) {
	for _, ceiling := range []time.Duration{initialBackoff, time.Second, maximumBackoff} {
		for range 50 {
			if delay := jitter(ceiling); delay < ceiling/2 || delay >= ceiling {
				t.Fatal(delay, ceiling)
			}
		}
	}
}

func TestPersistentIdentity(t *testing.T) {
	dir := t.TempDir()
	type result struct {
		id  string
		err error
	}
	results := make(chan result, 8)
	for range cap(results) {
		go func() { id, err := Identity(dir); results <- result{id, err} }()
	}
	var id string
	for range cap(results) {
		got := receive(t, results)
		if got.err != nil {
			t.Fatal(got.err)
		}
		if id != "" && got.id != id {
			t.Fatal("identity changed")
		}
		id = got.id
	}
	other, err := Identity(t.TempDir())
	if err != nil || other == id {
		t.Fatal(other, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "worker-id"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Identity(dir); err == nil {
		t.Fatal("corrupt identity accepted")
	}
}

func TestAcknowledgementLatency(t *testing.T) {
	dir := t.TempDir()
	if err := pki.Init(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := pki.Issue(dir, dir+"/desk", "desk"); err != nil {
		t.Fatal(err)
	}
	addr, r, _ := serveRegistry(t, dir, "127.0.0.1:0", firstSession, false, make(chan uint32, 8))
	conn, err := transport.DialWorker(config.Config{RPC: addr, TLSDir: dir + "/desk"})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	a := Agent{Connection: conn, Offer: scheduler.Offer{WorkerID: "desk", CPU: 1, MemoryMiB: 128}, MaxConcurrentTasks: 1}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); a.Run(ctx) }()
	defer func() { cancel(); <-done }()
	if receive(t, r.roundTrips) != 0 {
		t.Fatal("invented latency")
	}
	if micros := receive(t, r.roundTrips); micros < 30000 || micros > 5000000 {
		t.Fatal(micros)
	}
}

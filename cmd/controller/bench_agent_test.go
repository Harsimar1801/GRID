package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/protobuf/proto"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/config"
	"grid.local/grid/internal/pki"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/worker"
	"grid.local/grid/internal/workload"
)

// The interruption affects only this test client's own loopback connection.
// gRPC must establish a new authenticated transport after the outage.
type benchLink struct {
	mu      sync.Mutex
	socket  net.Conn
	offline bool
}

func (l *benchLink) dial(ctx context.Context, address string) (net.Conn, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.offline {
		return nil, errors.New("benchmark link is down")
	}
	c, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err == nil {
		l.socket = c
	}
	return c, err
}
func (l *benchLink) interrupt(off bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.offline = off
	if off {
		if l.socket == nil {
			return errors.New("no live benchmark socket")
		}
		return l.socket.Close()
	}
	return nil
}

type benchNode struct {
	benchProfile
	link                      benchLink
	low                       atomic.Bool
	gateAt                    int64
	hit                       chan string
	release                   chan struct{}
	stop                      context.CancelFunc
	done                      chan struct{}
	registered                atomic.Int32
	claims, checkpointCalls   atomic.Int64
	claimTime, checkpointTime atomic.Int64
}

// These are injected scheduler inputs, never used for the report's host samples.
func (n *benchNode) Sample(context.Context) *pb.HardwareProfile {
	p := &pb.HardwareProfile{OperatingSystem: "benchmark", CpuArchitecture: "simulated", LogicalCores: proto.Uint32(2), RamAvailableBytes: proto.Uint64(uint64(n.memory) << 20)}
	if n.benchmark > 0 {
		p.Sha256V1BytesPerSecond = proto.Uint64(n.benchmark)
	}
	if n.low.Load() {
		p.BatteryPercent = proto.Uint32(18)
		p.Charging = proto.Bool(false)
	} else {
		p.BatteryPercent = proto.Uint32(80)
		p.Charging = proto.Bool(true)
	}
	return p
}
func (n *benchNode) measure(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, next grpc.UnaryInvoker, opts ...grpc.CallOption) error {
	call, stop := context.WithTimeout(ctx, config.RPCTimeout)
	start := time.Now()
	err := next(call, method, req, reply, cc, opts...)
	elapsed := time.Since(start)
	stop()
	switch r := req.(type) {
	case *pb.ClaimRequest:
		if err == nil && reply.(*pb.ClaimResponse).GetAssignment() != nil {
			n.claims.Add(1)
			n.claimTime.Add(int64(elapsed))
		}
	case *pb.ReportRequest:
		// Every checkpoint case has two batches per partition. Ordinal two
		// commits the result and must not count as intermediate publication.
		if err == nil && r.GetBatch().GetOrdinal() == 1 {
			ordinal := n.checkpointCalls.Add(1)
			n.checkpointTime.Add(int64(elapsed))
			if ordinal == n.gateAt {
				n.hit <- r.TaskId
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-n.release:
				}
			}
		}
	}
	return err
}

type benchExecutor struct {
	*sandbox.Docker
	delay time.Duration
}

func (e benchExecutor) Execute(ctx context.Context, p workload.Partition, stage sandbox.Stage) (workload.Result, error) {
	if e.delay != 0 {
		select {
		case <-ctx.Done():
			return workload.Result{}, ctx.Err()
		case <-time.After(e.delay):
		}
	}
	return e.Docker.Execute(ctx, p, stage)
}

func (n *benchNode) launch(t *testing.T, ctx context.Context) {
	t.Helper()
	roots, err := pki.Roots(n.cfg.TLSDir)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := pki.Pair(n.cfg.TLSDir, "worker")
	if err != nil {
		t.Fatal(err)
	}
	security := &tls.Config{RootCAs: roots, Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13}
	conn, err := grpc.NewClient(n.cfg.RPC, grpc.WithTransportCredentials(credentials.NewTLS(security)), grpc.WithContextDialer(n.link.dial), grpc.WithUnaryInterceptor(n.measure))
	if err != nil {
		t.Fatal(err)
	}
	run, cancel := context.WithCancel(ctx)
	n.stop = cancel
	done := make(chan struct{})
	n.done = done
	a := &worker.Agent{
		Connection: conn, Hardware: n, TelemetryInterval: time.Second,
		MaxConcurrentTasks: 1, ExecutionTimeout: 45 * time.Second,
		Executor:     benchExecutor{n.engine, n.delay},
		Offer:        scheduler.Offer{WorkerID: n.id, CPU: 1, MemoryMiB: n.memory},
		OnRegistered: func() { n.registered.Add(1) },
	}
	a.Power.DrainPercent = 25
	go func() { defer close(done); defer conn.Close(); a.Run(run) }()
}
func (n *benchNode) shutdown(t *testing.T) {
	t.Helper()
	if n.stop == nil {
		return
	}
	n.stop()
	select {
	case <-n.done:
	case <-time.After(20 * time.Second):
		t.Fatal("agent failed to stop", n.id)
	}
	n.stop = nil
}

type benchProfile struct {
	id        string
	cfg       config.Config
	engine    *sandbox.Docker
	memory    uint32
	benchmark uint64
	delay     time.Duration
}

func benchNodes(t *testing.T, l live, index int, engines []*sandbox.Docker, heterogeneous bool) []benchProfile {
	var nodes []benchProfile
	for i, d := range engines {
		id := fmt.Sprintf("bench-%03d-%d", index, i+1)
		n := benchProfile{id: id, cfg: issue(t, l.cfg, id, true), memory: 128, engine: d}
		if heterogeneous {
			n.memory = uint32(128 << i)
			n.benchmark = uint64(600>>i) << 20
			n.delay = time.Duration(i) * 200 * time.Millisecond
		}
		nodes = append(nodes, n)
	}
	return nodes
}

package worker

import (
	"context"
	"testing"
	"time"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/config"
	"grid.local/grid/internal/pki"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/transport"
)

type slowHardware struct{}

func (slowHardware) Sample(ctx context.Context) *pb.HardwareProfile {
	<-ctx.Done()
	return &pb.HardwareProfile{}
}

func TestHeartbeatsDuringBlockedSampling(t *testing.T) {
	dir := t.TempDir()
	if err := pki.Init(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := pki.Issue(dir, dir+"/desk", "desk"); err != nil {
		t.Fatal(err)
	}
	addr, server, _ := serve(t, dir, "127.0.0.1:0", firstSession, false)
	conn, err := transport.DialWorker(config.Config{RPC: addr, TLSDir: dir + "/desk"})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	a := Agent{Connection: conn, Offer: scheduler.Offer{WorkerID: "desk", CPU: 1, MemoryMiB: 128}, Hardware: slowHardware{}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { a.Run(ctx); close(done) }()
	first := receive(t, server.heartbeats)
	second := receive(t, server.heartbeats)
	if elapsed := second.Sub(first); elapsed < 500*time.Millisecond || elapsed > 4*time.Second {
		t.Fatal(elapsed)
	}
	cancel()
	receive(t, done)
}

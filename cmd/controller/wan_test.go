package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/pki"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/storage"
	"grid.local/grid/internal/worker"
	"grid.local/grid/internal/workload"
)

// A synthetic executor cuts only the test worker's socket after staging
// its first complete chunk. The controller, mTLS, agent and stores are real.
type wanSink struct {
	link     *benchLink
	expected []byte
	staged   bytes.Buffer
}

func (w *wanSink) Write(b []byte) (int, error) {
	if w.staged.Len() == 0 {
		if err := w.link.interrupt(true); err != nil {
			return 0, err
		}
		time.Sleep(220 * time.Millisecond)
		if err := w.link.interrupt(false); err != nil {
			return 0, err
		}
	}
	return w.staged.Write(b)
}

func (w *wanSink) Execute(_ context.Context, _ workload.Partition, stage sandbox.Stage) (workload.Result, error) {
	if err := stage(w); err != nil {
		return workload.Result{}, err
	}
	if !bytes.Equal(w.staged.Bytes(), w.expected) {
		return workload.Result{}, errors.New("input changed on resume")
	}
	return workload.Result{Value: int64(bytes.Count(w.expected, []byte("\n")))}, nil
}

type observedStream struct {
	grpc.ClientStream
	resumed *atomic.Bool
}

func (s observedStream) SendMsg(m any) error {
	if r, ok := m.(*pb.FetchInputRequest); ok && r.GetOffset() > 0 {
		s.resumed.Store(true)
	}
	return s.ClientStream.SendMsg(m)
}

func TestWANInterruptedTransfer(t *testing.T) {
	cfg := storageConfig(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	l := start(t, cfg)
	objects, err := storage.Connect(cfg.Objects)
	if err != nil {
		t.Fatal(err)
	}
	input := bytes.Repeat([]byte("immutable WAN test\n"), 100000)
	key := "datasets/wan-" + uuid.NewString()
	if err := objects.Put(ctx, key, bytes.NewReader(input), int64(len(input))); err != nil {
		t.Fatal(err)
	}
	defer objects.Delete(t.Context(), key)
	job, err := l.rpc.Submit(ctx, &pb.SubmitRequest{InputKeys: []string{key}, MaxAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	n := benchNode{}
	bundle := issue(t, l.cfg, "wan", true)
	roots, err := pki.Roots(bundle.TLSDir)
	if err != nil {
		t.Fatal(err)
	}
	pair, err := pki.Pair(bundle.TLSDir, "worker")
	if err != nil {
		t.Fatal(err)
	}
	var resumed atomic.Bool
	intercept := func(ctx context.Context, d *grpc.StreamDesc, cc *grpc.ClientConn, method string, next grpc.Streamer, opts ...grpc.CallOption) (grpc.ClientStream, error) {
		stream, err := next(ctx, d, cc, method, opts...)
		if err != nil {
			return nil, err
		}
		return observedStream{stream, &resumed}, nil
	}
	conn, err := grpc.NewClient(bundle.RPC, grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{RootCAs: roots, Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13})), grpc.WithContextDialer(n.link.dial), grpc.WithUnaryInterceptor(n.measure), grpc.WithStreamInterceptor(intercept))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	a := worker.Agent{Connection: conn, Offer: scheduler.Offer{WorkerID: "wan", CPU: 1, MemoryMiB: 128}, MaxConcurrentTasks: 1, ExecutionTimeout: 18 * time.Second,
		Executor: &wanSink{link: &n.link, expected: input}, OnRegistered: func() { n.registered.Add(1) }}
	done := make(chan struct{})
	go func() { defer close(done); a.Run(ctx) }()
	defer func() { cancel(); <-done }()
	for {
		result, e := l.rpc.Inspect(ctx, &pb.InspectRequest{JobId: job.JobId})
		if e != nil {
			t.Fatal(e)
		}
		if result.State == "failed" {
			t.Fatal("lost attempt")
		}
		if result.State == "succeeded" {
			if !resumed.Load() || result.Lines != 100000 || n.registered.Load() != 1 || n.claims.Load() != 1 {
				t.Fatal(result.Lines, resumed.Load(), n.registered.Load(), n.claims.Load())
			}
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
}

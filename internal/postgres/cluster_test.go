package postgres

import (
	"context"
	"io"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/config"
	"grid.local/grid/internal/controller"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/notify"
	"grid.local/grid/internal/pki"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/storage"
	"grid.local/grid/internal/transport"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/dataset"
)

// Hold the first reader until a second slot has claimed the other partition.
// A single serial agent could otherwise finish both before its peer polls.
type pairedSource struct {
	storage.Objects
	arrived atomic.Int32
	ready   chan struct{}
}

func (s *pairedSource) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	if s.arrived.Add(1) == 2 {
		close(s.ready)
	}
	select {
	case <-s.ready:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return s.Objects.Open(ctx, key)
}

// TestCluster is an explicit opt-in to run two short-lived test agents against
// a fresh schema and write two tiny demo objects to the configured bucket.
func TestCluster(t *testing.T) {
	if os.Getenv("GRID_TEST_CLUSTER") != "true" {
		t.Skip("set GRID_TEST_CLUSTER=true to run local agents")
	}
	s := database(t)
	t.Chdir("../..")
	t.Setenv("GRID_TLS_DIR", t.TempDir())
	t.Setenv("GRID_TOKEN", "")
	if err := pki.Init(os.Getenv("GRID_TLS_DIR")); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load("demo")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	src, err := storage.Connect(c.Objects)
	if err != nil {
		t.Fatal(err)
	}
	if err := src.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	keys := []string{}
	for _, body := range []string{"one\ntwo\n", "three\nfour\nfive"} {
		key := "datasets/test-" + uuid.NewString()
		if err := src.Put(ctx, key, strings.NewReader(body), int64(len(body))); err != nil {
			t.Fatal(err)
		}
		keys = append(keys, key)
	}
	cache := notify.Connect(os.Getenv("GRID_REDIS_ADDR"))
	if cache != nil {
		defer cache.Close()
		if err := cache.Ping(ctx).Err(); err != nil {
			t.Fatal(err)
		}
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c.RPC = listener.Addr().String()
	server, err := transport.Server(c)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Stop()
	adapter := dataset.Lines{}
	pb.RegisterGridServiceServer(server, &controller.Server{Jobs: s, Adapter: adapter, Scheduler: scheduler.Scheduler{Queue: s, LeaseSeconds: 15}, Wake: func() { notify.Publish(ctx, cache) }})
	go server.Serve(listener)
	bad := c
	bad.Token += "x"
	wrong, err := transport.Dial(bad)
	if err != nil {
		t.Fatal(err)
	}
	defer wrong.Close()
	if _, err := pb.NewGridServiceClient(wrong).Submit(ctx, &pb.SubmitRequest{InputKeys: keys}); status.Code(err) != codes.Unauthenticated {
		t.Fatal("expected authentication failure", err)
	}
	conn, err := transport.Dial(c)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	client := pb.NewGridServiceClient(conn)
	if _, err := client.Submit(ctx, &pb.SubmitRequest{InputKeys: []string{"datasets/../bad"}}); status.Code(err) != codes.InvalidArgument {
		t.Fatal(err)
	}
	agents, stop := context.WithCancel(ctx)
	done := make(chan struct{}, 2)
	started := 0
	defer func() {
		stop()
		for range started {
			<-done
		}
	}()
	inputs := &pairedSource{Objects: src, ready: make(chan struct{})}
	wakes := notify.Subscribe(agents, cache)
	for _, name := range []string{"one", "two"} {
		cfg := c
		cfg.TLSDir = t.TempDir() + "/worker"
		fp, err := pki.Issue(c.TLSDir, cfg.TLSDir, name)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Approve(ctx, name, fp); err != nil {
			t.Fatal(err)
		}
		channel, err := transport.DialWorker(cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { channel.Close() })
		started++
		go func() {
			defer func() { done <- struct{}{} }()
			if err := processTestPartition(agents, pb.NewGridServiceClient(channel), name, adapter, inputs, wakes); err != nil {
				t.Error(err)
			}
		}()
	}
	job, err := client.Submit(ctx, &pb.SubmitRequest{InputKeys: keys})
	if err != nil {
		t.Fatal(err)
	}
	for {
		j, err := client.Inspect(ctx, &pb.InspectRequest{JobId: job.JobId})
		if err != nil {
			t.Fatal(err)
		}
		if j.State == string(execution.Failed) {
			t.Fatal(j)
		}
		if j.State == string(execution.Succeeded) {
			if j.Lines != 5 || j.Completed != 2 || j.Partitions != 2 || inputs.arrived.Load() != 2 {
				t.Fatal(j)
			}
			t.Log(j)
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// Exercise the existing protocol and adapter without enabling dataset
// execution in the production background agent.
func processTestPartition(ctx context.Context, client pb.GridServiceClient, name string, adapter workload.Adapter, source workload.Source, wakes <-chan *redis.Message) error {
	reg, err := client.RegisterWorker(ctx, &pb.RegisterWorkerRequest{WorkerId: name, CpuSlots: 1, MemoryMib: 128})
	if err != nil {
		return err
	}
	defer func() {
		leave, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, _ = client.UnregisterWorker(leave, &pb.UnregisterWorkerRequest{WorkerId: name, SessionId: reg.SessionId})
	}()
	for {
		reply, err := client.Claim(ctx, &pb.ClaimRequest{SupportsFencing: true, WorkerId: name, SessionId: reg.SessionId, CpuSlots: 1, MemoryMib: 128})
		if err != nil {
			return err
		}
		if task := reply.GetAssignment(); task != nil {
			if _, err := client.Report(ctx, &pb.ReportRequest{TaskId: task.TaskId, LeaseId: task.LeaseId, AttemptId: task.AttemptId, FencingToken: task.FencingToken, Outcome: &pb.ReportRequest_Started{Started: true}}); err != nil {
				return err
			}
			result, err := adapter.Execute(ctx, source, workload.Partition{Adapter: task.Adapter, Input: task.InputKey})
			if err != nil {
				return err
			}
			_, err = client.Report(ctx, &pb.ReportRequest{TaskId: task.TaskId, LeaseId: task.LeaseId, AttemptId: task.AttemptId, FencingToken: task.FencingToken, Outcome: &pb.ReportRequest_Lines{Lines: result.Value}})
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		case <-wakes:
		}
	}
}

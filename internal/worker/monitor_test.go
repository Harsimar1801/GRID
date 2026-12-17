package worker

import (
	"context"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/monitor"
	"sync"
	"testing"
	"time"
)

type observerClient struct {
	pb.GridServiceClient
	calls   []*pb.ReportRequest
	blocked chan struct{}
}

func (c *observerClient) Report(ctx context.Context, r *pb.ReportRequest, _ ...grpc.CallOption) (*pb.ReportResponse, error) {
	c.calls = append(c.calls, proto.Clone(r).(*pb.ReportRequest))
	if c.blocked != nil {
		close(c.blocked)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if len(c.calls) == 1 {
		return nil, status.Error(codes.Unavailable, "lost ack")
	}
	return &pb.ReportResponse{}, nil
}

func TestMonitorReconnectAndRedaction(t *testing.T) {
	c := &observerClient{}
	ctx, finish := observeAttempt(t.Context(), c, &pb.Assignment{TaskId: "task", AttemptId: "attempt", LeaseId: "lease", FencingToken: 2}, []string{"--flag=example"})
	monitor.Emit(ctx, monitor.Sample{Kind: "stdout", Stage: "run", Text: "example"})
	finish()
	if len(c.calls) != 2 || !proto.Equal(c.calls[0], c.calls[1]) {
		t.Fatal("retry changed")
	}
	r := c.calls[1]
	u := r.GetExecutionUpdate()
	if r.TaskId != "task" || r.AttemptId != "attempt" || r.FencingToken != 2 || u.Sequence != 1 || len(u.Samples) != 2 || u.Samples[1].Text != "[redacted]" {
		t.Fatal("incorrect proof or redaction")
	}
}

func TestMonitorBlockedConsumerAndCancellation(t *testing.T) {
	c := &observerClient{blocked: make(chan struct{})}
	parent, cancel := context.WithCancel(t.Context())
	defer cancel()
	ctx, finish := observeAttempt(parent, c, &pb.Assignment{}, nil)
	<-c.blocked
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 256 {
				monitor.Status(ctx, "run", "running")
			}
		})
	}
	wg.Wait()
	cancel()
	closed := make(chan struct{})
	go func() { finish(); finish(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("blocked shutdown")
	}
	if len(c.calls) != 1 {
		t.Fatal("delivery continued after cancellation")
	}
}

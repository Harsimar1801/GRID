package worker

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/predefined"
)

type checkpointStream struct {
	grpc.ServerStreamingClient[pb.FetchInputResponse]
	input string
}

func (s *checkpointStream) Recv() (*pb.FetchInputResponse, error) {
	if len(s.input) == 0 {
		return nil, io.EOF
	}
	n := min(3, len(s.input))
	data := []byte(s.input[:n])
	s.input = s.input[n:]
	return &pb.FetchInputResponse{Data: data}, nil
}

type checkpointClient struct {
	pb.GridServiceClient
	input   string
	reports []uint32
	lostAck bool
}

func (c *checkpointClient) FetchInput(context.Context, *pb.FetchInputRequest, ...grpc.CallOption) (grpc.ServerStreamingClient[pb.FetchInputResponse], error) {
	return &checkpointStream{input: c.input}, nil
}

func (c *checkpointClient) Report(_ context.Context, r *pb.ReportRequest, _ ...grpc.CallOption) (*pb.ReportResponse, error) {
	c.reports = append(c.reports, r.GetBatch().GetOrdinal())
	if c.lostAck {
		return nil, status.Error(codes.Unavailable, "lost acknowledgement")
	}
	return &pb.ReportResponse{}, nil
}

type batchExecutor struct {
	staged []string
	failAt int
}

func (e *batchExecutor) Execute(ctx context.Context, _ workload.Partition, stage sandbox.Stage) (workload.Result, error) {
	var buf bytes.Buffer
	if err := stage(&buf); err != nil {
		return workload.Result{}, err
	}
	e.staged = append(e.staged, buf.String())
	if len(e.staged) == e.failAt {
		return workload.Result{}, sandbox.ErrLaunch
	}
	raw, err := predefined.Run(ctx, predefined.Config{Kind: "csv.select", Fields: []string{"v"}}, &buf)
	return workload.Result{Structured: raw}, err
}

func TestWorkerCheckpointFaults(t *testing.T) {
	const header = "v\n"
	const first = "\"a\nb\"\n"
	const input = header + first + "é\nz"
	for _, tc := range []struct {
		name      string
		source    string
		completed uint32
		failAt    int
		lostAck   bool
		want      []string
		reports   []uint32
		failure   error
	}{
		{"truncated", input[:len(input)-1], 1, 0, false, nil, nil, io.ErrUnexpectedEOF},
		{"creation", input, 0, 2, false, []string{header + first, header + "é\n"}, []uint32{1}, sandbox.ErrLaunch},
		{"lost_ack", input, 0, 0, true, []string{header + first}, []uint32{1}, status.Error(codes.Unavailable, "lost acknowledgement")},
		{"resume", input, 1, 0, false, []string{header + "é\n", header + "z"}, []uint32{2}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &checkpointClient{input: tc.source, lostAck: tc.lostAck}
			executor := &batchExecutor{failAt: tc.failAt}
			a := &Agent{Executor: executor}
			task := &pb.Assignment{BatchPlan: &pb.BatchPlan{Version: checkpoint.Version, HeaderBytes: int64(len(header)), Ends: []int64{int64(len(header + first)), int64(len(input) - 1), int64(len(input))}, CompletedBatches: tc.completed}}
			result, err := a.executeBatches(t.Context(), client, task, workload.Partition{Adapter: predefined.Name}, slog.Default())
			if !errors.Is(err, tc.failure) || !slices.Equal(executor.staged, tc.want) || !slices.Equal(client.reports, tc.reports) {
				t.Fatal(err, executor.staged, client.reports)
			}
			if (len(result.Structured) > 0) != (err == nil) {
				t.Fatal("unexpected final output")
			}
		})
	}
}

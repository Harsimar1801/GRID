package controller

import (
	"context"
	"io"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/transport"
)

type workerStream = grpc.BidiStreamingServer[pb.WorkerStreamRequest, pb.WorkerStreamResponse]

// One in-flight frame at a time. Returning closes the transport and releases
// a blocked Recv or Send when the peer stalls or the controller drains.
func (s *Server) WorkerStream(stream workerStream) error {
	ctx, cancel := context.WithCancel(stream.Context())
	defer cancel()
	identity, ok := transport.Worker(ctx)
	if !ok {
		return status.Error(codes.Unauthenticated, "worker certificate required")
	}
	for expected := uint64(1); ; expected++ {
		done := make(chan error, 1)
		go func(seq uint64) { done <- s.frame(ctx, stream, identity, seq) }(expected)
		timer := time.NewTimer(max(40*time.Second, 2*s.HeartbeatInterval+5*time.Second))
		select {
		case <-s.Draining:
			timer.Stop()
			return status.Error(codes.Unavailable, "controller draining")
		case <-ctx.Done():
			timer.Stop()
			return status.FromContextError(ctx.Err()).Err()
		case <-timer.C:
			return status.Error(codes.DeadlineExceeded, "worker stream idle")
		case err := <-done:
			timer.Stop()
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
		}
	}
}

func (s *Server) frame(parent context.Context, stream workerStream, identity transport.Identity, seq uint64) error {
	req, err := stream.Recv()
	if err != nil {
		return err
	}
	if req.WorkerId != identity.ID || !time.Now().Before(identity.Expires) {
		return status.Error(codes.PermissionDenied, "invalid worker identity")
	}
	if !validID(req.SessionId) || req.Sequence != seq {
		return status.Error(codes.InvalidArgument, "invalid session or sequence")
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	switch payload := req.Payload.(type) {
	case *pb.WorkerStreamRequest_Heartbeat:
		if payload.Heartbeat == nil {
			return status.Error(codes.InvalidArgument, "missing heartbeat")
		}
		if err := s.Jobs.HeartbeatSample(ctx, req.WorkerId, req.SessionId, payload.Heartbeat.RoundTripMicros); err != nil {
			return failure(err)
		}
	case *pb.WorkerStreamRequest_Telemetry:
		_, err := s.ReportTelemetry(ctx, &pb.ReportTelemetryRequest{WorkerId: req.WorkerId, SessionId: req.SessionId, Profile: payload.Telemetry})
		if err != nil {
			return err
		}
	default:
		return status.Error(codes.InvalidArgument, "missing stream payload")
	}
	return stream.Send(&pb.WorkerStreamResponse{Sequence: seq})
}

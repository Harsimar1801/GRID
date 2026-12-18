package controller

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/ingest"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/workload/dataset"
	"grid.local/grid/internal/workload/videojob"
)

func (s *Server) FetchInput(r *pb.FetchInputRequest, stream grpc.ServerStreamingServer[pb.FetchInputResponse]) error {
	if !validID(r.TaskId) || !validID(r.LeaseId) || !validID(r.AttemptId) || r.FencingToken == 0 || r.FencingToken > 10 {
		return status.Error(codes.InvalidArgument, "invalid attempt proof")
	}
	ctx, cancel := context.WithTimeout(stream.Context(), time.Hour)
	defer cancel()
	input, err := s.Jobs.ActiveInput(ctx, r.TaskId, r.LeaseId, r.AttemptId, r.FencingToken)
	if err != nil {
		return failure(err)
	}
	if s.Datasets == nil {
		return status.Error(codes.Unavailable, "configure controller object storage")
	}
	unavailable := status.Error(codes.Unavailable, "input unavailable")
	if r.GetOffset() > dataset.MaxBytes {
		return status.Error(codes.InvalidArgument, "invalid input offset")
	}
	start := time.Now()
	total := 0
	digest := sha256.New()
	writer := inputWriter(func(data []byte) (int, error) {
		written := 0
		for len(data) > 0 {
			n := min(len(data), 64<<10)
			if total+n > dataset.MaxBytes {
				return written, status.Error(codes.ResourceExhausted, "input exceeds partition limit")
			}
			// Restage and hash the entire authorized object, including the skipped
			// prefix. Only the suffix crosses the worker link.
			if r.Offset != nil {
				digest.Write(data[:n])
				skip := min(n, max(0, int(r.GetOffset())-total))
				total += skip
				written += skip
				data = data[skip:]
				n -= skip
				if n == 0 {
					continue
				}
			}
			if _, err := s.Jobs.ActiveInput(ctx, r.TaskId, r.LeaseId, r.AttemptId, r.FencingToken); err != nil {
				return written, failure(err)
			}
			msg := &pb.FetchInputResponse{Data: bytes.Clone(data[:n])}
			if r.Offset != nil {
				offset := uint64(total)
				msg.Offset = &offset
			}
			if err := sendInputChunk(ctx, s.Draining, stream, msg, 15*time.Second); err != nil {
				return written, err
			}
			total += n
			written += n
			data = data[n:]
		}
		return written, nil
	})
	if input.Adapter == videojob.Name {
		p := s.grants(ctx).VideoApproval
		if !p.Valid() || !approvedVideoWorker(ctx, p) || input.Approval != p.ID() || input.Key != p.Input {
			return status.Error(codes.PermissionDenied, "video outside approval")
		}
		if s.staging.Add(1) > 8 {
			s.staging.Add(-1)
			return unavailable
		}
		defer s.staging.Add(-1)
		err = s.readVideo(ctx, videoSource+input.Key, input.Key, "video.mp4", 0, writer)
	} else if input.DatasetID != "" {
		var part partition.Part
		source, ok := s.Datasets.Objects.(partition.RangeSource)
		if !ok || json.Unmarshal(input.Manifest, &part) != nil || part.ID != input.Key {
			return unavailable
		}
		if s.staging.Add(1) > 8 {
			s.staging.Add(-1)
			return status.Error(codes.Unavailable, "input staging capacity reached")
		}
		defer s.staging.Add(-1)
		err = verifiedInput(ctx, source, input.DatasetID, part, writer)
	} else {
		if _, err = (dataset.Lines{}).Plan([]string{input.Key}); err != nil {
			return status.Error(codes.InvalidArgument, "invalid input")
		}
		var src io.ReadCloser
		src, err = s.Datasets.Objects.Open(ctx, input.Key)
		if err != nil {
			return unavailable
		}
		defer src.Close()
		_, err = io.CopyBuffer(writer, src, make([]byte, 64<<10))
	}
	if err != nil {
		if _, ok := status.FromError(err); ok {
			return err
		}
		return unavailable
	}
	if r.Offset != nil {
		size := uint64(total)
		if r.GetOffset() > size {
			return status.Error(codes.OutOfRange, "input offset exceeds object")
		}
		if _, err := s.Jobs.ActiveInput(ctx, r.TaskId, r.LeaseId, r.AttemptId, r.FencingToken); err != nil {
			return failure(err)
		}
		if err := sendInputChunk(ctx, s.Draining, stream, &pb.FetchInputResponse{Offset: &size, FinalSha256: digest.Sum(nil)}, 15*time.Second); err != nil {
			return err
		}
		// A suffix time cannot price a whole partition.
		if r.GetOffset() != 0 {
			return nil
		}
	}
	if err := s.Jobs.RecordTransfer(ctx, r.TaskId, r.LeaseId, total, time.Since(start).Seconds()); err != nil {
		slog.Debug("scheduler transfer sample unavailable", "task_id", r.TaskId)
	}
	return nil
}

// The object server can return the wrong range or corrupt bytes. A hash
// failure after sending them to the worker would be too late for privacy.
func verifiedInput(ctx context.Context, src partition.RangeSource, id string, part partition.Part, dst io.Writer) (err error) {
	if part.Size <= 0 || part.Size > dataset.MaxBytes {
		return ingest.ErrIntegrity
	}
	if part.Size <= 1<<20 {
		var buf bytes.Buffer
		if err = part.Stream(ctx, src, id, &buf); err != nil {
			return err
		}
		_, err = buf.WriteTo(dst)
		return err
	}
	f, err := os.CreateTemp("", "grid-verified-*")
	if err != nil {
		return err
	}
	defer func() {
		closeErr := f.Close()
		removeErr := os.Remove(f.Name())
		if closeErr != nil || removeErr != nil {
			slog.Warn("input staging cleanup failed")
			if err == nil {
				err = ingest.ErrIntegrity
			}
		}
	}()
	if err = part.Stream(ctx, src, id, f); err != nil {
		return err
	}
	_, err = io.CopyN(dst, io.NewSectionReader(f, 0, part.Size), part.Size)
	return err
}

// A server-side context deadline alone cannot interrupt gRPC flow control.
// Returning from the handler releases a blocked Send. Retain no reference
// to the caller's reusable copy buffer while the transport is unwinding.
func sendInputChunk(ctx context.Context, draining <-chan struct{}, stream grpc.ServerStreamingServer[pb.FetchInputResponse], msg *pb.FetchInputResponse, timeout time.Duration) error {
	if err := ctx.Err(); err != nil {
		return status.FromContextError(err).Err()
	}

	sent := make(chan error, 1)
	go func() { sent <- stream.Send(msg) }()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err := <-sent:
		return err
	case <-ctx.Done():
		return status.FromContextError(ctx.Err()).Err()
	case <-draining:
		return status.Error(codes.Unavailable, "controller draining")
	case <-timer.C:
		return status.Error(codes.DeadlineExceeded, "input stream stalled")
	}
}

type inputWriter func([]byte) (int, error)

func (w inputWriter) Write(data []byte) (int, error) { return w(data) }

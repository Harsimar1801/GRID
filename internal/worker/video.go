package worker

import (
	"context"
	"io"
	"strconv"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/monitor"
	"grid.local/grid/internal/transfer"
	"grid.local/grid/internal/workload/videojob"
)

func (a *Agent) processVideo(ctx context.Context, client pb.GridServiceClient, task *pb.Assignment, finish func(), stage func(context.Context, string) error) error {
	var shard *videojob.Shard
	if task.VideoShard != nil {
		shard = &videojob.Shard{Index: int(task.VideoShard.Index), Count: int(task.VideoShard.Count)}
		if !a.Video.Approval.Distributed || !shard.Valid() || len(task.VideoShard.ProtoReflect().GetUnknown()) != 0 {
			return status.Error(codes.PermissionDenied, "video shard outside local approval")
		}
	}
	return a.Video.ExecuteShard(ctx, shard, func(ctx context.Context, ordinal uint32, dst io.Writer) error {
		return a.fetchPart(ctx, client, task, dst, &ordinal, nil)
	}, func(ctx context.Context, w io.Writer) error { return a.fetch(ctx, client, task, w) },
		func(ctx context.Context, n int) error {
			_, err := client.Report(ctx, &pb.ReportRequest{TaskId: task.TaskId, LeaseId: task.LeaseId, AttemptId: task.AttemptId, FencingToken: task.FencingToken, Outcome: &pb.ReportRequest_VideoPercent{VideoPercent: uint32(n)}})
			return err
		}, func(ctx context.Context, raw []byte, src io.Reader) error {
			if err := stage(ctx, "publish"); err != nil {
				return err
			}
			monitor.Status(ctx, "upload", "uploading")
			finish()
			header := &pb.VideoHeader{TaskId: task.TaskId, LeaseId: task.LeaseId, AttemptId: task.AttemptId, FencingToken: task.FencingToken, Result: raw, Resumable: a.resumable}
			a.transferring.Store(true)
			defer a.transferring.Store(false)
			if !header.Resumable {
				return uploadVideo(ctx, client, header, src)
			}
			return transfer.Retry(ctx, func() error { return uploadVideo(ctx, client, header, src) })
		})
}

func uploadVideo(parent context.Context, client pb.GridServiceClient, header *pb.VideoHeader, src io.Reader) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	stream, err := client.CommitVideo(ctx)
	if err != nil {
		return err
	}
	send := func(msg *pb.CommitVideoRequest) error {
		err := stream.Send(msg)
		if err == io.EOF {
			_, err = stream.CloseAndRecv()
			if err == nil {
				return status.Error(codes.DataLoss, "premature upload acknowledgement")
			}
		}
		return err
	}
	if err = send(&pb.CommitVideoRequest{Part: &pb.CommitVideoRequest_Header{Header: header}}); err != nil {
		return err
	}
	if header.Resumable {
		md, err := stream.Header()
		if err != nil {
			return err
		}
		if md == nil {
			// Trailers-only rejection. Preserve the authenticated gRPC status.
			if _, e := stream.CloseAndRecv(); e != nil {
				return e
			}
		}
		offsets := md.Get("grid-upload-offset")
		f, ok := src.(io.ReadSeeker)
		invalid := status.Error(codes.DataLoss, "invalid upload position")
		if !ok || len(offsets) != 1 {
			return invalid
		}
		offset, err := strconv.ParseInt(offsets[0], 10, 64)
		if err != nil || offset < 0 || offset > videojob.MaxOutput {
			return invalid
		}
		size, err := f.Seek(0, io.SeekEnd)
		if err != nil || offset > size || offset != size && offset%videojob.Chunk != 0 {
			return invalid
		}
		if _, err = f.Seek(offset, io.SeekStart); err != nil {
			return err
		}
	}
	for {
		buf := make([]byte, videojob.Chunk)
		n, err := io.ReadFull(src, buf)
		if err == io.EOF {
			break
		}
		if err != nil && err != io.ErrUnexpectedEOF {
			return err
		}
		if err = send(&pb.CommitVideoRequest{Part: &pb.CommitVideoRequest_Data{Data: buf[:n]}}); err != nil {
			return err
		}
	}
	_, err = stream.CloseAndRecv()
	return err
}

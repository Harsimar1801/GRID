package worker

import (
	"context"
	"grid.local/grid/internal/monitor"
	"io"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/workload/videojob"
)

func (a *Agent) processVideo(ctx context.Context, client pb.GridServiceClient, task *pb.Assignment, finish func(), stage func(context.Context, string) error) error {
	return a.Video.Execute(ctx, func(ctx context.Context, w io.Writer) error { return fetch(ctx, client, task, w) },
		func(ctx context.Context, n int) error {
			_, err := client.Report(ctx, &pb.ReportRequest{TaskId: task.TaskId, LeaseId: task.LeaseId, AttemptId: task.AttemptId, FencingToken: task.FencingToken, Outcome: &pb.ReportRequest_VideoPercent{VideoPercent: uint32(n)}})
			return err
		}, func(ctx context.Context, raw []byte, src io.Reader) error {
			if err := stage(ctx, "publish"); err != nil {
				return err
			}
			monitor.Status(ctx, "upload", "uploading")
			finish()
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			stream, err := client.CommitVideo(ctx)
			if err != nil {
				return err
			}
			header := &pb.VideoHeader{TaskId: task.TaskId, LeaseId: task.LeaseId, AttemptId: task.AttemptId, FencingToken: task.FencingToken, Result: raw}
			if err = stream.Send(&pb.CommitVideoRequest{Part: &pb.CommitVideoRequest_Header{Header: header}}); err != nil {
				return err
			}
			buf := make([]byte, videojob.Chunk)
			for {
				n, err := io.ReadFull(src, buf)
				if err == io.EOF {
					break
				}
				if err != nil && err != io.ErrUnexpectedEOF {
					return err
				}
				if err = stream.Send(&pb.CommitVideoRequest{Part: &pb.CommitVideoRequest_Data{Data: buf[:n]}}); err != nil {
					return err
				}
			}
			_, err = stream.CloseAndRecv()
			return err
		})
}

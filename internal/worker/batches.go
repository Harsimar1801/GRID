package worker

import (
	"context"
	"io"
	"log/slog"
	"os"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/dataset"
	"grid.local/grid/internal/workload/predefined"
)

func batchReport(task *pb.Assignment, n int, output []byte) *pb.ReportRequest {
	return &pb.ReportRequest{TaskId: task.TaskId, LeaseId: task.LeaseId, AttemptId: task.AttemptId, FencingToken: task.FencingToken, Outcome: &pb.ReportRequest_Batch{Batch: &pb.BatchResult{Version: checkpoint.Version, Ordinal: uint32(n), Output: output}}}
}

// Fetch the verified immutable partition once. Each sandbox sees only its
// own complete records and (for CSV) a copy of the original header.
func (a *Agent) executeBatches(ctx context.Context, client pb.GridServiceClient, task *pb.Assignment, part workload.Partition, log *slog.Logger) (workload.Result, error) {
	var empty workload.Result
	plan := task.BatchPlan
	if part.Adapter != predefined.Name || plan.Version != checkpoint.Version || len(plan.Ends) < 2 || len(plan.Ends) > checkpoint.MaxBatches ||
		plan.CompletedBatches >= uint32(len(plan.Ends)) || plan.HeaderBytes < 0 {
		return empty, workload.ErrInvalid
	}
	size := plan.HeaderBytes
	for _, end := range plan.Ends {
		if end <= size || end > dataset.MaxBytes {
			return empty, workload.ErrInvalid
		}
		size = end
	}
	f, err := os.CreateTemp(a.StageDir, "grid-partition-*")
	if err != nil {
		return empty, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err := a.fetch(ctx, client, task, f); err != nil {
		return empty, err
	}
	if n, err := f.Seek(0, io.SeekCurrent); err != nil || n != size {
		return empty, io.ErrUnexpectedEOF
	}
	if plan.CompletedBatches > 0 {
		log.Info("partition resumed", "completed_batches", plan.CompletedBatches)
	}
	for i := int(plan.CompletedBatches); i < len(plan.Ends); i++ {
		if err := ctx.Err(); err != nil {
			return empty, err
		}
		start := plan.HeaderBytes
		if i > 0 {
			start = plan.Ends[i-1]
		}
		result, err := a.Executor.Execute(ctx, part, func(dst io.Writer) error {
			if _, err := io.CopyN(dst, io.NewSectionReader(f, 0, plan.HeaderBytes), plan.HeaderBytes); err != nil {
				return err
			}
			length := plan.Ends[i] - start
			_, err := io.CopyN(dst, io.NewSectionReader(f, start, length), length)
			return err
		})
		if err != nil {
			return empty, err
		}
		// The caller stops its ownership watchdog before the terminal report.
		if i+1 == len(plan.Ends) {
			return result, nil
		}
		if _, err = client.Report(ctx, batchReport(task, i+1, result.Structured)); err != nil {
			if status.Code(err) == codes.InvalidArgument {
				return empty, workload.ErrInvalid
			}
			return empty, err
		}
		log.Info("checkpoint published", "completed_batches", i+1)
		state := a.powerState()
		if state == powerStop || task.RetryAvailable && (state == powerDrain || state == powerPaused || pauseRequested(a.Power)) {
			return empty, errPowerYield
		}
	}
	return empty, workload.ErrInvalid
}

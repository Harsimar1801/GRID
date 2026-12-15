package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/dataset"
	"grid.local/grid/internal/workload/predefined"
)

type Executor interface {
	Execute(context.Context, workload.Partition, sandbox.Stage) (workload.Result, error)
}

// The controller admits one slot per worker. Keep staging, execution and
// cleanup sequential even when the local contribution ceiling is higher.
func (a *Agent) poll(ctx context.Context, client pb.GridServiceClient, session string, log *slog.Logger) error {
	if a.Offer.CPU < 1 || a.Offer.MemoryMiB < 64 || a.MaxConcurrentTasks < 1 || a.ExecutionTimeout <= 0 {
		return status.Error(codes.InvalidArgument, "invalid worker execution limits")
	}
	offer := &pb.ClaimRequest{SupportsFencing: true, WorkerId: a.Offer.WorkerID, SessionId: session, CpuSlots: 1, MemoryMib: a.Offer.MemoryMiB}
	if capabilities, ok := a.Executor.(interface{ SupportsPredefined() bool }); ok {
		offer.PredefinedOperations = capabilities.SupportsPredefined()
		if offer.PredefinedOperations {
			offer.CheckpointVersion = checkpoint.Version
		}
	}
	for ctx.Err() == nil {
		if a.Power.Enabled() && (a.powerState() != powerReady || pauseRequested(a.Power)) {
			if !wait(ctx, 2*time.Second) {
				break
			}
			continue
		}
		start := time.Now()
		response, err := client.Claim(ctx, offer)
		if err != nil {
			return err
		}
		task := response.GetAssignment()
		if task == nil {
			// Include controller-side notification waits in the idle poll cadence.
			if !wait(ctx, max(100*time.Millisecond, 2*time.Second-time.Since(start))) {
				break
			}
			continue
		}
		if err := a.runAttempt(ctx, client, task, start, log); err != nil {
			if status.Code(err) == codes.FailedPrecondition {
				continue
			}
			return err
		}
	}
	return ctx.Err()
}

func (a *Agent) runAttempt(parent context.Context, client pb.GridServiceClient, task *pb.Assignment, start time.Time, log *slog.Logger) error {
	if uuid.Validate(task.TaskId) != nil || uuid.Validate(task.LeaseId) != nil || uuid.Validate(task.AttemptId) != nil ||
		task.FencingToken == 0 || task.FencingToken > 10 || task.LeaseSeconds < 5 || task.LeaseSeconds > 3600 {
		return status.Error(codes.InvalidArgument, "unsupported assignment")
	}
	var err error
	part := workload.Partition{Adapter: task.Adapter, Input: task.InputKey, Operation: task.OperationConfig}
	operation := part.Adapter
	switch part.Adapter {
	case dataset.Name:
		if _, err = (dataset.Lines{}).Plan([]string{task.InputKey}); err != nil || part.Operation != nil {
			return status.Error(codes.InvalidArgument, "invalid assignment input")
		}
	case predefined.Name:
		cfg, decodeErr := predefined.Decode(part.Operation)
		if decodeErr != nil {
			return status.Error(codes.InvalidArgument, "invalid operation")
		}
		operation = cfg.Kind
	default:
		return status.Error(codes.InvalidArgument, "unsupported assignment")
	}
	limit := min(a.ExecutionTimeout, time.Duration(task.LeaseSeconds)*time.Second-time.Second)
	ctx, cancel := context.WithDeadline(parent, start.Add(limit))
	defer cancel()
	started := &pb.ReportRequest{TaskId: task.TaskId, LeaseId: task.LeaseId, AttemptId: task.AttemptId, FencingToken: task.FencingToken, Outcome: &pb.ReportRequest_Started{Started: true}}
	if _, err = client.Report(ctx, started); err != nil {
		return err
	}
	log = log.With("task_id", task.TaskId, "attempt_id", task.AttemptId)
	log.Info("execution started", "operation", operation)
	defer log.Info("execution ended")
	workCtx, stopWork := context.WithCancelCause(ctx)
	defer stopWork(nil)
	// A repeated start is an idempotent ownership check. It never renews a
	// lease. Losing the lease, authorization or connection cancels local work.
	watch, stop := context.WithCancel(ctx)
	monitored := make(chan error, 1)
	go func() {
		for wait(watch, time.Second) {
			if a.powerState() == powerStop {
				stopWork(errPowerYield)
			}
			if _, err := client.Report(watch, started); err != nil {
				if watch.Err() == nil {
					cancel()
					monitored <- err
					return
				}
				break
			}
		}
		monitored <- nil
	}()
	var result workload.Result
	var runErr error
	// Claim and start both cross the network. Consent can change while
	// either is in flight, before any input has been downloaded.
	if ctx.Err() != nil {
		runErr = ctx.Err()
	} else if a.Power.Enabled() && (a.powerState() != powerReady || pauseRequested(a.Power)) {
		runErr = errPowerYield
	} else if task.BatchPlan != nil {
		result, runErr = a.executeBatches(workCtx, client, task, part, log)
	} else {
		result, runErr = a.Executor.Execute(workCtx, part, func(dst io.Writer) error { return fetch(workCtx, client, task, dst) })
	}
	stop()
	monitorErr := <-monitored
	if errors.Is(runErr, sandbox.ErrCleanup) || errors.Is(runErr, sandbox.ErrLimits) {
		log.Error("execution disabled", "error", runErr)
		return status.Error(codes.InvalidArgument, "local isolation unavailable")
	}
	if parent.Err() != nil {
		return parent.Err()
	}
	if monitorErr != nil {
		log.Info("execution cancelled", "code", status.Code(monitorErr).String())
		return monitorErr
	}
	if ctx.Err() != nil {
		runErr = ctx.Err()
	} else if runErr != nil && errors.Is(context.Cause(workCtx), errPowerYield) {
		runErr = errPowerYield
	}
	reply := &pb.ReportRequest{TaskId: task.TaskId, LeaseId: task.LeaseId, AttemptId: task.AttemptId, FencingToken: task.FencingToken}
	if runErr == nil {
		if task.BatchPlan != nil {
			reply = batchReport(task, len(task.BatchPlan.Ends), result.Structured)
		} else if part.Adapter == predefined.Name {
			reply.Outcome = &pb.ReportRequest_StructuredResult{StructuredResult: result.Structured}
		} else {
			reply.Outcome = &pb.ReportRequest_Lines{Lines: result.Value}
		}
	} else {
		if errors.Is(runErr, sandbox.ErrLaunch) {
			log.Error("Docker execution failed", "error", sandbox.ErrLaunch)
		}
		failure := executionFailure(runErr)
		reply.Outcome = &pb.ReportRequest_Failure{Failure: failure}
		log.Warn("execution failed", "timed_out", errors.Is(runErr, context.DeadlineExceeded), "retryable", failure.Retryable, "classification", failure.Classification.String(), "code", status.Code(runErr).String())
	}
	_, err = client.Report(parent, reply)
	// A valid batch can still exceed the partition cap when folded into
	// earlier output. Close this task as invalid without disabling the agent.
	if runErr == nil && task.BatchPlan != nil && status.Code(err) == codes.InvalidArgument {
		runErr = workload.ErrInvalid
		reply.Outcome = &pb.ReportRequest_Failure{Failure: executionFailure(runErr)}
		_, err = client.Report(parent, reply)
	}
	if err == nil {
		log.Info("execution reported", "success", runErr == nil, "elapsed_ms", time.Since(start).Milliseconds())
	}
	return err
}

func executionFailure(err error) *pb.Failure {
	f := &pb.Failure{Retryable: true}
	switch {
	case errors.Is(err, errPowerYield):
		f.Classification = pb.FailureClass_FAILURE_CLASS_POWER_POLICY
	case errors.Is(err, workload.ErrInvalid):
		f.Classification = pb.FailureClass_FAILURE_CLASS_INVALID_INPUT
		f.Retryable = false
	case status.Code(err) == codes.ResourceExhausted:
		f.Classification = pb.FailureClass_FAILURE_CLASS_RESOURCE_LIMIT
		f.Retryable = false
	case errors.Is(err, context.DeadlineExceeded) || status.Code(err) == codes.DeadlineExceeded:
		f.Classification = pb.FailureClass_FAILURE_CLASS_TIMEOUT
	case status.Code(err) == codes.Unavailable || errors.Is(err, io.ErrUnexpectedEOF):
		f.Classification = pb.FailureClass_FAILURE_CLASS_TRANSFER
	default:
		f.Classification = pb.FailureClass_FAILURE_CLASS_RUNTIME
	}
	return f
}

func fetch(ctx context.Context, client pb.GridServiceClient, task *pb.Assignment, dst io.Writer) error {
	stream, err := client.FetchInput(ctx, &pb.FetchInputRequest{TaskId: task.TaskId, LeaseId: task.LeaseId, AttemptId: task.AttemptId, FencingToken: task.FencingToken})
	if err != nil {
		return err
	}
	var total int
	for {
		chunk, err := stream.Recv()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		total += len(chunk.Data)
		if len(chunk.Data) == 0 || total > dataset.MaxBytes {
			return workload.ErrInvalid
		}
		n, err := dst.Write(chunk.Data)
		if err != nil {
			return err
		}
		if n != len(chunk.Data) {
			return io.ErrShortWrite
		}
	}
}

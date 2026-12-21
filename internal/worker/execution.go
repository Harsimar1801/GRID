package worker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/project"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/transfer"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/buildjob"
	"grid.local/grid/internal/workload/dataset"
	"grid.local/grid/internal/workload/javajob"
	"grid.local/grid/internal/workload/nativejob"
	"grid.local/grid/internal/workload/predefined"
	"grid.local/grid/internal/workload/pythonjob"
	"grid.local/grid/internal/workload/renderjob"
	"grid.local/grid/internal/workload/sciencejob"
	"grid.local/grid/internal/workload/videojob"
)

type Executor interface {
	Execute(context.Context, workload.Partition, sandbox.Stage) (workload.Result, error)
}

func (a *Agent) projectReady() bool {
	docker, ok := a.Executor.(interface{ SupportsProject(string) bool })
	return ok && a.Project.Allows(a.Offer.WorkerID) && docker.SupportsProject(a.Project.Image())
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
			if a.Java != nil {
				offer.ProjectSha256 = a.Java.Approval.ID()
			}
			if a.Native != nil {
				offer.ProjectSha256 = a.Native.Approval.ID()
			}
			if a.Python != nil {
				offer.ProjectSha256 = a.Python.Approval.ID()
			}
			if a.projectReady() {
				offer.ProjectSha256 = a.Project.ID()
			}
			offer.CheckpointVersion = checkpoint.Version
		}
	}
	var nextRuntimeCheck time.Time
	for ctx.Err() == nil {
		if a.Power.Enabled() && (a.powerState() != powerReady || pauseRequested(a.Power)) {
			if !wait(ctx, 2*time.Second) {
				break
			}
			continue
		}
		if offer.PredefinedOperations && (a.Build != nil || a.Video != nil || a.Scientific != nil || a.Render != nil) && !time.Now().Before(nextRuntimeCheck) {
			offer.ProjectSha256 = ""
			if a.Render != nil && a.Render.Ready(ctx) {
				offer.ProjectSha256 = a.Render.Approval.ID()
				select {
				case a.runtimeChanged <- struct{}{}:
				default:
				}
			} else if a.Scientific != nil && a.Scientific.Ready(ctx) {
				offer.ProjectSha256 = a.Scientific.Approval.ID()
				if a.Scientific.Approval.Device == "cuda" {
					select {
					case a.runtimeChanged <- struct{}{}:
					default:
					}
				}
			} else if a.Video != nil && a.Video.Ready(ctx) {
				offer.ProjectSha256 = a.Video.Approval.ID()
			} else if a.Build != nil && a.Build.Ready(ctx) {
				offer.ProjectSha256 = a.Build.Approval.ID()
			}
			nextRuntimeCheck = time.Now().Add(runtimeprofile.ReportInterval)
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
		a.active.Store(true)
		err = a.runAttempt(ctx, client, task, start, log)
		a.active.Store(false)
		if err != nil {
			if status.Code(err) == codes.FailedPrecondition {
				continue
			}
			return err
		}
	}
	return ctx.Err()
}

func (a *Agent) runAttempt(parent context.Context, client pb.GridServiceClient, task *pb.Assignment, start time.Time, log *slog.Logger) error {
	if len(task.ProtoReflect().GetUnknown()) != 0 || uuid.Validate(task.TaskId) != nil || uuid.Validate(task.LeaseId) != nil || uuid.Validate(task.AttemptId) != nil ||
		task.FencingToken == 0 || task.FencingToken > 10 || task.LeaseSeconds < 5 || task.LeaseSeconds > 3600 {
		return status.Error(codes.InvalidArgument, "unsupported assignment")
	}
	var err error
	part := workload.Partition{Adapter: task.Adapter, Input: task.InputKey, Operation: task.OperationConfig}
	node := task.ApplicationNode
	custom := a.parallelPlan(part.Adapter)
	var science *sandbox.Scientific
	if part.Adapter == sciencejob.Name && a.Scientific != nil {
		science = a.Scientific
		if node != nil && node.GetOrdinal() < node.GetSources() {
			shard, shardErr := science.Approval.Shard(int(node.GetOrdinal()))
			if shardErr != nil {
				return status.Error(codes.PermissionDenied, "invalid scientific shard")
			}
			science = science.ForShard(shard)
		}
	}
	var prefix *checkpoint.Simulation
	if p := task.Simulation; p != nil {
		prefix = &checkpoint.Simulation{Version: p.Version, Samples: p.Samples, Hits: p.Hits}
		if part.Adapter != sciencejob.Name || task.FencingToken < 2 || len(p.ProtoReflect().GetUnknown()) != 0 || science == nil || node != nil && node.GetOrdinal() == node.GetSources() || !science.Approval.Compatible(*prefix) {
			return status.Error(codes.PermissionDenied, "invalid simulation prefix")
		}
	}
	if node != nil && (len(node.ProtoReflect().GetUnknown()) != 0 || node.GetSources() < 1 || node.GetSources() > 16 || node.GetOrdinal() > node.GetSources() || !nativejob.Supports(part.Adapter) && part.Adapter != renderjob.Name && part.Adapter != sciencejob.Name && custom == nil) {
		return status.Error(codes.PermissionDenied, "invalid application node")
	}
	if custom != nil && (node == nil || int(node.GetSources()) != len(custom.Tasks) || part.Input != task.ProjectSha256) {
		return status.Error(codes.PermissionDenied, "invalid project task")
	}
	if task.VideoShard != nil && part.Adapter != videojob.Name {
		return status.Error(codes.PermissionDenied, "unexpected video shard")
	}
	if part.Adapter == renderjob.Name {
		if task.BatchPlan != nil || node == nil || a.Render == nil || !a.Render.LocallyEligible() || !a.Render.Approval.Allows(a.Offer.WorkerID) ||
			a.Render.Approval.RAM > int(a.Offer.MemoryMiB) || task.ProjectSha256 != a.Render.Approval.ID() || part.Input != task.ProjectSha256 || !bytes.Equal(part.Operation, a.Render.Approval.Bytes()) {
			return status.Error(codes.PermissionDenied, "render outside local approval")
		}
	} else if part.Adapter == sciencejob.Name {
		if task.BatchPlan != nil || a.Scientific == nil || !a.Scientific.LocallyEligible() || !a.Scientific.Approval.Allows(a.Offer.WorkerID) || !a.Scientific.Approval.Placement.Local() ||
			a.Scientific.Approval.RAM > int(a.Offer.MemoryMiB) || a.Offer.CPU < 1 || task.ProjectSha256 != a.Scientific.Approval.ID() ||
			!bytes.Equal(part.Operation, a.Scientific.Approval.Bytes()) || part.Input != task.ProjectSha256 || node != nil && int(node.GetSources()) != a.Scientific.Approval.Shards() {
			return status.Error(codes.PermissionDenied, "scientific invocation outside local approval")
		}
	} else if part.Adapter == videojob.Name {
		if task.BatchPlan != nil || a.Video == nil || !a.Video.Approval.Valid() || !a.Video.Approval.Allows(a.Offer.WorkerID) || !a.Video.Approval.Placement.Local() || a.Video.Approval.RAM > int(a.Offer.MemoryMiB) ||
			task.ProjectSha256 != a.Video.Approval.ID() || !bytes.Equal(part.Operation, a.Video.Approval.Bytes()) || part.Input != a.Video.Approval.Input {
			return status.Error(codes.PermissionDenied, "video outside local approval")
		}
	} else if part.Adapter == buildjob.Name {
		if task.BatchPlan != nil || a.Build == nil || !a.Build.Approval.Valid() || !a.Build.Approval.Allows(a.Offer.WorkerID) || !a.Build.Approval.Placement.Local() ||
			a.Build.Approval.RAM > int(a.Offer.MemoryMiB) || task.ProjectSha256 != a.Build.Approval.ID() ||
			!bytes.Equal(part.Operation, a.Build.Approval.Bytes()) || part.Input != a.Build.Approval.Package {
			return status.Error(codes.PermissionDenied, "build outside local approval")
		}
	} else if part.Adapter == javajob.Name {
		if task.BatchPlan != nil || a.Java == nil || !a.Java.Approval.Allows(a.Offer.WorkerID) || !a.Java.Approval.Placement.Local() ||
			a.Java.Approval.RAM > int(a.Offer.MemoryMiB) || task.ProjectSha256 != a.Java.Approval.ID() ||
			!bytes.Equal(part.Operation, a.Java.Approval.Bytes()) || custom == nil && part.Input != a.Java.Approval.Package {
			return status.Error(codes.PermissionDenied, "Java invocation outside local approval")
		}
	} else if nativejob.Supports(part.Adapter) {
		if task.BatchPlan != nil || a.Native == nil || !a.Native.Approval.Allows(a.Offer.WorkerID) || !a.Native.Approval.Placement.Local() ||
			part.Adapter != a.Native.Approval.Adapter || a.Native.Approval.RAM > int(a.Offer.MemoryMiB) ||
			task.ProjectSha256 != a.Native.Approval.ID() || !bytes.Equal(part.Operation, a.Native.Approval.Bytes()) ||
			node == nil && part.Input != a.Native.Approval.Package || node != nil && custom == nil && (part.Input != task.ProjectSha256 || int(node.GetSources()) != len(a.Native.Approval.Units)) {
			return status.Error(codes.PermissionDenied, "native invocation outside local approval")
		}
	} else if part.Adapter == pythonjob.Name {
		if task.BatchPlan != nil || a.Python == nil || !a.Python.Approval.Allows(a.Offer.WorkerID) || !a.Python.Approval.Placement.Local() ||
			a.Python.Approval.RAM > int(a.Offer.MemoryMiB) || task.ProjectSha256 != a.Python.Approval.ID() ||
			!bytes.Equal(part.Operation, a.Python.Approval.Bytes()) || custom == nil && part.Input != a.Python.Approval.Input {
			return status.Error(codes.PermissionDenied, "Python invocation outside local approval")
		}
	} else if (part.Adapter == project.Runtime && !a.projectReady()) || !a.Project.Authorize(a.Offer.WorkerID, part.Adapter, task.ProjectSha256, part.Operation) {
		return status.Error(codes.PermissionDenied, "assignment outside local project approval")
	}
	if part.Adapter == project.Runtime {
		part.Adapter = predefined.Name
	}
	operation := part.Adapter
	switch part.Adapter {
	case dataset.Name:
		if _, err = (dataset.Lines{}).Plan([]string{task.InputKey}); err != nil || part.Operation != nil {
			return status.Error(codes.InvalidArgument, "invalid assignment input")
		}
	case pythonjob.Name, nativejob.C, nativejob.CPP, javajob.Name, buildjob.Name, videojob.Name, sciencejob.Name, renderjob.Name:
		// The invocation matched the local approval above.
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
			// During staging there is no running container. Allow the channel
			// to reconnect within the existing RPC deadline. Never wait for
			// connectivity on behalf of a running workload.
			if _, err := client.Report(watch, started, grpc.WaitForReady(a.transferring.Load())); err != nil {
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
	finishEvents := func() {}
	runtimeJob := task.ProjectSha256 != "" && task.Adapter != project.Runtime
	stage := func(ctx context.Context, name string) error {
		_, err := client.Report(ctx, &pb.ReportRequest{TaskId: task.TaskId, LeaseId: task.LeaseId, AttemptId: task.AttemptId, FencingToken: task.FencingToken, Outcome: &pb.ReportRequest_RuntimeStage{RuntimeStage: name}})
		return err
	}
	if runtimeJob {
		workCtx = sandbox.WithStageReporter(workCtx, stage)
		var args []string
		if part.Adapter == pythonjob.Name {
			args = a.Python.Approval.Args
		}
		workCtx, finishEvents = observeAttempt(workCtx, client, task, args)
	}
	var result workload.Result
	var runErr error
	// Claim and start both cross the network. Consent can change while
	// either is in flight, before any input has been downloaded.
	if ctx.Err() != nil {
		runErr = ctx.Err()
	} else if a.Power.Enabled() && (a.powerState() != powerReady || pauseRequested(a.Power)) {
		runErr = errPowerYield
	} else if runtimeJob && task.FencingToken > 1 && !a.retryReady(workCtx, task.ProjectSha256) {
		runErr = sandbox.ErrRuntime
	} else if runtimeJob {
		runErr = stage(workCtx, "input")
	}
	if runErr == nil {
		if custom != nil {
			result.Structured, runErr = a.executeParallel(workCtx, client, task, custom)
		} else if part.Adapter == renderjob.Name {
			result.Structured, runErr = a.Render.Execute(workCtx, int(node.GetOrdinal()), int(node.GetSources()), a.graphReader(client, task))
		} else if part.Adapter == sciencejob.Name {
			var save func(context.Context, checkpoint.Simulation) error
			if task.RetryAvailable || prefix != nil {
				save = func(ctx context.Context, p checkpoint.Simulation) error {
					_, err := client.Report(ctx, &pb.ReportRequest{TaskId: task.TaskId, LeaseId: task.LeaseId, AttemptId: task.AttemptId, FencingToken: task.FencingToken, Outcome: &pb.ReportRequest_Simulation{Simulation: &pb.SimulationCheckpoint{Version: p.Version, Samples: p.Samples, Hits: p.Hits}}})
					return err
				}
			}
			if node != nil && node.GetOrdinal() == node.GetSources() {
				if runErr = stage(workCtx, "run"); runErr == nil {
					read := a.graphReader(client, task)
					result.Structured, runErr = science.Approval.Aggregate(func(i int) ([]byte, error) { return read(workCtx, i) })
				}
			} else {
				result.Structured, runErr = science.Resume(workCtx, prefix, save)
			}
		} else if part.Adapter == videojob.Name {
			runErr = a.processVideo(workCtx, client, task, finishEvents, stage)
		} else if part.Adapter == javajob.Name {
			result.Structured, runErr = a.Java.Execute(workCtx)
		} else if part.Adapter == buildjob.Name {
			result.Structured, runErr = a.Build.Execute(workCtx)
			if runErr == nil {
				select {
				case a.runtimeChanged <- struct{}{}:
				default:
				}
			}
		} else if nativejob.Supports(part.Adapter) {
			if node == nil {
				result.Structured, runErr = a.Native.Execute(workCtx)
			} else {
				result.Structured, runErr = a.Native.ExecuteGraph(workCtx, int(node.GetOrdinal()), int(node.GetSources()), a.graphReader(client, task))
			}
		} else if part.Adapter == pythonjob.Name {
			result.Structured, runErr = a.Python.Execute(workCtx, func(dst io.Writer) error { return a.fetch(workCtx, client, task, dst) })
		} else if task.BatchPlan != nil {
			result, runErr = a.executeBatches(workCtx, client, task, part, log)
		} else {
			result, runErr = a.Executor.Execute(workCtx, part, func(dst io.Writer) error { return a.fetch(workCtx, client, task, dst) })
		}
	}
	if runtimeJob && runErr == nil && part.Adapter != videojob.Name {
		runErr = stage(workCtx, "publish")
	}
	if runtimeJob && runErr != nil {
		select {
		case a.runtimeChanged <- struct{}{}:
		default:
		}
	}
	finishEvents()
	stop()
	monitorErr := <-monitored
	if errors.Is(runErr, sandbox.ErrCleanup) || errors.Is(runErr, sandbox.ErrLimits) {
		log.Error("execution disabled", "error", runErr)
		return status.Error(codes.InvalidArgument, "local isolation unavailable")
	}
	if part.Adapter == videojob.Name && runErr == nil {
		// CommitVideo already durably committed the output. A concurrent
		// ownership check may now see a terminal attempt.
		log.Info("video committed")
		return nil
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
		} else if part.Adapter == buildjob.Name {
			// A successful build is a complete immutable stage. Once saved,
			// controller recovery can finish publication without the worker.
			report, err := a.Build.Approval.Verify(result.Structured)
			if err != nil {
				return err
			}
			if report.Artifact != nil {
				reply.Outcome = &pb.ReportRequest_CheckpointResult{CheckpointResult: result.Structured}
			} else {
				reply.Outcome = &pb.ReportRequest_StructuredResult{StructuredResult: result.Structured}
			}
		} else if part.Adapter == predefined.Name || part.Adapter == pythonjob.Name || nativejob.Supports(part.Adapter) || part.Adapter == javajob.Name || part.Adapter == sciencejob.Name || part.Adapter == renderjob.Name {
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
	err = reportResult(parent, client, reply)
	// A valid batch can still exceed the partition cap when folded into
	// earlier output. Close this task as invalid without disabling the agent.
	if runErr == nil && task.BatchPlan != nil && status.Code(err) == codes.InvalidArgument {
		runErr = workload.ErrInvalid
		reply.Outcome = &pb.ReportRequest_Failure{Failure: executionFailure(runErr)}
		err = reportResult(parent, client, reply)
	}
	if err == nil {
		log.Info("execution reported", "success", runErr == nil, "elapsed_ms", time.Since(start).Milliseconds())
	}
	return err
}

// Replay the exact immutable receipt on the original registration only.
func reportResult(parent context.Context, client pb.GridServiceClient, reply *pb.ReportRequest) error {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	return transfer.Retry(ctx, func() error { _, err := client.Report(ctx, reply); return err })
}

func executionFailure(err error) *pb.Failure {
	f := &pb.Failure{Retryable: true}
	switch {
	case errors.Is(err, errPowerYield):
		f.Classification = pb.FailureClass_FAILURE_CLASS_POWER_POLICY
	case errors.Is(err, workload.ErrInvalid), errors.Is(err, sandbox.ErrApproval), errors.Is(err, pythonjob.ErrInvalid), errors.Is(err, nativejob.ErrInvalid), errors.Is(err, javajob.ErrInvalid), errors.Is(err, buildjob.ErrInvalid), errors.Is(err, videojob.ErrInvalid), errors.Is(err, sciencejob.ErrInvalid), errors.Is(err, renderjob.ErrInvalid):
		f.Classification = pb.FailureClass_FAILURE_CLASS_INVALID_INPUT
		f.Retryable = false
	case status.Code(err) == codes.ResourceExhausted:
		f.Classification = pb.FailureClass_FAILURE_CLASS_RESOURCE_LIMIT
		f.Retryable = false
	case errors.Is(err, context.DeadlineExceeded) || status.Code(err) == codes.DeadlineExceeded:
		f.Classification = pb.FailureClass_FAILURE_CLASS_TIMEOUT
	case status.Code(err) == codes.Unavailable || status.Code(err) == codes.DataLoss || errors.Is(err, io.ErrUnexpectedEOF):
		f.Classification = pb.FailureClass_FAILURE_CLASS_TRANSFER
	default:
		f.Classification = pb.FailureClass_FAILURE_CLASS_RUNTIME
	}
	return f
}

func (a *Agent) fetch(ctx context.Context, client pb.GridServiceClient, task *pb.Assignment, dst io.Writer) error {
	return a.fetchPart(ctx, client, task, dst, nil, nil)
}

func (a *Agent) fetchPart(ctx context.Context, client pb.GridServiceClient, task *pb.Assignment, dst io.Writer, videoOrdinal, applicationOrdinal *uint32) error {
	// Only complete writes advance the resume cursor. No staged bytes are
	// released for execution until EOF and the full receipt agree.
	a.transferring.Store(true)
	defer a.transferring.Store(false)
	hash := sha256.New()
	var total uint64
	limit := uint64(dataset.MaxBytes)
	if task.Adapter == pythonjob.Name {
		limit = pythonjob.MaxInput
	}
	if applicationOrdinal != nil {
		limit = 448 << 10
	}
	invalid := status.Error(codes.DataLoss, "invalid input stream receipt")
	return transfer.Retry(ctx, func() error {
		call, cancel := context.WithCancel(ctx)
		defer cancel()
		offset := total
		stream, err := client.FetchInput(call, &pb.FetchInputRequest{TaskId: task.TaskId, LeaseId: task.LeaseId, AttemptId: task.AttemptId, FencingToken: task.FencingToken, Offset: &offset, VideoSegment: videoOrdinal, ApplicationDependency: applicationOrdinal})
		if err != nil {
			return err
		}
		positioned, finished := a.resumable || offset != 0, false
		for {
			chunk, err := stream.Recv()
			if err == io.EOF {
				if positioned && !finished {
					return invalid
				}
				return nil
			}
			if err != nil {
				return err
			}
			if finished || chunk == nil {
				return invalid
			}
			if chunk.Offset != nil {
				if chunk.GetOffset() != total {
					return invalid
				}
				positioned = true
			} else if positioned {
				return invalid
			}
			if len(chunk.FinalSha256) > 0 {
				if !positioned || len(chunk.Data) != 0 || !bytes.Equal(chunk.FinalSha256, hash.Sum(nil)) {
					return invalid
				}
				finished = true
				continue
			}
			if len(chunk.Data) == 0 || len(chunk.Data) > 64<<10 || total+uint64(len(chunk.Data)) > limit {
				return workload.ErrInvalid
			}
			n, err := dst.Write(chunk.Data)
			if err != nil {
				return err
			}
			if n != len(chunk.Data) {
				return io.ErrShortWrite
			}
			hash.Write(chunk.Data)
			total += uint64(n)
		}
	})
}

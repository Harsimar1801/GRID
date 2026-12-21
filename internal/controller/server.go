package controller

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/application"
	"grid.local/grid/internal/artifact"
	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/eta"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/ingest"
	"grid.local/grid/internal/monitor"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/project"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/transport"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/buildjob"
	"grid.local/grid/internal/workload/dataset"
	"grid.local/grid/internal/workload/javajob"
	"grid.local/grid/internal/workload/nativejob"
	"grid.local/grid/internal/workload/paralleljob"
	"grid.local/grid/internal/workload/predefined"
	"grid.local/grid/internal/workload/pythonjob"
	"grid.local/grid/internal/workload/renderjob"
	"grid.local/grid/internal/workload/sciencejob"
	"grid.local/grid/internal/workload/videojob"
)

type Repository interface {
	checkpoint.Recorder
	ArtifactTask(context.Context, string, string) (artifact.Task, error)
	ArtifactManifest(context.Context, string, string) (artifact.Manifest, string, error)
	ReserveArtifacts(context.Context, string, string, []artifact.Entry, int64) (string, error)
	AbandonArtifacts(context.Context, string) error
	PublishArtifacts(context.Context, string, string, string, time.Duration) error
	ArtifactLogs(context.Context, string) ([]byte, error)
	ExecutionPage(context.Context, string, string, int64) (monitor.Page, error)
	Console(context.Context, string, string) (json.RawMessage, error)
	ETA(context.Context, string, time.Duration) (eta.Estimate, error)
	ETAHistory(context.Context, string, int64) ([]eta.Sample, error)
	RecordAggregation(context.Context, string, string, time.Duration)
	Checkpoint(context.Context, string) (*checkpoint.Progress, error)
	ActiveInput(context.Context, string, string, string, uint32) (partition.Input, error)
	WorkloadSpecification(context.Context, string) (workload.Specification, error)
	SaveRuntimeCapabilities(context.Context, string, string, []byte) error
	RuntimeCapabilities(context.Context, string) (runtimeprofile.Observation, error)
	RuntimeCounts(context.Context, string, time.Duration) (int, int, error)
	SubmitProject(context.Context, partition.Manifest, *project.Package, execution.Policy) (string, error)
	SubmitPython(context.Context, partition.Manifest, *pythonjob.Approval, execution.Policy) (string, error)
	SubmitNative(context.Context, *nativejob.Approval, execution.Policy) (string, error)
	SubmitNativeGraph(context.Context, *nativejob.Approval, execution.Policy) (string, error)
	SubmitRender(context.Context, *renderjob.Approval, execution.Policy, bool) (string, error)
	RuntimeDependency(context.Context, string, string, int) ([]byte, error)
	SubmitVideo(context.Context, *videojob.Approval, execution.Policy, int64) (string, error)
	SubmitVideoGraph(context.Context, *videojob.Approval, execution.Policy, int64, int, string) (string, error)
	MediaWorkers(context.Context, string, int, int) ([]videojob.Worker, error)
	VideoDependency(context.Context, string, string, int) (string, videojob.Result, error)
	SubmitScientific(context.Context, *sciencejob.Approval, execution.Policy) (string, error)
	SubmitAdaptiveScience(context.Context, *sciencejob.Approval, execution.Policy) (string, error)
	SubmitScienceGraph(context.Context, *sciencejob.Approval, execution.Policy) (string, error)
	SubmitParallelProject(context.Context, string, []byte, execution.Policy) (string, error)
	SubmitBuild(context.Context, *buildjob.Approval, execution.Policy) (string, error)
	SubmitJava(context.Context, *javajob.Approval, execution.Policy) (string, error)
	SubmitApplication(context.Context, partition.Manifest, application.Request, execution.Policy) (string, error)
	Application(context.Context, string) (json.RawMessage, error)
	SubmitOperation(context.Context, partition.Manifest, []byte, execution.Policy) (string, error)
	PartitionResult(context.Context, string) ([]byte, error)
	OperationResults(context.Context, string) (predefined.Config, predefined.Stream, error)
	RecordTransfer(context.Context, string, string, int, float64) error
	SubmitWithPolicy(context.Context, []workload.Partition, execution.Policy) (string, error)
	Inspect(context.Context, string) (execution.Job, error)
	Recent(context.Context) ([]execution.Job, error)
	Cancel(context.Context, string) error
	CancelTask(context.Context, string) error
	Tasks(context.Context, string) ([]execution.Task, error)
	Task(context.Context, string) (execution.Task, error)
	RecoveryEvents(context.Context, string, int64) ([]execution.RecoveryEvent, error)
	Cluster(context.Context) (execution.Cluster, error)
	Workers(context.Context) ([]execution.Worker, error)
	SaveTelemetry(context.Context, string, string, []byte) error
	HeartbeatSample(context.Context, string, string, uint32) error
	SetDraining(context.Context, string, bool) (bool, error)
	Register(context.Context, scheduler.Offer) (string, string, error)
	Unregister(context.Context, string, string) error
}

type Server struct {
	Reviews            ReviewStore
	ArtifactQuota      int64
	ArtifactRetention  time.Duration
	RuntimeProfiles    runtimeprofile.Registry
	Project            *project.Package
	PythonApproval     *pythonjob.Approval
	NativeApproval     *nativejob.Approval
	BuildApproval      *buildjob.Approval
	VideoApproval      *videojob.Approval
	RenderApproval     *renderjob.Approval
	ScientificApproval *sciencejob.Approval
	JavaApproval       *javajob.Approval
	uploads            uploads
	staging            atomic.Int32
	packageStages      atomic.Int32
	Changes            Changes
	Datasets           *ingest.Service
	pb.UnimplementedGridServiceServer
	Jobs              Repository
	Scheduler         scheduler.Scheduler
	Adapter           workload.Adapter
	Wake              func()
	ReadyHints        *Changes
	waiting           atomic.Int32
	Draining          <-chan struct{}
	HeartbeatInterval time.Duration
	PollWindow        time.Duration
	RefreshETA        func()
}

func failure(err error) error {
	switch {
	case errors.Is(err, execution.ErrIdempotency):
		return status.Error(codes.AlreadyExists, execution.ErrIdempotency.Error())
	case errors.Is(err, workload.ErrInvalid):
		return status.Error(codes.InvalidArgument, "invalid operation output")
	case errors.Is(err, execution.ErrCredential):
		return status.Error(codes.PermissionDenied, "worker credential rejected")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return status.FromContextError(err).Err()
	case errors.Is(err, execution.ErrTaskMissing):
		return status.Error(codes.NotFound, execution.ErrTaskMissing.Error())
	case errors.Is(err, execution.ErrTaskTerminal):
		return status.Error(codes.FailedPrecondition, execution.ErrTaskTerminal.Error())
	case errors.Is(err, execution.ErrTerminal):
		return status.Error(codes.FailedPrecondition, execution.ErrTerminal.Error())
	case errors.Is(err, execution.ErrSession):
		return status.Error(codes.FailedPrecondition, execution.ErrSession.Error())
	case errors.Is(err, execution.ErrMissing):
		return status.Error(codes.NotFound, "job not found")
	case errors.Is(err, execution.ErrStale):
		return status.Error(codes.FailedPrecondition, "inactive lease")
	default:
		slog.Error("state operation failed", "error_type", status.Code(err).String())
		return status.Error(codes.Internal, "state operation failed")
	}
}

func (s *Server) Submit(ctx context.Context, r *pb.SubmitRequest) (*pb.SubmitResponse, error) {
	policy := execution.Policy{IdempotencyKey: r.IdempotencyKey, Priority: r.Priority, MaxAttempts: r.MaxAttempts, RetrySeconds: r.RetrySeconds}
	return s.submitLines(ctx, r.InputKeys, policy)
}

func (s *Server) submitLines(ctx context.Context, keys []string, policy execution.Policy) (*pb.SubmitResponse, error) {
	parts, err := s.Adapter.Plan(keys)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid dataset keys")
	}
	if !policy.Valid() {
		return nil, status.Error(codes.InvalidArgument, "invalid task queue policy")
	}
	if s.Datasets != nil {
		if objects, ok := s.Datasets.Objects.(interface {
			Size(context.Context, string) (int64, error)
		}); ok {
			lookup, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
			for i := range parts {
				if lookup.Err() != nil {
					break
				}
				size, err := objects.Size(lookup, parts[i].Input)
				if err == nil && size >= 0 && size <= dataset.MaxBytes {
					parts[i].InputBytes = &size
				}
			}
			cancel()
		}
	}
	id, err := s.Jobs.SubmitWithPolicy(ctx, parts, policy)
	if err != nil {
		return nil, failure(err)
	}
	slog.Info("job submitted", "job_id", id, "partitions", len(parts))
	s.Wake()
	return &pb.SubmitResponse{JobId: id}, nil
}

func (s *Server) Inspect(ctx context.Context, r *pb.InspectRequest) (*pb.InspectResponse, error) {
	if uuid.Validate(r.JobId) != nil || len(r.JobId) != 36 {
		return nil, status.Error(codes.InvalidArgument, "invalid job id")
	}
	j, err := s.Jobs.Inspect(ctx, r.JobId)
	if err != nil {
		return nil, failure(err)
	}
	return &pb.InspectResponse{State: string(j.State), Partitions: j.Partitions, Completed: j.Completed, Lines: j.Lines}, nil
}

func (s *Server) Claim(ctx context.Context, r *pb.ClaimRequest) (*pb.ClaimResponse, error) {
	offer := scheduler.Offer{WorkerID: r.WorkerId, CPU: r.CpuSlots, MemoryMiB: r.MemoryMib, SessionID: r.SessionId, PredefinedOperations: r.PredefinedOperations, CheckpointVersion: min(r.CheckpointVersion, 65535)}
	if r.PredefinedOperations && s.Project.Allows(r.WorkerId) && r.ProjectSha256 == s.Project.ID() && transport.PrivateWorker(ctx, r.WorkerId) {
		offer.ProjectSHA256 = r.ProjectSha256
	}
	var g grants
	if r.ProjectSha256 != "" && offer.ProjectSHA256 == "" {
		g = s.grants(ctx)
	}
	if p := g.PythonApproval; p != nil && r.PredefinedOperations && p.Allows(r.WorkerId) && p.ID() == r.ProjectSha256 && transport.PrivateWorker(ctx, r.WorkerId) {
		offer.ProjectSHA256 = r.ProjectSha256
	}
	if p := g.NativeApproval; p != nil && r.PredefinedOperations && p.Allows(r.WorkerId) &&
		p.ID() == r.ProjectSha256 && transport.PrivateWorker(ctx, r.WorkerId) {
		offer.ProjectSHA256 = r.ProjectSha256
	}
	if p := g.ScientificApproval; p.Valid() && r.PredefinedOperations && p.Allows(r.WorkerId) && p.ID() == r.ProjectSha256 && transport.PrivateWorker(ctx, r.WorkerId) {
		offer.ProjectSHA256 = r.ProjectSha256
	}
	if p := g.RenderApproval; p.Valid() && r.PredefinedOperations && p.Allows(r.WorkerId) && p.ID() == r.ProjectSha256 && transport.PrivateWorker(ctx, r.WorkerId) {
		offer.ProjectSHA256 = r.ProjectSha256
	}
	if p := g.VideoApproval; p.Valid() && r.PredefinedOperations && p.Allows(r.WorkerId) && p.ID() == r.ProjectSha256 && transport.PrivateWorker(ctx, r.WorkerId) {
		offer.ProjectSHA256 = r.ProjectSha256
	}
	if p := g.BuildApproval; p.Valid() && r.PredefinedOperations && p.Allows(r.WorkerId) && p.ID() == r.ProjectSha256 && transport.PrivateWorker(ctx, r.WorkerId) {
		offer.ProjectSHA256 = r.ProjectSha256
	}
	if p := g.JavaApproval; p != nil && r.PredefinedOperations && p.Allows(r.WorkerId) &&
		p.ID() == r.ProjectSha256 && transport.PrivateWorker(ctx, r.WorkerId) {
		offer.ProjectSHA256 = r.ProjectSha256
	}
	if offer.ProjectSHA256 != "" && g.ids != nil {
		offer.ReviewID = g.ids[offer.ProjectSHA256]
		offer.CheckRetirement = offer.ReviewID == ""
	}
	if !offer.Valid() {
		return nil, status.Error(codes.InvalidArgument, "invalid offer")
	}
	if !r.SupportsFencing {
		return nil, status.Error(codes.FailedPrecondition, "upgrade worker to support attempt fencing")
	}
	if !validID(r.SessionId) {
		return nil, status.Error(codes.FailedPrecondition, "register before claiming")
	}
	// Arm before the query to avoid losing a notification between SELECT
	// and waiting. A signal grants no rights and triggers at most one retry.
	var hint <-chan struct{}
	if s.ReadyHints != nil {
		hint = s.ReadyHints.watch()
	}
	l, err := s.Scheduler.Claim(ctx, offer)
	if err == nil && l == nil && hint != nil {
		count := s.waiting.Add(1)
		defer s.waiting.Add(-1)
		if count <= 256 {
			select {
			case <-hint:
				l, err = s.Scheduler.Claim(ctx, offer)
			case <-time.After(1500 * time.Millisecond):
			case <-ctx.Done():
				err = ctx.Err()
			case <-s.Draining:
				err = context.Canceled
			}
		}
	}
	if err != nil {
		return nil, failure(err)
	}
	if l == nil {
		return &pb.ClaimResponse{}, nil
	}
	if l.Redistributed && s.RefreshETA != nil {
		s.RefreshETA()
	}
	slog.Info("lease granted", "worker_id", r.WorkerId, "task_id", l.TaskID)
	var plan *pb.BatchPlan
	if p := l.BatchPlan; p != nil {
		plan = &pb.BatchPlan{Version: checkpoint.Version, HeaderBytes: p.HeaderBytes, Ends: p.Ends, CompletedBatches: uint32(p.Completed)}
	}
	var simulation *pb.SimulationCheckpoint
	if p := l.Simulation; p != nil {
		simulation = &pb.SimulationCheckpoint{Version: p.Version, Samples: p.Samples, Hits: p.Hits}
	}
	var shard *pb.VideoShard
	if l.VideoShard != nil {
		shard = &pb.VideoShard{Index: uint32(l.VideoShard.Index), Count: uint32(l.VideoShard.Count)}
	}
	var node *pb.ApplicationNode
	if l.ApplicationNode != nil {
		node = &pb.ApplicationNode{Ordinal: uint32(l.ApplicationNode.Ordinal), Sources: uint32(l.ApplicationNode.Sources)}
	}
	return &pb.ClaimResponse{Assignment: &pb.Assignment{ApplicationNode: node, VideoShard: shard, Simulation: simulation, ProjectSha256: l.ProjectSHA256, BatchPlan: plan, TaskId: l.TaskID, AttemptId: l.AttemptID, FencingToken: l.FencingToken, LeaseId: l.ID, InputKey: l.Partition.Input, Adapter: l.Partition.Adapter, LeaseSeconds: uint32(s.Scheduler.LeaseSeconds), OperationConfig: l.Partition.Operation, RetryAvailable: l.RetryAvailable}}, nil
}

func (s *Server) Report(ctx context.Context, r *pb.ReportRequest) (*pb.ReportResponse, error) {
	if !validID(r.TaskId) || !validID(r.LeaseId) || !validID(r.AttemptId) || r.FencingToken == 0 || r.FencingToken > 10 {
		return nil, status.Error(codes.InvalidArgument, "invalid attempt proof")
	}
	rec := checkpoint.Report{AttemptID: r.AttemptId, FencingToken: r.FencingToken, TaskID: r.TaskId, LeaseID: r.LeaseId}
	switch o := r.Outcome.(type) {
	case *pb.ReportRequest_RuntimeStage, *pb.ReportRequest_Simulation:
		principal, ok := transport.Worker(ctx)
		if !ok || !transport.PrivateWorker(ctx, principal.ID) {
			return nil, status.Error(codes.PermissionDenied, "private worker required")
		}
		if p := r.GetSimulation(); p != nil && len(p.ProtoReflect().GetUnknown()) == 0 {
			rec.Simulation = &checkpoint.Simulation{Version: p.Version, Samples: p.Samples, Hits: p.Hits}
		} else if stage := r.GetRuntimeStage(); stage != "" && len(stage) <= 12 {
			rec.Stage = stage
		} else {
			return nil, status.Error(codes.InvalidArgument, "invalid runtime progress")
		}
	case *pb.ReportRequest_ExecutionUpdate:
		principal, ok := transport.Worker(ctx)
		if !ok || !transport.PrivateWorker(ctx, principal.ID) {
			return nil, status.Error(codes.PermissionDenied, "private worker required")
		}
		batch := o.ExecutionUpdate
		if batch == nil || len(batch.Samples) > monitor.MaxSamples {
			return nil, status.Error(codes.InvalidArgument, "invalid observation")
		}
		u := &monitor.Update{Sequence: batch.Sequence}
		for _, p := range batch.Samples {
			if p == nil {
				return nil, status.Error(codes.InvalidArgument, "invalid observation")
			}
			u.Samples = append(u.Samples, monitor.Sample{Stage: p.Stage, Kind: p.Kind, Text: p.Text, Exit: p.ExitCode, CPU: p.CpuUsec, Memory: p.MemoryBytes, Elapsed: p.ElapsedUsec})
		}
		if !u.Valid() {
			return nil, status.Error(codes.InvalidArgument, "invalid observation")
		}
		rec.Monitor = u
	case *pb.ReportRequest_VideoPercent:
		if o.VideoPercent < 1 || o.VideoPercent > 99 {
			return nil, status.Error(codes.InvalidArgument, "invalid video progress")
		}
		rec.VideoPercent = int(o.VideoPercent)
	case *pb.ReportRequest_Batch:
		b := o.Batch
		if b == nil || b.Version != checkpoint.Version || b.Ordinal < 1 || b.Ordinal > checkpoint.MaxBatches || len(b.Output) > predefined.MaxResult {
			return nil, status.Error(codes.InvalidArgument, "invalid batch")
		}
		rec.Batch = &checkpoint.Batch{Version: int(b.Version), Ordinal: int(b.Ordinal), Output: b.Output}
	case *pb.ReportRequest_StructuredResult, *pb.ReportRequest_CheckpointResult:
		raw := r.GetStructuredResult()
		if raw == nil {
			raw = r.GetCheckpointResult()
			rec.Checkpoint = true
		}
		if _, err := predefined.ParseResult(raw); err != nil {
			_, pyErr := pythonjob.ParseResult(raw)
			_, nativeErr := nativejob.ParseResult(raw)
			_, javaErr := javajob.ParseResult(raw)
			_, buildErr := buildjob.ParseResult(raw)
			_, scienceErr := sciencejob.ParseResult(raw)
			_, unitErr := nativejob.ParseUnit(raw)
			_, renderErr := renderjob.ParseResult(raw)
			_, parallel := paralleljob.ParseResult(raw)
			if rec.Checkpoint && buildErr != nil || pyErr != nil && nativeErr != nil && javaErr != nil && buildErr != nil && scienceErr != nil && unitErr != nil && renderErr != nil && !parallel {
				return nil, status.Error(codes.InvalidArgument, "invalid structured result")
			}
		}
		zero := int64(0)
		rec.Value = &zero
		rec.Structured = raw
	case *pb.ReportRequest_Started:
		if !o.Started {
			return nil, status.Error(codes.InvalidArgument, "invalid start acknowledgement")
		}
		rec.Started = true
	case *pb.ReportRequest_CheckpointLines:
		if o.CheckpointLines < 0 || o.CheckpointLines > dataset.MaxBytes {
			return nil, status.Error(codes.InvalidArgument, "invalid checkpoint")
		}
		rec.Value = &o.CheckpointLines
		rec.Checkpoint = true
	case *pb.ReportRequest_Lines:
		if o.Lines < 0 || o.Lines > dataset.MaxBytes {
			return nil, status.Error(codes.InvalidArgument, "invalid result")
		}
		rec.Value = &o.Lines
	case *pb.ReportRequest_Failure:
		if !classifyFailure(&rec, o.Failure) {
			return nil, status.Error(codes.InvalidArgument, "invalid failure classification")
		}
	default:
		return nil, status.Error(codes.InvalidArgument, "missing outcome")
	}
	if err := s.Jobs.Record(ctx, rec); err != nil {
		return nil, failure(err)
	}
	if rec.Monitor != nil || rec.Simulation != nil || rec.Stage != "" {
		return &pb.ReportResponse{}, nil
	}
	slog.Info("task report accepted", "task_id", r.TaskId)
	if rec.Retryable {
		s.Wake()
		if rec.FailureClass == "power_policy" && s.RefreshETA != nil {
			s.RefreshETA()
		}
	}
	return &pb.ReportResponse{}, nil
}

func validID(id string) bool { return len(id) == 36 && uuid.Validate(id) == nil }

func (s *Server) Cancel(ctx context.Context, r *pb.CancelRequest) (*pb.CancelResponse, error) {
	if !validID(r.JobId) {
		return nil, status.Error(codes.InvalidArgument, "invalid job id")
	}
	if err := s.Jobs.Cancel(ctx, r.JobId); err != nil {
		return nil, failure(err)
	}
	slog.Info("job cancelled", "job_id", r.JobId)
	return &pb.CancelResponse{}, nil
}

func (s *Server) RegisterWorker(ctx context.Context, r *pb.RegisterWorkerRequest) (*pb.RegisterWorkerResponse, error) {
	o := scheduler.Offer{WorkerID: r.WorkerId, CPU: r.CpuSlots, MemoryMiB: r.MemoryMib, DatasetExecution: r.DatasetExecution}
	if !o.Valid() {
		return nil, status.Error(codes.InvalidArgument, "invalid offer")
	}
	session, cluster, err := s.Jobs.Register(ctx, o)
	if err != nil {
		return nil, failure(err)
	}
	slog.Info("worker registered", "worker_id", o.WorkerID, "cluster_id", cluster)
	return &pb.RegisterWorkerResponse{SessionId: session, ClusterId: cluster, HeartbeatIntervalSeconds: uint32(s.HeartbeatInterval / time.Second), ResumableTransfers: true}, nil
}

func (s *Server) UnregisterWorker(ctx context.Context, r *pb.UnregisterWorkerRequest) (*pb.UnregisterWorkerResponse, error) {
	if !scheduler.ValidID(r.WorkerId) || !validID(r.SessionId) {
		return nil, status.Error(codes.InvalidArgument, "invalid registration")
	}
	if err := s.Jobs.Unregister(ctx, r.WorkerId, r.SessionId); err != nil {
		return nil, failure(err)
	}
	slog.Info("worker unregistered", "worker_id", r.WorkerId)
	return &pb.UnregisterWorkerResponse{}, nil
}

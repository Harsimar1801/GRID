package worker

import (
	"context"
	"github.com/google/uuid"
	"log/slog"
	"math/rand/v2"
	"sync/atomic"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/connectivity"
	"google.golang.org/grpc/status"

	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/hardware"
	"grid.local/grid/internal/project"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/scheduler"
)

type State string

const (
	Disabled     State = "disabled"
	Connecting   State = "connecting"
	Registering  State = "registering"
	Registered   State = "registered"
	Reconnecting State = "reconnecting"
	Stopping     State = "stopping"
	Stopped      State = "stopped"
)

const (
	initialBackoff      = 250 * time.Millisecond
	maximumBackoff      = 15 * time.Second
	registrationTimeout = 5 * time.Second
	departureTimeout    = 2 * time.Second
)

// Agent owns the participation lifecycle on a single gRPC channel. Run must
// finish before the caller closes the channel.
type Agent struct {
	runtimeChanged   chan struct{}
	active           atomic.Bool
	resumable        bool
	transferring     atomic.Bool
	RuntimeInventory func(context.Context) runtimeprofile.Snapshot
	Project          *project.Package
	Python           *sandbox.Python
	Native           *sandbox.Native
	Build            *sandbox.Build
	Scientific       *sandbox.Scientific
	Video            *sandbox.Video
	Render           *sandbox.Render
	Java             *sandbox.Java
	StageDir         string
	// OnRegistered permits a one-shot enrollment client to stop before streaming.
	OnRegistered       func()
	Connection         *grpc.ClientConn
	Offer              scheduler.Offer
	MaxConcurrentTasks int
	Hardware           hardware.Reader
	TelemetryInterval  time.Duration
	Executor           Executor
	ExecutionTimeout   time.Duration
	Power              execution.PowerPolicy
	physicalPower      pb.PowerParticipation // maintained by the registration stream
	power              atomic.Int32
	state              atomic.Value
}

func (a *Agent) State() State {
	if state, ok := a.state.Load().(State); ok {
		return state
	}
	return Stopped
}

func (a *Agent) Run(ctx context.Context) {
	client := pb.NewGridServiceClient(a.Connection)
	logger := slog.With("worker_id", a.Offer.WorkerID)
	transition := func(state State, attrs ...any) {
		a.state.Store(state)
		logger.With("state", state).Info("worker lifecycle", attrs...)
	}

	var session string
	defer func() {
		transition(Stopping)
		if session != "" {
			leave, cancel := context.WithTimeout(context.Background(), departureTimeout)
			defer cancel()
			_, err := client.UnregisterWorker(leave, &pb.UnregisterWorkerRequest{WorkerId: a.Offer.WorkerID, SessionId: session})
			if err != nil {
				logger.Warn("worker departure unconfirmed", "code", status.Code(err).String())
			}
		}
		transition(Stopped)
	}()

	// The current registration contract supports one CPU slot per worker.
	executes := a.Executor != nil
	request := &pb.RegisterWorkerRequest{WorkerId: a.Offer.WorkerID, CpuSlots: 1, MemoryMib: a.Offer.MemoryMiB, DatasetExecution: &executes}
	delay := initialBackoff
	for ctx.Err() == nil {
		transition(Connecting)
		attempt, cancel := context.WithTimeout(ctx, registrationTimeout)
		var err error
		var heartbeat time.Duration
		if waitReady(attempt, a.Connection) {
			transition(Registering)
			var registration *pb.RegisterWorkerResponse
			registration, err = client.RegisterWorker(attempt, request)
			if err == nil && (uuid.Validate(registration.GetSessionId()) != nil || uuid.Validate(registration.GetClusterId()) != nil) {
				err = status.Error(codes.DataLoss, "invalid registration response")
			}
			if err == nil {
				heartbeat = time.Duration(registration.GetHeartbeatIntervalSeconds()) * time.Second
				if heartbeat > time.Minute {
					cancel()
					logger.Warn("invalid controller heartbeat interval")
					return
				}
				session = registration.GetSessionId()
				a.resumable = registration.GetResumableTransfers()
				transition(Registered, "cluster_id", registration.GetClusterId(), "cpu_limit", a.Offer.CPU,
					"ram_limit_mib", a.Offer.MemoryMiB, "task_limit", a.MaxConcurrentTasks)
				if a.OnRegistered != nil {
					a.OnRegistered()
					if ctx.Err() != nil {
						cancel()
						return
					}
				}
			}
		} else {
			cause := attempt.Err()
			cancel()
			if cause == nil {
				return
			}
			err = status.FromContextError(cause).Err()
		}
		cancel()
		if err == nil {
			delay = initialBackoff
			err = a.whileRegistered(ctx, client, session, logger, heartbeat)
		}
		switch status.Code(err) {
		case codes.PermissionDenied, codes.Unauthenticated, codes.FailedPrecondition, codes.InvalidArgument:
			logger.Warn("worker authorization or session rejected", "code", status.Code(err).String())
			return
		}
		if ctx.Err() != nil {
			return
		}
		retryAfter := jitter(delay)
		transition(Reconnecting, "retry_in_ms", retryAfter.Milliseconds(), "registration_code", status.Code(err).String())
		if !wait(ctx, retryAfter) {
			return
		}
		delay = min(delay*2, maximumBackoff)
	}
}

func waitReady(ctx context.Context, conn *grpc.ClientConn) bool {
	conn.Connect()
	for ctx.Err() == nil {
		state := conn.GetState()
		if state == connectivity.Ready {
			return true
		}
		if state == connectivity.Shutdown {
			return false
		}
		if !conn.WaitForStateChange(ctx, state) {
			return false
		}
	}
	return false
}

// Equal jitter keeps each retry within the upper half of its backoff window.
func jitter(delay time.Duration) time.Duration {
	return delay/2 + rand.N(delay/2)
}

func wait(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

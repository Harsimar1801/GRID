package worker

import (
	"context"
	"log/slog"
	"runtime"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "grid.local/grid/gen/grid/v1"
)

// One stream and one acknowledgement per frame. A blocked exchange cancels
// the entire stream, causing the agent to back off and register a new session.
func (a *Agent) whileRegistered(parent context.Context, client pb.GridServiceClient, session string, logger *slog.Logger, heartbeatInterval time.Duration) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	if a.RuntimeInventory != nil {
		a.runtimeChanged = make(chan struct{}, 1)
		done := make(chan struct{})
		go func() { defer close(done); a.reportRuntimes(ctx, client, session, logger) }()
		defer func() { cancel(); <-done }()
	}
	stream, err := client.WorkerStream(ctx)
	if err != nil {
		return err
	}
	replies := make(chan error, 1)
	go func() {
		for seq := uint64(1); ; seq++ {
			reply, err := stream.Recv()
			if err == nil && reply.GetSequence() != seq {
				err = status.Error(codes.DataLoss, "bad acknowledgement")
			}
			select {
			case replies <- err:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()

	var sequence uint64
	send := func(message *pb.WorkerStreamRequest) error {
		sequence++
		message.WorkerId = a.Offer.WorkerID
		message.SessionId = session
		message.Sequence = sequence
		timeout := time.AfterFunc(5*time.Second, cancel)
		defer timeout.Stop()
		err := stream.Send(message)
		if err != nil && ctx.Err() != nil {
			return err
		}
		select {
		case replyErr := <-replies:
			if replyErr != nil {
				return replyErr
			}
			return err
		case <-ctx.Done():
			return status.Error(codes.DeadlineExceeded, "worker stream timed out")
		}
	}

	// Older controllers omit the interval and expect the original cadence.
	if heartbeatInterval == 0 {
		heartbeatInterval = 10 * time.Second
	}
	heartbeat := time.NewTicker(heartbeatInterval)
	defer heartbeat.Stop()
	interval := a.TelemetryInterval
	if interval <= 0 {
		interval = time.Minute
	}
	firstPowerSample := make(chan struct{})
	waitingForPower := a.Power.Enabled()
	if waitingForPower {
		interval = min(interval, 10*time.Second)
	} else {
		close(firstPowerSample)
	}
	var samples <-chan *pb.HardwareProfile
	if a.Hardware != nil || a.Power.Enabled() {
		// Hardware queries can block. Keep one sampler separate from stream I/O.
		ready := make(chan *pb.HardwareProfile)
		samples = ready
		stopped := make(chan struct{})
		go func() {
			defer close(stopped)
			for ctx.Err() == nil {
				var profile *pb.HardwareProfile
				if a.Hardware != nil {
					profile = a.Hardware.Sample(ctx)
				}
				if profile == nil {
					profile = &pb.HardwareProfile{OperatingSystem: runtime.GOOS, CpuArchitecture: runtime.GOARCH}
				}
				select {
				case ready <- profile:
				case <-ctx.Done():
					return
				}
				if !wait(ctx, interval) {
					return
				}
			}
		}()
		defer func() { cancel(); <-stopped }()
	}
	beat := func() error {
		return send(&pb.WorkerStreamRequest{Payload: &pb.WorkerStreamRequest_Heartbeat{Heartbeat: &pb.Heartbeat{}}})
	}
	if err := beat(); err != nil {
		return err
	}
	var work <-chan error
	if a.Executor != nil {
		done := make(chan struct{})
		failed := make(chan error, 1)
		work = failed
		go func() {
			defer close(done)
			// Keep the last observed restriction across reconnects and
			// wait for a fresh acknowledged observation on each session.
			select {
			case <-ctx.Done():
				failed <- ctx.Err()
			case <-firstPowerSample:
				failed <- a.poll(ctx, client, session, logger)
			}
		}()
		defer func() { cancel(); <-done }()
	}
	for {
		select {
		case err := <-work:
			return err
		case <-ctx.Done():
			return ctx.Err()
		case err := <-replies:
			if err == nil {
				return status.Error(codes.DataLoss, "unexpected acknowledgement")
			}
			return err
		case <-heartbeat.C:
			if err := beat(); err != nil {
				return err
			}
		case profile := <-samples:
			if ctx.Err() != nil {
				return ctx.Err()
			}
			profile.Limits = &pb.ContributionLimits{CpuSlots: a.Offer.CPU, MemoryMib: a.Offer.MemoryMiB, ConcurrentTasks: uint32(a.MaxConcurrentTasks)}
			prior := a.powerState()
			a.physicalPower = powerParticipation(a.Power, profile, a.physicalPower)
			next := trialPower(a.Power, a.physicalPower)
			profile.PowerParticipation = next
			if next != powerReady {
				a.power.Store(int32(next))
			}
			if err := send(&pb.WorkerStreamRequest{Payload: &pb.WorkerStreamRequest_Telemetry{Telemetry: profile}}); err != nil {
				return err
			}
			a.power.Store(int32(next))
			if waitingForPower {
				close(firstPowerSample)
				waitingForPower = false
			}
			if prior != next {
				logger.Info("worker power participation changed", "power_participation", next.String())
			}
			logger.Debug("worker telemetry accepted", "battery", profile.BatteryPercent, "charging", profile.Charging, "power", next.String(), "gpus", profile.Gpus)
		}
	}
}

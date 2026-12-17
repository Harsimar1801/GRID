package worker

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/monitor"
)

// The observation path must not block the subprocess, heartbeat or lease
// watchdog. Its only authority is to append to this running attempt.
func observeAttempt(parent context.Context, client pb.GridServiceClient, task *pb.Assignment, args []string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(parent)
	queue := make(chan monitor.Sample, 64)
	var dropped atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		var seq uint32
		batch := make([]*pb.ExecutionSample, 0, monitor.MaxSamples)
		tick := time.NewTicker(150 * time.Millisecond)
		defer tick.Stop()
		for {
			closing := false
			select {
			case <-ctx.Done():
				return
			case sample, ok := <-queue:
				if ok {
					batch = append(batch, &pb.ExecutionSample{Kind: sample.Kind, Stage: sample.Stage, Text: sample.Text, ExitCode: sample.Exit, CpuUsec: sample.CPU, MemoryBytes: sample.Memory, ElapsedUsec: sample.Elapsed})
					if len(batch) < monitor.MaxSamples {
						continue
					}
				} else {
					closing = true
				}
			case <-tick.C:
			}
			if len(batch) < monitor.MaxSamples && dropped.Swap(false) {
				batch = append(batch, &pb.ExecutionSample{Kind: "status", Stage: "run", Text: "output_truncated"})
			}
			if len(batch) > 0 {
				seq++
				if seq > monitor.MaxBatches {
					return
				}
				req := &pb.ReportRequest{TaskId: task.TaskId, LeaseId: task.LeaseId, AttemptId: task.AttemptId, FencingToken: task.FencingToken,
					Outcome: &pb.ReportRequest_ExecutionUpdate{ExecutionUpdate: &pb.ExecutionUpdate{Sequence: seq, Samples: batch}}}
				if !sendObservations(ctx, client, req) {
					return
				}
				batch = make([]*pb.ExecutionSample, 0, monitor.MaxSamples)
			}
			if closing {
				return
			}
		}
	}()
	work := monitor.Observe(parent, func(s monitor.Sample) {
		if s.Kind == "usage" {
			slog.Debug("execution usage", "task_id", task.TaskId, "attempt_id", task.AttemptId,
				"stage", s.Stage, "cpu_usec", s.CPU, "memory_bytes", s.Memory)
		}
		if s.Kind == "stdout" || s.Kind == "stderr" {
			// Leave room for stage, usage and exit events during a log burst.
			if len(queue) >= cap(queue)-8 {
				dropped.Store(true)
				return
			}
			s.Text = monitor.Redact(s.Text, args...)
		}
		select {
		case queue <- s:
		default:
			dropped.Store(true)
		}
	})
	// Once all runner writers have returned, make a bounded effort to flush
	// before committing the result. Never retry an old lease in a new session.
	finish := sync.OnceFunc(func() {
		close(queue)
		select {
		case <-done:
		case <-time.After(600 * time.Millisecond):
		}
		cancel()
		<-done
	})
	monitor.Status(work, "prepare", "starting")
	return work, finish
}

func sendObservations(ctx context.Context, client pb.GridServiceClient, r *pb.ReportRequest) bool {
	for i := range 3 {
		if i > 0 && !wait(ctx, time.Duration(i)*75*time.Millisecond) {
			return false
		}
		call, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
		_, err := client.Report(call, r)
		cancel()
		if err == nil {
			return true
		}
		if status.Code(err) != codes.Unavailable && status.Code(err) != codes.DeadlineExceeded {
			return false
		}
	}
	return false
}

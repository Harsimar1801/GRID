package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"syscall"

	"grid.local/grid/internal/config"
	"grid.local/grid/internal/hardware"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/transport"
	"grid.local/grid/internal/worker"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--desktop" {
		if !desktop(os.Stdin, os.Stdout) {
			os.Exit(1)
		}
		return
	}
	c, err := config.Load("worker")
	if err != nil {
		slog.Error("configuration", "error", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch {
	case len(os.Args) == 2 && os.Args[1] == "--cleanup":
		err = cleanup(ctx, c)
	case len(os.Args) == 1:
		err = run(ctx, c)
	default:
		err = fmt.Errorf("usage: worker [--desktop|--cleanup]")
	}
	if err != nil {
		slog.Error("worker startup failed", "error", err)
		os.Exit(1)
	}
}

func cleanup(ctx context.Context, c config.Config) error {
	if c.ExecutionImageID == "" || c.WorkerStateDir == "" || c.Offer.WorkerID == "" {
		return fmt.Errorf("cleanup requires the original execution profile, worker ID and image pin")
	}
	return sandbox.CleanupProfile(ctx, c.WorkerStateDir, c.Offer.WorkerID)
}

func run(ctx context.Context, c config.Config) error {
	return runAgent(ctx, c, nil)
}

func runAgent(ctx context.Context, c config.Config, enrolled func()) error {
	if !c.Participate {
		slog.Info("worker lifecycle", "state", worker.Disabled)
		return nil
	}
	if ctx.Err() != nil {
		return nil
	}
	if c.Offer.WorkerID == "" {
		id, err := worker.Identity(c.WorkerStateDir)
		if err != nil {
			return fmt.Errorf("load worker identity: %w", err)
		}
		c.Offer.WorkerID = id
	}
	runtime.GOMAXPROCS(min(runtime.GOMAXPROCS(0), int(c.Offer.CPU)))
	debug.SetMemoryLimit(int64(c.Offer.MemoryMiB) << 20)
	conn, err := transport.DialWorker(c)
	if err != nil {
		return fmt.Errorf("create controller connection: %w", err)
	}
	defer conn.Close()
	storagePath := c.WorkerStateDir
	if storagePath == "" {
		storagePath = "."
	}
	agent := worker.Agent{OnRegistered: enrolled, Connection: conn, Offer: c.Offer, MaxConcurrentTasks: c.MaxConcurrentTasks,
		Hardware: hardware.New(storagePath), TelemetryInterval: c.TelemetryInterval, Power: c.Power}
	if c.ExecutionImageID != "" {
		executor, err := sandbox.NewProfile(ctx, c.ExecutionImageID, c.Offer.CPU, c.Offer.MemoryMiB, c.MaxConcurrentTasks, c.WorkerStateDir, c.Offer.WorkerID)
		if err != nil {
			return err
		}
		defer executor.Close()
		agent.StageDir = executor.StageDir()
		agent.Executor = executor
		agent.ExecutionTimeout = c.ExecutionTimeout
		slog.Info("isolated execution enabled", "cpu_slots", 1, "memory_mib", c.Offer.MemoryMiB, "tasks", 1, "timeout", c.ExecutionTimeout)
	}
	agent.Run(ctx)
	return nil
}

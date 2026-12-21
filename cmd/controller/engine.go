package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/config"
	"grid.local/grid/internal/controller"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/ingest"
	"grid.local/grid/internal/notify"
	"grid.local/grid/internal/postgres"
	"grid.local/grid/internal/recovery"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/storage"
	"grid.local/grid/internal/tailnet"
	"grid.local/grid/internal/transport"
	"grid.local/grid/internal/workload/dataset"
)

type endpoints struct{ RPC, HTTP string }

// run owns every resource for one lifetime. Both listeners must bind before
// serving. A failed start rolls back local resources, never durable work.
func run(ctx context.Context, c config.Config, migrateOnly bool, started func(endpoints)) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if c.TailscaleWorkers && !migrateOnly {
		host, _, _ := net.SplitHostPort(c.RPC)
		if err := tailnet.RequireLocal(ctx, host); err != nil {
			return err
		}
	}
	initCtx, finish := context.WithTimeout(ctx, 15*time.Second)
	defer finish()
	pool, err := pgxpool.New(initCtx, c.Database)
	if err != nil {
		return errors.New("invalid database configuration")
	}
	defer pool.Close()
	if err := postgres.Migrate(initCtx, pool); err != nil {
		return errors.New("connect or migrate PostgreSQL failed")
	}
	if migrateOnly {
		slog.Info("migrations applied")
		return nil
	}
	store := postgres.Store{Pool: pool}
	cluster, err := store.Cluster(initCtx)
	if err != nil {
		return errors.New("cluster registry unavailable")
	}
	finish()

	var lc net.ListenConfig
	rpcListener, err := lc.Listen(ctx, "tcp", c.RPC)
	if err != nil {
		return errors.New("bind gRPC failed")
	}
	defer rpcListener.Close()
	httpListener, err := lc.Listen(ctx, "tcp", c.HTTP)
	if err != nil {
		return errors.New("bind HTTP failed")
	}
	defer httpListener.Close()
	if ctx.Err() != nil {
		return ctx.Err()
	}

	cache := notify.Connect(c.Redis)
	if cache != nil {
		defer cache.Close()
	}
	background, stop := context.WithCancel(ctx)
	defer stop()
	wake := func() { notify.Publish(background, cache) }
	srv := &controller.Server{Reviews: store, Project: c.Project, PythonApproval: c.PythonApproval, NativeApproval: c.NativeApproval, JavaApproval: c.JavaApproval, BuildApproval: c.BuildApproval, VideoApproval: c.VideoApproval, RenderApproval: c.RenderApproval, ScientificApproval: c.ScientificApproval, RuntimeProfiles: c.RuntimeProfiles, Jobs: store, Adapter: dataset.Lines{}, Scheduler: scheduler.Scheduler{Queue: store, LeaseSeconds: c.LeaseSeconds}, Wake: wake}
	if c.Scheduling.Strategy != "" {
		if !c.Scheduling.Valid() {
			return errors.New("invalid scheduling policy")
		}
		srv.Scheduler.Queue = postgres.AdaptiveQueue{Store: store, Policy: c.Scheduling}
		slog.Info("scheduler configured", "strategy", c.Scheduling.Strategy)
	}
	if c.Objects.Address != "" {
		objects, err := storage.Connect(c.Objects)
		if err != nil {
			return errors.New("invalid dataset object storage configuration")
		}
		srv.Datasets = ingest.New(store, objects, c.DatasetMaxFile, c.DatasetQuota)
		srv.ArtifactQuota, srv.ArtifactRetention = c.ArtifactQuota, c.ArtifactRetention
	}
	srv.Draining = background.Done()
	defer srv.CloseUploads()
	rpc, err := transport.Server(c)
	if err != nil {
		return err
	}
	if c.Health == (execution.HealthPolicy{}) {
		c.Health = execution.DefaultHealth()
	}
	ttl := c.Scheduling.TelemetryTTL
	if ttl == 0 {
		ttl = scheduler.Defaults().TelemetryTTL
	}
	configure, done := context.WithTimeout(ctx, 5*time.Second)
	err = store.ConfigureHealth(configure, c.Health, ttl)
	if err == nil && c.Scheduling.Strategy != "" {
		err = store.ConfigureElastic(configure, c.Scheduling.Elastic)
	}
	done()
	if err != nil {
		return errors.New("configure worker health or balancing failed")
	}
	srv.HeartbeatInterval = c.Health.Interval
	srv.PollWindow = c.Scheduling.PollWindow
	refresh := make(chan struct{}, 1)
	srv.RefreshETA = func() {
		select {
		case refresh <- struct{}{}:
		default:
		}
	}
	pb.RegisterGridServiceServer(rpc, srv)
	var ready atomic.Bool
	web := &http.Server{
		Handler:           srv.HTTP(c.Token, ready.Load),
		ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 6 * time.Second,
		WriteTimeout: 12 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10,
	}
	trackUnstartedHTTP(web)
	var wg sync.WaitGroup
	if cache != nil {
		srv.ReadyHints = &controller.Changes{}
		wg.Go(func() { notify.Listen(background, cache, srv.ReadyHints.Publish) })
	}
	errs := make(chan error, 2)
	wg.Go(func() { errs <- rpc.Serve(rpcListener) })
	wg.Go(func() { errs <- web.Serve(httpListener) })
	wg.Go(func() { store.ListenConsole(background, cluster.ID, srv.Changes.Publish) })
	wg.Go(func() { store.MonitorHealth(background) })
	wg.Go(func() { store.MonitorExecutionRetention(background) })
	if srv.Datasets != nil {
		wg.Go(func() { srv.Datasets.MonitorCleanup(background) })
		wg.Go(func() { store.MonitorArtifacts(background, srv.Datasets.Objects) })
	}
	wg.Go(func() { store.MonitorCheckpoints(background, c.CheckpointRetention) })
	wg.Go(func() { store.MonitorETA(background, srv.PollWindow, refresh) })
	wg.Go(func() { recovery.Run(background, store, wake) })
	addresses := endpoints{rpcListener.Addr().String(), httpListener.Addr().String()}
	ready.Store(true)
	slog.Info("controller ready", "cluster_id", cluster.ID, "rpc", addresses.RPC, "http", addresses.HTTP)
	if started != nil {
		started(addresses)
	}

	var cause error
	select {
	case <-ctx.Done():
	case err := <-errs:
		slog.Error("listener stopped unexpectedly", "error", err)
		cause = errors.New("listener stopped unexpectedly")
	}
	ready.Store(false)
	stop()
	slog.Info("controller draining", "timeout", c.ShutdownTimeout)
	err = drain(web, rpc, c.ShutdownTimeout)
	wg.Wait()
	slog.Info("controller stopped", "cluster_id", cluster.ID, "forced", err != nil)
	return errors.Join(cause, err)
}

// A client can dial speculatively and never send its first request.
// net/http otherwise waits for the header timeout during Shutdown,
// potentially exhausting the grace period for unrelated gRPC reports.
// Only track sockets that have never finished their first HTTP header.
func trackUnstartedHTTP(web *http.Server) {
	var mu sync.Mutex
	waiting := make(map[net.Conn]struct{})
	closing := false
	web.ConnState = func(c net.Conn, state http.ConnState) {
		mu.Lock()
		defer mu.Unlock()
		if state != http.StateNew {
			delete(waiting, c)
			return
		}
		if closing {
			_ = c.Close()
			return
		}
		waiting[c] = struct{}{}
	}
	web.RegisterOnShutdown(func() {
		mu.Lock()
		defer mu.Unlock()
		closing = true
		for c := range waiting {
			_ = c.Close()
		}
		clear(waiting)
	})
}

// Stop accepting new HTTP and RPC requests concurrently. Leave the database
// available to in-flight transactions until both transports have stopped.
func drain(web *http.Server, rpc *grpc.Server, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	done := make(chan struct{})
	go func() { rpc.GracefulStop(); close(done) }()
	err := web.Shutdown(ctx)
	if err != nil {
		_ = web.Close()
	}
	select {
	case <-done:
	case <-ctx.Done():
		rpc.Stop()
		<-done
		return ctx.Err()
	}
	return err
}

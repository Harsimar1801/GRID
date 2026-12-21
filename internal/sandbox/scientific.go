package sandbox

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"sync/atomic"
	"time"

	"grid.local/grid/internal/checkpoint"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/workload/renderjob"
	"grid.local/grid/internal/workload/sciencejob"
)

//go:embed scientific_runner.py
var scientificRunner string

type Scientific struct {
	Cache     *RuntimeCache
	Approval  *sciencejob.Approval
	GPU       string
	qualified atomic.Bool
}

func (s *Scientific) Ready(ctx context.Context) bool {
	a := s.Approval
	if s.Cache == nil || !a.Valid() || !s.Cache.profileReady(ctx, runtimeprofile.Scientific, a.Image, a.Version) {
		return false
	}
	if a.Device != "cuda" || s.qualified.Load() {
		return true
	}
	if !renderjob.GPUDevice(s.GPU) {
		return false
	}
	fixture := *a
	fixture.Parallel = nil
	fixture.Seconds = min(fixture.Seconds, 15)
	fixture.Operation = sciencejob.Operation{Multiply: &sciencejob.Multiply{Left: [][]float64{{2}}, Right: [][]float64{{3}}}}
	probe := &Scientific{Cache: s.Cache, Approval: &fixture, GPU: s.GPU}
	probe.qualified.Store(true)
	// Qualify without reporting workload events or running the approved inputs.
	_, err := probe.Execute(ctx)
	s.qualified.Store(err == nil)
	return err == nil
}

func (s *Scientific) LocallyEligible() bool {
	return s.Approval.Valid() && (s.Approval.Device != "cuda" || s.qualified.Load())
}

func (s *Scientific) ForShard(a *sciencejob.Approval) *Scientific {
	shard := &Scientific{Cache: s.Cache, Approval: a, GPU: s.GPU}
	shard.qualified.Store(s.qualified.Load())
	return shard
}

func scientificArgs(name string, a *sciencejob.Approval, gpu string) []string {
	processes := "1"
	if a.Device == "cuda" && renderjob.GPUDevice(gpu) {
		processes = "32"
	}
	args := isolationArgs(name, fmt.Sprintf("%d.%02d", a.CPU/100, a.CPU%100), fmt.Sprintf("%dm", a.RAM), processes)
	if processes == "32" {
		args = append(args, "--gpus", "device="+gpu, "--env", "NVIDIA_DRIVER_CAPABILITIES=compute,utility")
	}
	return append(args,
		"--rm", "--interactive", "--workdir=/output", "--entrypoint=/usr/bin/env", a.Image, "-i",
		"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=/tmp", "TMPDIR=/tmp",
		"OPENBLAS_NUM_THREADS=1", "OMP_NUM_THREADS=1", "OMP_THREAD_LIMIT=1", "MKL_NUM_THREADS=1", "BLIS_NUM_THREADS=1", "NUMEXPR_NUM_THREADS=1",
		"python3", "-I", "-B", "-c", monitorRunner+"\n"+scientificRunner)
}

func (s *Scientific) Execute(parent context.Context) (raw []byte, err error) {
	return s.Resume(parent, nil, nil)
}

func (s *Scientific) Resume(parent context.Context, prefix *checkpoint.Simulation, save func(context.Context, checkpoint.Simulation) error) (raw []byte, err error) {
	a := s.Approval
	if s.Cache == nil || !s.LocallyEligible() || a.Device == "cuda" && !renderjob.GPUDevice(s.GPU) || prefix != nil && !a.Compatible(*prefix) {
		return nil, ErrApproval
	}
	ctx, cancel := context.WithTimeout(parent, time.Duration(a.Seconds)*time.Second)
	defer cancel()
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	profile, ok := s.Cache.registry.Find(runtimeprofile.Scientific)
	if !ok || profile.ImageID != a.Image {
		return nil, ErrApproval
	}
	unlock, err := s.Cache.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	records, used, err := s.Cache.receipts()
	if err != nil {
		return nil, err
	}
	rec := records[profile.Kind]
	if rec.Status != runtimeprofile.Ready || rec.Profile != profile || rec.Version != a.Version || used > s.Cache.limit {
		return nil, ErrApproval
	}
	engine, closeEngine, err := s.Cache.docker()
	if err != nil {
		return nil, err
	}
	defer closeEngine()
	img, err := engine.inspect(ctx, rec.Tag)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	if !verifiedRuntimeImage(img, profile) || img.Size != rec.Size {
		return nil, ErrRuntimeImageMismatch
	}
	d, ok := engine.(runtimeDocker)
	if !ok {
		return nil, ErrRuntime
	}
	if err = d.docker.checkLimits(ctx, d.config); err != nil {
		return nil, err
	}

	// The profile lock excludes preparation and cleanup. Reuse its reserved
	// container name so the existing owner cleanup can recover interrupted runs.
	name := probeName(rec.Tag)
	defer func() {
		if !d.removeProbe(name) {
			err = errors.Join(err, ErrCleanup)
		}
		if errors.Is(err, ErrCleanup) {
			rec.Status, rec.Version = runtimeprofile.Failed, ""
			err = errors.Join(err, s.Cache.save(rec))
		}
	}()
	if !d.removeProbe(name) {
		return nil, ErrCleanup
	}
	input := map[string]any{"version": a.Version, "approval": a.ID(), "operation": a.Operation}
	if a.Device == "cuda" {
		input["device"] = "cuda"
	}
	if a.Offset() != 0 {
		input["offset"] = a.Offset()
	}
	if prefix != nil {
		input["completed"], input["hits"] = prefix.Samples, prefix.Hits
	}
	if save != nil && a.Checkpointable() {
		input["interval"] = sciencejob.Interval
	}
	request, err := json.Marshal(input)
	if err != nil {
		return nil, ErrApproval
	}
	if err = d.createIsolated(ctx, scientificArgs(name, a, s.GPU)); err != nil {
		return nil, err
	}
	if err = enterRuntimeStage(ctx, "run"); err != nil {
		return nil, err
	}
	stdout := &capture{limit: sciencejob.MaxResult}
	cmd := d.docker.command(ctx, d.config, "start", "--attach", "--interactive", name)
	cmd.Stdin, cmd.Stdout = bytes.NewReader(request), stdout
	feed := follow(ctx, "run")
	if save != nil && a.Checkpointable() {
		feed.checkpoint = func(samples, hits uint32) error {
			err := save(ctx, checkpoint.Simulation{Version: sciencejob.ProgressVersion, Samples: samples, Hits: hits})
			if err != nil {
				cancel()
			}
			return err
		}
	}
	cmd.Stderr = feed
	runErr := cmd.Run()
	feed.finish()
	if feed.checkpointErr != nil {
		return nil, feed.checkpointErr
	}
	if ctx.Err() == nil && cmd.ProcessState != nil {
		stageExit(ctx, "run", cmd.ProcessState.ExitCode())
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	var exit *exec.ExitError
	if errors.As(runErr, &exit) && exit.ExitCode() == 2 {
		return nil, sciencejob.ErrInvalid
	}
	if runErr != nil || stdout.overflow {
		return nil, ErrLaunch
	}
	raw = stdout.buf.Bytes()
	if _, err = a.Verify(raw); err != nil {
		return nil, err
	}
	return raw, nil
}

package sandbox

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/workload/renderjob"
)

//go:embed blender_scene.py
var blenderScene string

//go:embed blender_runner.py
var blenderRunner string

type Render struct {
	Cache     *RuntimeCache
	Approval  *renderjob.Approval
	GPU       string
	ScenePath string
	qualified atomic.Bool
}

func renderName(tag string) string { return "grid-render-" + strings.TrimPrefix(tag, cacheTagPrefix) }
func (r *Render) LocallyEligible() bool {
	return r.Approval.Valid() && r.Approval.Placement.Local() && (r.Approval.Device != "cuda" || r.qualified.Load())
}
func (r *Render) Ready(ctx context.Context) bool {
	a := r.Approval
	if r.Cache == nil || !a.Valid() || !a.Placement.Local() || !r.Cache.profileReady(ctx, runtimeprofile.Blender, a.Image, a.Version) {
		return false
	}
	if a.Device != "cuda" {
		return true
	}
	if !renderjob.GPUDevice(r.GPU) {
		return false
	}
	if r.qualified.Load() {
		return true
	}
	raw, err := r.render(ctx, 1, 2, 16, 16, 1, true)
	proof := renderjob.Result{First: 1, End: 2, Width: 16, Height: 16, Archive: raw}
	ok := err == nil && proof.Visit(func(int, []byte) error { return nil }) == nil
	r.qualified.Store(ok)
	return ok
}

func (r *Render) Execute(ctx context.Context, index, count int, read DependencyReader) ([]byte, error) {
	a := r.Approval
	if !r.LocallyEligible() {
		return nil, ErrApproval
	}
	first, end, ok := a.Range(index, count)
	if !ok {
		return nil, renderjob.ErrInvalid
	}
	var archive []byte
	var err error
	if count > 1 && index == count {
		if read == nil {
			return nil, ErrApproval
		}
		if err = enterRuntimeStage(ctx, "run"); err != nil {
			return nil, err
		}
		joined, err := a.Join(count, func(i int) ([]byte, error) { return read(ctx, i) })
		if err != nil {
			return nil, err
		}
		return a.Result(index, count, joined.Archive)
	} else {
		archive, err = r.render(ctx, first, end, a.Width, a.Height, a.Samples, false)
		if err == nil {
			archive, err = renderjob.Canonical(renderjob.Result{First: first, End: end, Width: a.Width, Height: a.Height, Archive: archive})
		}
	}
	if err != nil {
		return nil, err
	}
	raw, err := a.Result(index, count, archive)
	if err != nil {
		return nil, err
	}
	if _, err = a.Verify(index, count, raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (r *Render) render(parent context.Context, first, end, width, height, samples int, fixture bool) (raw []byte, err error) {
	a := r.Approval
	ctx, cancel := context.WithTimeout(parent, time.Duration(a.Seconds)*time.Second)
	defer cancel()
	profile, ok := r.Cache.registry.Find(runtimeprofile.Blender)
	if !ok || profile.ImageID != a.Image {
		return nil, ErrApproval
	}
	unlock, err := r.Cache.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	receipts, used, err := r.Cache.receipts()
	if err != nil {
		return nil, err
	}
	rec := receipts[profile.Kind]
	if rec.Status != runtimeprofile.Ready || rec.Profile != profile || rec.Version != a.Version || used > r.Cache.limit {
		return nil, ErrApproval
	}
	engine, closeEngine, err := r.Cache.docker()
	if err != nil {
		return nil, err
	}
	defer closeEngine()
	img, err := engine.inspect(ctx, rec.Tag)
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
	name := renderName(rec.Tag)
	defer func() {
		if !d.removeProbe(name) {
			err = errors.Join(err, ErrCleanup)
		}
		if errors.Is(err, ErrCleanup) {
			rec.Status, rec.Version = runtimeprofile.Failed, ""
			err = errors.Join(err, r.Cache.save(rec))
		}
	}()
	if !d.removeProbe(name) {
		return nil, ErrCleanup
	}
	args := isolationArgs(name, fmt.Sprintf("%d.%02d", a.CPU/100, a.CPU%100), fmt.Sprintf("%dm", a.RAM), "128")
	sceneMode := "fixture"
	if !fixture && a.Scene != renderjob.Scene {
		dir, e := os.MkdirTemp("", "grid-blender-")
		if e != nil {
			return nil, ErrLaunch
		}
		defer os.RemoveAll(dir)
		scene := filepath.Join(dir, "scene.blend")
		if strings.ContainsAny(scene, ",\"\r\n") {
			return nil, ErrLaunch
		}
		if e = stageBlend(r.ScenePath, scene, a.Scene); e != nil {
			return nil, e
		}
		sceneMode = "approved"
		args = append(args, "--mount", "type=bind,source="+scene+",target=/input/scene.blend,readonly")
	}
	device := "cpu"
	if a.Device == "cuda" {
		if !renderjob.GPUDevice(r.GPU) {
			return nil, ErrApproval
		}
		args = append(args, "--gpus", "device="+r.GPU, "--env", "NVIDIA_DRIVER_CAPABILITIES=compute,utility")
		device = "cuda"
	}
	args = append(args, "--rm", "--workdir=/output", "--entrypoint=/usr/bin/env", a.Image, "-i",
		"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=/tmp", "TMPDIR=/tmp", "OMP_NUM_THREADS=1", "OPENBLAS_NUM_THREADS=1",
		"python3", "-I", "-S", "-B", "-c", blenderRunner, blenderScene, strconv.Itoa(first), strconv.Itoa(end), strconv.Itoa(width),
		strconv.Itoa(height), strconv.Itoa(samples), device, sceneMode)
	if err = d.createIsolated(ctx, args); err != nil {
		return nil, err
	}
	if err = enterRuntimeStage(ctx, "run"); err != nil {
		return nil, err
	}
	stdout, stderr := &capture{limit: renderjob.MaxArchive}, follow(ctx, "run")
	cmd := d.docker.command(ctx, d.config, "start", "--attach", name)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	e := cmd.Run()
	stderr.finish()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if e != nil || stdout.overflow {
		r.qualified.Store(false)
		return nil, ErrLaunch
	}
	return []byte(stdout.String()), nil
}

func stageBlend(source, target, want string) error {
	info, e := os.Lstat(source)
	if e != nil || !info.Mode().IsRegular() || info.Size() < 12 || info.Size() > renderjob.MaxScene {
		return ErrApproval
	}
	r, e := os.Open(source)
	if e != nil {
		return ErrApproval
	}
	defer r.Close()
	f, e := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if e != nil {
		return ErrLaunch
	}
	hash := sha256.New()
	n, e := io.Copy(io.MultiWriter(f, hash), io.LimitReader(r, renderjob.MaxScene+1))
	closeErr := f.Close()
	if e != nil || closeErr != nil || n != info.Size() || fmt.Sprintf("%x", hash.Sum(nil)) != want {
		return ErrApproval
	}
	return nil
}

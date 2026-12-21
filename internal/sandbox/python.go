package sandbox

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"grid.local/grid/internal/monitor"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/workload/pythonjob"
)

//go:embed python_runner.py
var pythonRunner string

func pythonName(tag string) string { return "grid-python-" + strings.TrimPrefix(tag, cacheTagPrefix) }

type Python struct {
	Cache    *RuntimeCache
	Approval *pythonjob.Approval
	Bundle   string
}

func (p *Python) Execute(ctx context.Context, stage Stage) (result []byte, err error) {
	a := p.Approval
	if p.Cache == nil || a == nil || p.Bundle == "" || stage == nil {
		return nil, ErrApproval
	}
	profile, ok := p.Cache.registry.Find(runtimeprofile.Python)
	if !ok || profile.ImageID != a.Image {
		return nil, ErrApproval
	}
	if _, err := pythonjob.Parse(a.Bytes()); err != nil {
		return nil, ErrApproval
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(a.Seconds)*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "grid-python-")
	if err != nil {
		return nil, ErrLaunch
	}
	defer func() {
		if os.RemoveAll(dir) != nil {
			err = errors.Join(err, ErrCleanup)
		}
	}()
	if strings.ContainsAny(dir, ",\"\r\n") {
		return nil, ErrLaunch
	}
	zipPath := filepath.Join(dir, "project.zip")
	manifest, err := stageProjectBundle(p.Bundle, zipPath, a.Package)
	if err != nil || manifest.Runtime != runtimeprofile.Python || !manifest.Parallel.Matches(a.Parallel) || (a.Parallel != nil) != (len(taskEnvironment(ctx)) > 0) {
		return nil, ErrApproval
	}
	unlock, err := p.Cache.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	records, used, err := p.Cache.receipts()
	if err != nil {
		return nil, err
	}
	rec := records[runtimeprofile.Python]
	if rec.Status != runtimeprofile.Ready || rec.Profile != profile || rec.Version != a.Version || used > p.Cache.limit {
		return nil, ErrApproval
	}
	monitor.Status(ctx, "prepare", "checking_dependencies")
	key, _ := dependencyKey(rec, manifest.Dependencies)
	receipt, err := os.Lstat(filepath.Join(p.Cache.dir, "dependency-"+key))
	if err != nil || !receipt.Mode().IsRegular() {
		return nil, ErrApproval
	}
	monitor.Dependency(ctx, "Verified offline Python dependency receipt")
	engine, closeEngine, err := p.Cache.docker()
	if err != nil {
		return nil, err
	}
	defer closeEngine()
	img, err := engine.inspect(ctx, rec.Tag)
	if err != nil {
		return nil, err
	}
	if !verifiedRuntimeImage(img, rec.Profile) || img.Size != rec.Size {
		return nil, ErrRuntimeImageMismatch
	}
	d, ok := engine.(runtimeDocker)
	if !ok {
		return nil, ErrRuntime
	}
	if err = d.docker.checkLimits(ctx, d.config); err != nil {
		return nil, err
	}
	// Separate names from version probes. Keep the name stable for cleanup
	// after an agent crash and check for an orphan before launching.
	name := pythonName(rec.Tag)
	defer func() {
		if !d.removeProbe(name) {
			err = errors.Join(err, ErrCleanup)
		}
		if errors.Is(err, ErrCleanup) {
			rec.Status, rec.Version = runtimeprofile.Failed, ""
			err = errors.Join(err, p.Cache.save(rec))
		}
	}()
	if !d.removeProbe(name) {
		return nil, ErrCleanup
	}
	// Verify local execution prerequisites before requesting any dataset bytes.
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	inputPath := filepath.Join(dir, "dataset")
	input, err := os.OpenFile(inputPath, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0644)
	if err != nil {
		return nil, ErrLaunch
	}
	defer input.Close()
	if err = stage(input); err != nil {
		return nil, err
	}
	if _, err = input.Seek(0, io.SeekStart); err != nil {
		return nil, ErrLaunch
	}
	n, hash, err := projectbundle.Stage(io.Discard, input)
	if err != nil || n > pythonjob.MaxInput || a.Parallel == nil && hash != a.Input || a.Parallel != nil && n != 0 {
		return nil, ErrApproval
	}
	if err = input.Close(); err != nil {
		return nil, ErrLaunch
	}
	args := append(isolationArgs(name, fmt.Sprintf("%d.%02d", a.CPU/100, a.CPU%100), fmt.Sprintf("%dm", a.RAM), "32"),
		"--rm", "--workdir=/output",
		"--tmpfs", "/project:rw,noexec,nosuid,nodev,size=64m,mode=0700,uid=65532,gid=65532",
		"--mount", "type=bind,source="+zipPath+",target=/input/project.zip,readonly",
		"--mount", "type=bind,source="+inputPath+",target=/input/dataset,readonly",
		"--entrypoint=/usr/bin/env", a.Image, "-i", "PATH=/usr/local/bin:/usr/bin:/bin", "HOME=/tmp", "TMPDIR=/tmp")
	for _, name := range []string{"GRID_TASK_ID", "GRID_TASK_PARAMETER", "GRID_TASK_PARENTS"} {
		if value, ok := taskEnvironment(ctx)[name]; ok {
			args = append(args, name+"="+value)
		}
	}
	args = append(args, "python3", "-I", "-S", "-B", "-c", monitorRunner+"\n"+pythonRunner, manifest.EntryPoint)
	args = append(args, a.Args...)
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = d.createIsolated(ctx, args); err != nil {
		return nil, err
	}
	if err = enterRuntimeStage(ctx, "run"); err != nil {
		return nil, err
	}
	stdout, stderr := &capture{limit: pythonjob.MaxResult}, follow(ctx, "run")
	cmd := d.docker.command(ctx, d.config, "start", "--attach", name)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	runErr := cmd.Run()
	stderr.finish()
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if runErr != nil || stdout.overflow {
		return nil, ErrLaunch
	}
	report, err := pythonjob.ParseResult([]byte(stdout.String()))
	if err != nil {
		return nil, ErrLaunch
	}
	stageExit(ctx, "run", report.Exit)
	report.Stdout = safeLog(report.Stdout, a.Args...)
	report.Stderr = safeLog(report.Stderr, a.Args...)
	return json.Marshal(report)
}

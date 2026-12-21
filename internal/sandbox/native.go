package sandbox

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/workload/buildjob"
	"grid.local/grid/internal/workload/nativejob"
)

//go:embed native_runner.py
var nativeRunner string

type Native struct {
	Cache    *RuntimeCache
	Approval *nativejob.Approval
	Bundle   string
}

func nativeName(tag, stage string) string {
	return "grid-native-" + stage + "-" + strings.TrimPrefix(tag, cacheTagPrefix)
}

type buildLimits struct {
	image    string
	cpu, ram int
}

type nativeStage struct {
	Stage   string            `json:"stage"`
	Command []string          `json:"command,omitempty"`
	Inputs  []string          `json:"inputs,omitempty"`
	Digest  string            `json:"digest,omitempty"`
	Objects int               `json:"objects,omitempty"`
	Task    map[string]string `json:"task,omitempty"`
}

func (p *Native) Execute(ctx context.Context) ([]byte, error) {
	return p.execute(ctx, nil, nil)
}

type GraphPosition struct{ Index, Count int }
type DependencyReader func(context.Context, int) ([]byte, error)

func (p *Native) ExecuteGraph(ctx context.Context, index, count int, read DependencyReader) ([]byte, error) {
	if !p.Approval.Valid() || count < 2 || count != len(p.Approval.Units) || index < 0 || index > count || index == count && read == nil {
		return nil, ErrApproval
	}
	return p.execute(ctx, &GraphPosition{index, count}, read)
}

func (p *Native) execute(ctx context.Context, node *GraphPosition, read DependencyReader) (raw []byte, err error) {
	a := p.Approval
	if p.Cache == nil || a == nil || !a.Valid() || p.Bundle == "" {
		return nil, ErrApproval
	}
	profile, ok := p.Cache.registry.Find(a.Compiler)
	if !ok || profile.ImageID != a.Image {
		return nil, ErrApproval
	}
	dir, err := os.MkdirTemp("", "grid-native-")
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
	archivePath := filepath.Join(dir, "project.zip")
	manifest, err := stageProjectBundle(p.Bundle, archivePath, a.Package)
	if err != nil {
		return nil, err
	}
	if !manifest.Parallel.Matches(a.Parallel) || (a.Parallel != nil) != (len(taskEnvironment(ctx)) > 0) {
		return nil, ErrApproval
	}
	command, err := a.BuildCommand(manifest)
	if err != nil {
		return nil, err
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
	rec := records[a.Compiler]
	if rec.Status != runtimeprofile.Ready || rec.Profile != profile || rec.Version != a.Version || used > p.Cache.limit {
		return nil, ErrApproval
	}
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
	defer func() {
		if errors.Is(err, ErrCleanup) {
			rec.Status, rec.Version = runtimeprofile.Failed, ""
			err = errors.Join(err, p.Cache.save(rec))
		}
	}()
	for _, stage := range []string{"compile", "run"} {
		if !d.removeProbe(nativeName(rec.Tag, stage)) {
			return nil, ErrCleanup
		}
	}

	build := nativeStage{Stage: "compile", Command: command}
	artifactPath := ""
	if node != nil {
		if !a.UnitsMatch(manifest) {
			return nil, ErrApproval
		}
		prefix := command[: len(command)-len(manifest.Sources) : len(command)-len(manifest.Sources)]
		if node.Index < node.Count {
			return p.compileUnit(ctx, d, rec, archivePath, prefix, node.Index)
		}
		build, artifactPath, err = p.linkInputs(ctx, dir, prefix, *node, read)
		if err != nil {
			return nil, err
		}
	}
	payload, err := d.runBuildStage(ctx, buildLimits{a.Image, a.CPU, a.RAM}, nativeName(rec.Tag, "compile"), archivePath, artifactPath, true, a.Adapter, build, a.BuildSeconds)
	if err != nil {
		return nil, err
	}
	report, err := nativejob.ParseResult(payload)
	if err != nil || report.Adapter != a.Adapter || report.Run != nil {
		return nil, ErrLaunch
	}
	stageExit(ctx, "compile", *report.Compile.Exit)
	report.Compile.Stdout = safeLog(report.Compile.Stdout)
	report.Compile.Stderr = safeLog(report.Compile.Stderr)
	if node != nil && *report.Compile.Exit != 0 {
		return nil, nativejob.ErrInvalid
	}
	if report.Executable == nil || !a.Run {
		return json.Marshal(report)
	}
	exe := filepath.Join(dir, "program.elf")
	if err = os.WriteFile(exe, report.Executable.Data, 0644); err != nil {
		return nil, ErrLaunch
	}
	run := nativeStage{Stage: "run", Inputs: manifest.Inputs, Digest: report.Executable.SHA256, Task: taskEnvironment(ctx)}
	payload, err = d.runBuildStage(ctx, buildLimits{a.Image, a.CPU, a.RAM}, nativeName(rec.Tag, run.Stage), archivePath, exe, true, a.Adapter, run, a.RunSeconds)
	if err != nil {
		return nil, err
	}
	var ran struct {
		Run       nativejob.StageResult `json:"run"`
		Artifacts []nativejob.Artifact  `json:"artifacts"`
	}
	if err = json.Unmarshal(payload, &ran); err != nil {
		return nil, ErrLaunch
	}
	if !ran.Run.Valid() {
		return nil, ErrLaunch
	}
	stageExit(ctx, "run", *ran.Run.Exit)
	if node != nil && *ran.Run.Exit != 0 {
		return nil, nativejob.ErrInvalid
	}
	ran.Run.Stdout = safeLog(ran.Run.Stdout)
	ran.Run.Stderr = safeLog(ran.Run.Stderr)
	report.Run, report.Artifacts = &ran.Run, ran.Artifacts
	raw, err = json.Marshal(report)
	if err != nil {
		return nil, ErrLaunch
	}
	if _, err = nativejob.ParseResult(raw); err != nil {
		return nil, ErrLaunch
	}
	return raw, nil
}

func stageProjectBundle(source, destination, want string) (projectbundle.Manifest, error) {
	if info, err := os.Lstat(source); err != nil || !info.Mode().IsRegular() {
		return projectbundle.Manifest{}, ErrApproval
	}
	f, err := os.Open(source)
	if err != nil {
		return projectbundle.Manifest{}, ErrApproval
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return projectbundle.Manifest{}, ErrApproval
	}
	archive, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0644)
	if err != nil {
		return projectbundle.Manifest{}, ErrLaunch
	}
	defer archive.Close()
	size, digest, err := projectbundle.Stage(archive, f)
	if err != nil || digest != want {
		return projectbundle.Manifest{}, ErrApproval
	}
	m, err := projectbundle.Inspect(archive, size)
	if err != nil {
		return projectbundle.Manifest{}, ErrApproval
	}
	return m, nil
}

func (d runtimeDocker) runBuildStage(parent context.Context, limits buildLimits, name, archive, artifact string, executable bool, adapter string, stage any, seconds int) (out []byte, err error) {
	ctx, cancel := context.WithTimeout(parent, time.Duration(seconds)*time.Second)
	defer cancel()
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	req, err := json.Marshal(stage)
	if err != nil {
		return nil, ErrLaunch
	}
	runner, processes := nativeRunner, "32"
	if adapter == buildjob.Name {
		runner, processes = buildRunner, "64"
	}
	args := append(isolationArgs(name, fmt.Sprintf("%d.%02d", limits.cpu/100, limits.cpu%100), fmt.Sprintf("%dm", limits.ram), processes),
		"--rm", "--workdir=/project",
		"--tmpfs", "/project:rw,noexec,nosuid,nodev,size=64m,mode=0700,uid=65532,gid=65532",
		"--mount", "type=bind,source="+archive+",target=/input/project.zip,readonly")
	if artifact != "" {
		args = append(args, "--mount", "type=bind,source="+artifact+",target=/input/program,readonly")
		if executable {
			args = append(args, "--tmpfs", "/program:rw,exec,nosuid,nodev,size=256k,mode=0700,uid=65532,gid=65532")
		}
	} else if !executable {
		args = append(args, "--tmpfs", "/classes:rw,noexec,nosuid,nodev,size=4m,mode=0700,uid=65532,gid=65532")
	}
	args = append(args, "--entrypoint=/usr/bin/env", limits.image, "-i", "PATH=/usr/local/bin:/usr/bin:/bin", "HOME=/tmp", "TMPDIR=/tmp",
		"python3", "-I", "-S", "-B", "-c", monitorRunner+"\n"+runner, adapter, string(req))
	defer func() {
		if !d.removeProbe(name) {
			err = errors.Join(err, ErrCleanup)
		}
	}()
	if err = d.createIsolated(ctx, args); err != nil {
		return nil, err
	}
	phase := "compile"
	if adapter == buildjob.Name {
		phase = "build"
	} else if request, ok := stage.(nativeStage); artifact != "" && (!ok || request.Stage == "run") {
		phase = "run"
	}
	if err = enterRuntimeStage(ctx, phase); err != nil {
		return nil, err
	}
	stdout, stderr := &capture{limit: nativejob.MaxResult}, follow(ctx, phase)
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
	return []byte(stdout.String()), nil
}

package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"grid.local/grid/internal/monitor"
	"os"
	"path/filepath"
	"strings"

	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/workload/javajob"
	"grid.local/grid/internal/workload/nativejob"
)

type Java struct {
	Cache    *RuntimeCache
	Approval *javajob.Approval
	Bundle   string
}

type javaStage struct {
	Stage   string              `json:"stage"`
	Main    string              `json:"main_class"`
	Heap    int                 `json:"heap"`
	Version string              `json:"version,omitempty"`
	Sources []string            `json:"sources,omitempty"`
	Jars    []projectbundle.Jar `json:"jars,omitempty"`
	Inputs  []string            `json:"inputs,omitempty"`
	Digest  string              `json:"digest,omitempty"`
	Task    map[string]string   `json:"task,omitempty"`
}

func javaName(tag, stage string) string {
	return "grid-java-" + stage + "-" + strings.TrimPrefix(tag, cacheTagPrefix)
}

func (p *Java) Execute(ctx context.Context) (raw []byte, err error) {
	a := p.Approval
	if p.Cache == nil || a == nil || !a.Valid() || p.Bundle == "" {
		return nil, ErrApproval
	}
	profile, ok := p.Cache.registry.Find(runtimeprofile.Java)
	if !ok || profile.ImageID != a.Image {
		return nil, ErrApproval
	}
	dir, err := os.MkdirTemp("", "grid-java-")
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
	archive := filepath.Join(dir, "project.zip")
	monitor.Status(ctx, "prepare", "checking_dependencies")
	m, err := stageProjectBundle(p.Bundle, archive, a.Package)
	if err != nil {
		return nil, err
	}
	if m.Runtime != runtimeprofile.Java || !m.Parallel.Matches(a.Parallel) || (a.Parallel != nil) != (len(taskEnvironment(ctx)) > 0) {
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
	rec := records[runtimeprofile.Java]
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
	for _, phase := range []string{"compile", "run"} {
		if !d.removeProbe(javaName(rec.Tag, phase)) {
			return nil, ErrCleanup
		}
	}

	limits := buildLimits{a.Image, a.CPU, a.RAM}
	build := javaStage{Stage: "compile", Main: a.MainClass, Heap: a.Heap, Version: a.Version, Sources: m.Sources, Jars: m.Jars}
	payload, err := d.runBuildStage(ctx, limits, javaName(rec.Tag, build.Stage), archive, "", false, javajob.Name, build, a.BuildSeconds)
	if err != nil {
		return nil, err
	}
	report, err := javajob.ParseResult(payload)
	if err != nil || report.Run != nil {
		return nil, ErrLaunch
	}
	stageExit(ctx, "compile", *report.Compile.Exit)
	report.Compile.Stdout = safeLog(report.Compile.Stdout)
	report.Compile.Stderr = safeLog(report.Compile.Stderr)
	if report.Executable == nil {
		return json.Marshal(report)
	}
	jar := filepath.Join(dir, "program.jar")
	if err = os.WriteFile(jar, report.Executable.Data, 0644); err != nil {
		return nil, ErrLaunch
	}
	run := javaStage{Stage: "run", Main: a.MainClass, Heap: a.Heap, Jars: m.Jars, Inputs: m.Inputs, Digest: report.Executable.SHA256, Task: taskEnvironment(ctx)}
	payload, err = d.runBuildStage(ctx, limits, javaName(rec.Tag, run.Stage), archive, jar, false, javajob.Name, run, a.RunSeconds)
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
	ran.Run.Stdout = safeLog(ran.Run.Stdout)
	ran.Run.Stderr = safeLog(ran.Run.Stderr)
	report.Run, report.Artifacts = &ran.Run, ran.Artifacts
	raw, err = json.Marshal(report)
	if err != nil {
		return nil, err
	}
	if _, err = javajob.ParseResult(raw); err != nil {
		return nil, ErrLaunch
	}
	return raw, nil
}

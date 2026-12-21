package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"grid.local/grid/internal/artifact"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/monitor"
	"grid.local/grid/internal/workload/buildjob"
	"grid.local/grid/internal/workload/javajob"
	"grid.local/grid/internal/workload/nativejob"
	"grid.local/grid/internal/workload/paralleljob"
	"grid.local/grid/internal/workload/pythonjob"
	"grid.local/grid/internal/workload/renderjob"
	"grid.local/grid/internal/workload/sciencejob"
	"grid.local/grid/internal/workload/videojob"
)

func (s *Server) artifactPolicy() (int64, time.Duration) {
	quota, retention := s.ArtifactQuota, s.ArtifactRetention
	if quota == 0 {
		quota = artifact.DefaultQuota
	}
	if retention == 0 {
		retention = artifact.DefaultRetention
	}
	return quota, retention
}

func artifactSources(adapter string, raw, config []byte) ([]artifact.Source, error) {
	items := []artifact.Source{}
	add := func(id, name, kind string, b []byte) {
		items = append(items, artifact.Source{Entry: artifact.New(id, name, kind, b), Reader: bytes.NewReader(b)})
	}
	output := func(name, kind string, b []byte) {
		add("file-"+strconv.Itoa(len(items)), name, kind, b)
	}
	var args []string
	logs := func(stage string, out, err []byte) {
		out, err = artifactLog(out, args), artifactLog(err, args)
		if len(out) > 0 {
			add(stage+"-stdout", stage+".stdout.txt", "log", out)
		}
		if len(err) > 0 {
			add(stage+"-stderr", stage+".stderr.txt", "log", err)
		}
	}
	kind := "report"
	// Project public metadata from the validated typed receipt. Never copy
	// arbitrary original keys into a report or include the captured streams.
	fields := map[string]any{"adapter": adapter}
	exit := func(stage nativejob.StageResult) map[string]int {
		return map[string]int{"exit_status": *stage.Exit}
	}
	if _, ok := paralleljob.ParseResult(raw); ok {
		add("report", "result.json", "parallel-result", raw)
		return items, nil
	}
	switch adapter {
	case renderjob.Name:
		r, err := renderjob.ParseResult(raw)
		if err != nil {
			return nil, err
		}
		output("frames.zip", "rendered-frames", r.Archive)
		fields["first_frame"], fields["frame_end_exclusive"], fields["sha256"] = r.First, r.End, r.SHA256
	case sciencejob.Name:
		if _, err := sciencejob.ParseResult(raw); err != nil {
			return nil, err
		}
		kind = "numerical-result"
	case videojob.Name:
		if _, err := videojob.ParseResult(raw); err != nil {
			return nil, err
		}
	case pythonjob.Name:
		r, err := pythonjob.ParseResult(raw)
		if err != nil {
			return nil, err
		}
		approval, err := pythonjob.Parse(config)
		if err != nil {
			return nil, err
		}
		args = approval.Args
		fields["exit_status"] = r.Exit
		for _, a := range r.Artifacts {
			output(a.Name, "generated-file", a.Data)
		}
		logs("run", r.Stdout, r.Stderr)
	case buildjob.Name:
		r, err := buildjob.ParseResult(raw)
		if err != nil {
			return nil, err
		}
		if a := r.Artifact; a != nil {
			output(a.Name, "build-package", a.Data)
		}
		logs("build", r.Build.Stdout, r.Build.Stderr)
		fields["build"], fields["profile"] = exit(r.Build), r.Profile
		fields["approval_sha256"], fields["cache_hit"] = r.Approval, r.CacheHit
	case javajob.Name, nativejob.C, nativejob.CPP:
		if unit, err := nativejob.ParseUnit(raw); err == nil && unit.Adapter == adapter {
			output(unit.Object.Name, "object-file", unit.Object.Data)
			fields["unit_ordinal"], fields["cache_key"], fields["cache_hit"] = unit.Ordinal, unit.Key, unit.CacheHit
			break
		}
		parse := nativejob.ParseResult
		binaryKind := "binary"
		if adapter == javajob.Name {
			parse = javajob.ParseResult
			binaryKind = "jar"
		}
		r, err := parse(raw)
		if err != nil {
			return nil, err
		}
		if a := r.Executable; a != nil {
			output(a.Name, binaryKind, a.Data)
		}
		for _, a := range r.Artifacts {
			output(a.Name, "generated-file", a.Data)
		}
		logs("compile", r.Compile.Stdout, r.Compile.Stderr)
		fields["compile"] = exit(r.Compile)
		if r.Run != nil {
			fields["run"] = exit(*r.Run)
			logs("run", r.Run.Stdout, r.Run.Stderr)
		}
	default:
		return nil, execution.ErrTaskMissing
	}
	// Keep the original verified receipt API separate. Artifact reports omit
	// payload copies and captured logs, which each have their own manifest entry.
	report := raw
	if adapter != sciencejob.Name && adapter != videojob.Name {
		var err error
		report, err = json.Marshal(fields)
		if err != nil {
			return nil, err
		}
	}
	add("report", "result.json", kind, report)
	return items, nil
}

func (s *Server) stageArtifacts(ctx context.Context, task, attempt string, items []artifact.Source) (string, error) {
	entries := make([]artifact.Entry, len(items))
	for i, item := range items {
		entries[i] = item.Entry
	}
	quota, _ := s.artifactPolicy()
	id, err := s.Jobs.ReserveArtifacts(ctx, task, attempt, entries, quota)
	if err != nil {
		return "", err
	}
	for _, item := range items {
		key := artifact.Key(id, item.ID)
		if err = s.Datasets.Objects.Put(ctx, key, item.Reader, item.Size); err == nil {
			verified, checkErr := artifact.Verify(ctx, s.Datasets.Objects, key, item.Entry)
			err = checkErr
			if err == nil {
				artifact.Close(verified)
			}
		}
		if err != nil {
			slog.Warn("artifact staging failed", "task_id", task, "entry_id", item.ID, "integrity_error", errors.Is(err, artifact.ErrIntegrity))
			s.abandonArtifacts(ctx, id)
			return "", err
		}
	}
	return id, nil
}

func (s *Server) abandonArtifacts(ctx context.Context, id string) {
	clean, stop := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer stop()
	_ = s.Jobs.AbandonArtifacts(clean, id)
}

func (s *Server) attachEventArtifact(ctx context.Context, task string, items []artifact.Source) ([]artifact.Source, error) {
	events, err := s.Jobs.ArtifactLogs(ctx, task)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(events, []byte("[]")) {
		items = append(items, artifact.Source{Entry: artifact.New("events", "execution-events.json", "log", events), Reader: bytes.NewReader(events)})
	}
	return items, nil
}

func (s *Server) manifest(ctx context.Context, job, task string) (artifact.Manifest, string, error) {
	m, id, err := s.Jobs.ArtifactManifest(ctx, job, task)
	if !errors.Is(err, execution.ErrTaskMissing) {
		return m, id, err
	}
	info, err := s.Jobs.ArtifactTask(ctx, job, task)
	if err != nil {
		return m, "", err
	}
	return s.materializeArtifacts(ctx, info, task)
}

func (s *Server) materializeArtifacts(ctx context.Context, info artifact.Task, task string) (artifact.Manifest, string, error) {
	// Artifact-only workloads can publish before any dataset import has prepared the bucket.
	if err := s.Datasets.Objects.Prepare(ctx); err != nil {
		return artifact.Manifest{}, "", artifact.ErrIntegrity
	}
	var items []artifact.Source
	var err error
	if info.Result != nil {
		items, err = artifactSources(info.Adapter, info.Result, info.Config)
		if err != nil {
			return artifact.Manifest{}, "", err
		}
	}
	if info.Result != nil && info.Adapter == videojob.Name {
		v, err := videojob.ParseResult(info.Result)
		if err != nil {
			return artifact.Manifest{}, "", err
		}
		e := mediaEntry(v)
		f, err := artifact.Verify(ctx, s.Datasets.Objects, videoKey(task, v.SHA256), e)
		if err != nil {
			return artifact.Manifest{}, "", err
		}
		defer artifact.Close(f)
		items = append(items, artifact.Source{Entry: e, Reader: f})
	}
	items, err = s.attachEventArtifact(ctx, task, items)
	if err != nil {
		return artifact.Manifest{}, "", err
	}
	if len(items) == 0 {
		return artifact.Manifest{}, "", execution.ErrTaskMissing
	}
	id, err := s.stageArtifacts(ctx, task, info.Attempt, items)
	if err != nil {
		return artifact.Manifest{}, "", err
	}
	_, retention := s.artifactPolicy()
	if err = s.Jobs.PublishArtifacts(ctx, id, task, info.Attempt, retention); err != nil {
		s.abandonArtifacts(ctx, id)
		if !errors.Is(err, artifact.ErrConcurrent) {
			return artifact.Manifest{}, "", err
		}
	}
	return s.Jobs.ArtifactManifest(ctx, info.Job, task)
}

func artifactLog(raw []byte, args []string) []byte {
	if len(raw) == 0 {
		return nil
	}
	lines := strings.Split(string(raw), "\n")
	for i, line := range lines {
		lines[i] = monitor.Redact(strings.TrimSuffix(line, "\r"), args...)
	}
	if len(raw) == 8192 && lines[len(lines)-1] != "" {
		lines[len(lines)-1] = "[truncated]"
	}
	return []byte(strings.Join(lines, "\n"))
}

func mediaEntry(v videojob.Result) artifact.Entry {
	return artifact.Entry{ID: "media", Kind: "processed-media", Name: v.Name, SHA256: v.SHA256, Size: v.Size}
}

func artifactError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, artifact.ErrExpired):
		problem(w, 410, "Gone", "artifact retention elapsed")
	case errors.Is(err, artifact.ErrQuota):
		problem(w, 429, "ResourceExhausted", "artifact storage quota exceeded")
	case errors.Is(err, artifact.ErrIntegrity):
		problem(w, 502, "IntegrityFailure", "artifact unavailable or corrupt")
	default:
		rpcError(w, failure(err))
	}
}

func (s *Server) managedArtifacts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w, http.MethodGet)
		return
	}
	job, task := r.PathValue("job"), r.PathValue("task")
	if !validID(job) || !validID(task) {
		problem(w, 400, "InvalidArgument", "invalid job or task")
		return
	}
	s.serveArtifacts(w, r, job, task, r.PathValue("entry"), false)
}

func (s *Server) serveArtifacts(w http.ResponseWriter, r *http.Request, job, task, entry string, legacy bool) {
	if s.Datasets == nil || s.Datasets.Objects == nil {
		problem(w, 503, "Unavailable", "artifact storage disabled")
		return
	}
	if s.packageStages.Add(1) > 2 {
		s.packageStages.Add(-1)
		problem(w, 429, "ResourceExhausted", "artifact transfers busy")
		return
	}
	defer s.packageStages.Add(-1)
	setDatasetDeadlines(w, true)
	m, id, err := s.manifest(r.Context(), job, task)
	if err != nil {
		artifactError(w, err)
		return
	}
	if entry == "" {
		send(w, 200, m)
		return
	}
	for _, e := range m.Entries {
		if !legacy && e.ID != entry || legacy && (e.Name != entry || e.Kind == "log" || e.Kind == "report" || e.Kind == "numerical-result") {
			continue
		}
		f, err := artifact.Verify(r.Context(), s.Datasets.Objects, artifact.Key(id, e.ID), e)
		if err != nil {
			artifactError(w, err)
			return
		}
		defer artifact.Close(f)
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="`+e.Name+`"`)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Checksum-SHA256", e.SHA256)
		// Verify the complete object on each request before honoring a range.
		// Single ranges only, to avoid multipart amplification.
		if len(r.Header.Values("Range")) > 1 || strings.Contains(r.Header.Get("Range"), ",") {
			w.Header().Set("Content-Range", "bytes */"+strconv.FormatInt(e.Size, 10))
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		w.Header().Set("ETag", strconv.Quote(e.SHA256))
		http.ServeContent(w, r, e.Name, time.Time{}, f)
		return
	}
	problem(w, 404, "NotFound", "artifact not found")
}

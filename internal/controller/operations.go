package controller

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"

	"grid.local/grid/internal/application"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/ingest"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/project"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/buildjob"
	"grid.local/grid/internal/workload/javajob"
	"grid.local/grid/internal/workload/predefined"
	"grid.local/grid/internal/workload/pythonjob"
	"grid.local/grid/internal/workload/renderjob"
	"grid.local/grid/internal/workload/sciencejob"
	"grid.local/grid/internal/workload/videojob"
)

type operationRequest struct {
	graph             *application.Request
	Operation         json.RawMessage  `json:"operation"`
	Policy            execution.Policy `json:"policy"`
	MaxRecords        int64            `json:"max_records"`
	CheckpointRecords *int64           `json:"checkpoint_records"`
	PartitionProfile  string           `json:"partition_profile"`
}

// submitWorkload resolves an operator request against local runtime policy.
// Clients can reference an installed approval but never supply one.
func (s *Server) submitWorkload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		method(w, http.MethodPost)
		return
	}
	var req struct {
		Runtime       string `json:"runtime"`
		DatasetID     string `json:"dataset_id"`
		ProjectSHA256 string `json:"project_sha256"`
		operationRequest
	}
	if decodeSubmission(w, r, predefined.MaxConfig*2, &req) != nil {
		datasetError(w, ingest.ErrInvalid)
		return
	}
	if !datasetID(w, req.DatasetID) {
		return
	}
	var pkg *project.Package
	switch req.Runtime {
	case pythonjob.Name:
		if req.operationRequest.hasExecutionConfig() || !req.Policy.Valid() || req.Policy.MaxAttempts > 1 && !req.Policy.SideEffectFree || req.Policy.MinCPU != 0 || req.Policy.MinRAM != 0 {
			datasetError(w, ingest.ErrInvalid)
			return
		}
		s.planPython(w, r, req.DatasetID, req.ProjectSHA256, req.Policy)
		return
	case predefined.Name:
		if req.ProjectSHA256 != "" {
			datasetError(w, ingest.ErrInvalid)
			return
		}
	case project.Runtime:
		if !s.applyProjectApproval(w, req.ProjectSHA256, &req.operationRequest) {
			return
		}
		pkg = s.Project
	default:
		datasetError(w, ingest.ErrInvalid)
		return
	}
	s.planOperation(w, r, req.DatasetID, req.operationRequest, pkg)
}

func (input operationRequest) hasExecutionConfig() bool {
	return input.Operation != nil || input.PartitionProfile != "" || input.MaxRecords != 0 || input.CheckpointRecords != nil
}
func (s *Server) applyProjectApproval(w http.ResponseWriter, digest string, input *operationRequest) bool {
	if s.Project == nil || digest != s.Project.ID() {
		problem(w, 403, "PermissionDenied", "project is not approved")
		return false
	}
	if input.hasExecutionConfig() {
		datasetError(w, ingest.ErrInvalid)
		return false
	}
	input.Operation = s.Project.Operation()
	return true
}

func (s *Server) runtimes(w http.ResponseWriter, r *http.Request) {
	g := s.grants(r.Context())
	if r.Method != http.MethodGet {
		method(w, http.MethodGet)
		return
	}
	managed, approved, err := s.Jobs.RuntimeCounts(r.Context(), s.Project.ID(), s.PollWindow)
	if err != nil {
		rpcError(w, failure(err))
		return
	}
	rows := []map[string]any{{"runtime": predefined.Name, "reporting_workers": managed}}
	if s.Project != nil {
		rows = append(rows, map[string]any{"runtime": project.Runtime, "project_sha256": s.Project.ID(), "image": s.Project.Image(), "reporting_workers": approved})
	}
	if p := g.PythonApproval; p != nil {
		rows = append(rows, map[string]any{"runtime": pythonjob.Name, "project_sha256": p.ID(), "image": p.Image, "python_version": p.Version,
			"cpu_percent": p.CPU, "ram_mib": p.RAM, "timeout_seconds": p.Seconds, "package_sha256": p.Package, "input_sha256": p.Input, "task_graph": p.Parallel})
	}
	if p := g.NativeApproval; p != nil {
		rows = append(rows, map[string]any{"runtime": p.Adapter, "project_sha256": p.ID(), "package_sha256": p.Package, "image": p.Image, "compiler": p.Compiler, "compiler_version": p.Version, "distributed": len(p.Units) > 1, "units": p.Units, "task_graph": p.Parallel,
			"cpu_percent": p.CPU, "ram_mib": p.RAM, "compile_timeout_seconds": p.BuildSeconds, "run_timeout_seconds": p.RunSeconds, "run": p.Run})
	}
	if p := g.ScientificApproval; p.Valid() {
		rows = append(rows, map[string]any{"runtime": sciencejob.Name, "project_sha256": p.ID(), "image": p.Image, "operation": p.Operation.Kind(), "runtime_version": p.Version, "science_shards": p.Shards(), "device": p.Device, "sweep": p.Parallel != nil && len(p.Parallel.UpperBounds) > 0,
			"cpu_percent": p.CPU, "ram_mib": p.RAM, "timeout_seconds": p.Seconds})
	}
	if p := g.RenderApproval; p.Valid() {
		rows = append(rows, map[string]any{"runtime": renderjob.Name, "project_sha256": p.ID(), "image": p.Image, "blender_version": p.Version, "operation": p.Scene,
			"distributed": p.Ranges() > 1, "frames": p.Frames, "frames_per_task": p.Batch, "device": p.Device, "cpu_percent": p.CPU, "ram_mib": p.RAM, "timeout_seconds": p.Seconds})
	}
	if p := g.VideoApproval; p.Valid() {
		rows = append(rows, map[string]any{"runtime": videojob.Name, "project_sha256": p.ID(), "input_sha256": p.Input, "operation": p.Operation, "image": p.Image, "ffmpeg_version": p.Version, "distributed": p.Distributed,
			"cpu_percent": p.CPU, "ram_mib": p.RAM, "timeout_seconds": p.Seconds})
	}
	if p := g.BuildApproval; p.Valid() {
		rows = append(rows, map[string]any{"runtime": buildjob.Name, "project_sha256": p.ID(), "package_sha256": p.Package, "image": p.Image, "profile": p.Profile, "tool_version": p.Version,
			"cpu_percent": p.CPU, "ram_mib": p.RAM, "timeout_seconds": p.Seconds})
	}
	if p := g.JavaApproval; p != nil {
		rows = append(rows, map[string]any{"runtime": javajob.Name, "project_sha256": p.ID(), "package_sha256": p.Package, "image": p.Image, "jdk_version": p.Version, "task_graph": p.Parallel,
			"cpu_percent": p.CPU, "ram_mib": p.RAM, "compile_timeout_seconds": p.BuildSeconds, "run_timeout_seconds": p.RunSeconds, "main_class": p.MainClass})
	}
	send(w, 200, rows)
}

func (s *Server) submitApplication(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		method(w, http.MethodPost)
		return
	}
	id := r.PathValue("id")
	if !datasetID(w, id) {
		return
	}
	var input struct {
		application.Request
		Policy            execution.Policy `json:"policy"`
		MaxRecords        int64            `json:"max_records"`
		CheckpointRecords *int64           `json:"checkpoint_records"`
	}
	if decodeSubmission(w, r, 4096, &input) != nil {
		datasetError(w, ingest.ErrInvalid)
		return
	}
	d, err := input.Resolve()
	if err != nil {
		datasetError(w, ingest.ErrInvalid)
		return
	}
	cfg, err := json.Marshal(d.Operation())
	if err != nil {
		datasetError(w, ingest.ErrInvalid)
		return
	}
	s.planOperation(w, r, id, operationRequest{graph: &input.Request, Operation: cfg, Policy: input.Policy, MaxRecords: input.MaxRecords, CheckpointRecords: input.CheckpointRecords}, nil)
}

func (s *Server) applicationStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w, http.MethodGet)
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	body, err := s.Jobs.Application(r.Context(), id)
	if err != nil {
		resultError(w, err)
		return
	}
	send(w, 200, body)
}

func (s *Server) submitOperation(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		method(w, http.MethodPost)
		return
	}
	id := r.PathValue("id")
	if !datasetID(w, id) {
		return
	}
	var input operationRequest
	if decodeSubmission(w, r, predefined.MaxConfig*2, &input) != nil {
		datasetError(w, ingest.ErrInvalid)
		return
	}
	s.planOperation(w, r, id, input, nil)
}

func (s *Server) planOperation(w http.ResponseWriter, r *http.Request, id string, input operationRequest, pkg *project.Package) {
	if !input.Policy.Valid() ||
		input.MaxRecords < 0 || input.MaxRecords > 10000 {
		datasetError(w, ingest.ErrInvalid)
		return
	}
	key, ok := submissionKey(w, r)
	if !ok {
		return
	}
	input.Policy.IdempotencyKey = key
	config, err := predefined.Decode(input.Operation)
	if err != nil {
		datasetError(w, ingest.ErrInvalid)
		return
	}
	d, err := s.Datasets.Catalog.Get(r.Context(), id)
	if err != nil {
		datasetError(w, err)
		return
	}
	if config.Format() != d.Format {
		datasetError(w, ingest.ErrInvalid)
		return
	}
	opts := partition.Options{TargetBytes: 128 << 10, MaxRecords: input.MaxRecords, Header: d.Format == "csv"}
	if opts.MaxRecords == 0 {
		opts.MaxRecords = 1000
	}
	opts.CheckpointRecords = 500
	if input.CheckpointRecords != nil {
		opts.CheckpointRecords = *input.CheckpointRecords
	}
	if opts.CheckpointRecords < 0 || opts.CheckpointRecords > 10000 {
		datasetError(w, ingest.ErrInvalid)
		return
	}
	if input.PartitionProfile != "" && input.PartitionProfile != "adaptive-images" {
		if input.PartitionProfile != "throughput" || opts.CheckpointRecords != 0 ||
			(config.Kind != "text.lines" && config.Kind != "text.stats") {
			datasetError(w, ingest.ErrInvalid)
			return
		}
		// The input size is immutable, so submitting the same request with
		// another worker fleet still produces the same plan and receipt key.
		opts.TargetBytes = min(1<<20, max(opts.TargetBytes, (d.Size+7)/8))
		if input.MaxRecords == 0 {
			opts.MaxRecords = 10000
		}
	}
	if opts.CheckpointRecords > 0 {
		opts.MaxRecords = min(opts.MaxRecords, 64*opts.CheckpointRecords)
	}
	if d.Format == "images" {
		opts.CheckpointRecords = 0
		opts.MaxRecords = 1
	}
	if input.PartitionProfile == "adaptive-images" {
		if d.Format != "images" || pkg != nil || input.MaxRecords > 4 || input.CheckpointRecords != nil || input.graph != nil {
			datasetError(w, ingest.ErrInvalid)
			return
		}
		opts.AdaptiveImages = true
		opts.ImageBatchLimit = input.MaxRecords
		workers, err := s.Jobs.MediaWorkers(r.Context(), "", max(10, input.Policy.MinCPU), max(64, input.Policy.MinRAM))
		if err != nil {
			rpcError(w, failure(err))
			return
		}
		opts.MaxRecords, opts.TargetBytes = application.ImagePartitions(config, len(d.Files), d.Size, input.MaxRecords, workers)
		opts.CheckpointRecords = 1
	}
	setDatasetDeadlines(w, false)
	manifest, err := (partition.Engine{}).Plan(r.Context(), s.Datasets.Objects, d, opts)
	if errors.Is(err, partition.ErrTooMany) {
		datasetError(w, ingest.ErrSize)
		return
	}
	if err != nil {
		datasetError(w, err)
		return
	}
	if len(manifest.Parts) == 0 && manifest.HeaderBytes > 0 && len(manifest.Files) == 1 {
		f := manifest.Files[0]
		manifest.Parts = []partition.Part{{ID: f.Hash, Size: f.Size, SHA256: f.Hash, Spans: []partition.Span{{FileID: f.ID, Length: f.Size}}}}
	}
	if len(manifest.Parts) == 0 {
		datasetError(w, ingest.ErrInvalid)
		return
	}
	if len(manifest.Parts) > predefined.MaxPartitions {
		datasetError(w, ingest.ErrSize)
		return
	}
	normalized, err := json.Marshal(config)
	if err != nil || len(normalized) > predefined.MaxConfig {
		datasetError(w, ingest.ErrInvalid)
		return
	}
	var job string
	if input.graph != nil {
		job, err = s.Jobs.SubmitApplication(r.Context(), manifest, *input.graph, input.Policy)
		if errors.Is(err, workload.ErrInvalid) {
			datasetError(w, ingest.ErrInvalid)
			return
		}
	} else if pkg != nil {
		job, err = s.Jobs.SubmitProject(r.Context(), manifest, pkg, input.Policy)
	} else {
		job, err = s.Jobs.SubmitOperation(r.Context(), manifest, normalized, input.Policy)
	}
	if errors.Is(err, execution.ErrIdempotency) {
		rpcError(w, failure(err))
		return
	}
	if err != nil {
		datasetError(w, err)
		return
	}
	s.Wake()
	if input.graph != nil {
		w.Header().Set("Location", "/v1/jobs/"+job+"/application")
		send(w, 201, map[string]any{"job_id": job, "kind": input.graph.Kind, "source_partitions": len(manifest.Parts)})
		return
	}
	w.Header().Set("Location", "/v1/jobs/"+job)
	send(w, 201, map[string]any{"job_id": job, "aggregation": config.Aggregation(), "partitions": len(manifest.Parts), "checkpoint_records": opts.CheckpointRecords})
}

func (s *Server) partitionResult(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w, http.MethodGet)
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	raw, err := s.Jobs.PartitionResult(r.Context(), id)
	if errors.Is(err, workload.ErrInvalid) {
		resultError(w, err)
		return
	}
	if err != nil {
		rpcError(w, failure(err))
		return
	}
	send(w, 200, json.RawMessage(raw))
}

func (s *Server) globalResult(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w, http.MethodGet)
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	setDatasetDeadlines(w, false)
	config, parts, err := s.Jobs.OperationResults(r.Context(), id)
	if err != nil {
		resultError(w, err)
		return
	}
	if config.Aggregation() != workload.Global {
		problem(w, 409, "FailedPrecondition", "this operation returns independent partition results")
		return
	}
	started := time.Now()
	out, err := predefined.GlobalResult(r.Context(), config, parts)
	if err != nil {
		resultError(w, err)
		return
	}
	s.Jobs.RecordAggregation(r.Context(), id, config.Kind, time.Since(started))
	send(w, 200, json.RawMessage(out))
}

func resultError(w http.ResponseWriter, err error) {
	if errors.Is(err, workload.ErrInvalid) {
		problem(w, 422, "InvalidResult", "partition results are incomplete, invalid or exceed response limits")
		return
	}
	rpcError(w, failure(err))
}

func (s *Server) artifact(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w, http.MethodGet)
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	setDatasetDeadlines(w, false)
	c, parts, err := s.Jobs.OperationResults(r.Context(), id)
	if err != nil {
		resultError(w, err)
		return
	}
	f, err := os.CreateTemp("", "grid-artifact-*")
	if err != nil {
		resultError(w, err)
		return
	}
	defer os.Remove(f.Name())
	defer f.Close()
	digest := sha256.New()
	started := time.Now()
	if err = predefined.WriteArtifact(r.Context(), c, parts, io.MultiWriter(f, digest)); err != nil {
		resultError(w, err)
		return
	}
	size, err := f.Seek(0, io.SeekCurrent)
	if err != nil {
		resultError(w, err)
		return
	}
	s.Jobs.RecordAggregation(r.Context(), id, c.Kind, time.Since(started))
	ext := c.Extension()
	mime := map[string]string{"csv": "text/csv; charset=utf-8", "jsonl": "application/x-ndjson", "zip": "application/zip", "json": "application/json"}
	w.Header().Set("Content-Type", mime[ext])
	w.Header().Set("Content-Disposition", `attachment; filename="grid-`+id+"."+ext+`"`)
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Checksum-SHA256", fmt.Sprintf("%x", digest.Sum(nil)))
	if _, err = io.Copy(w, io.NewSectionReader(f, 0, size)); err != nil {
		panic(http.ErrAbortHandler)
	}
}

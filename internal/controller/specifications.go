package controller

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"grid.local/grid/internal/controljson"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/ingest"
	"grid.local/grid/internal/project"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/buildjob"
	"grid.local/grid/internal/workload/catalog"
	"grid.local/grid/internal/workload/dataset"
	"grid.local/grid/internal/workload/javajob"
	"grid.local/grid/internal/workload/nativejob"
	"grid.local/grid/internal/workload/predefined"
	"grid.local/grid/internal/workload/pythonjob"
	"grid.local/grid/internal/workload/renderjob"
	"grid.local/grid/internal/workload/sciencejob"
	"grid.local/grid/internal/workload/videojob"
)

func decodeSubmission(w http.ResponseWriter, r *http.Request, limit int64, dst any) error {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		return err
	}
	if !controljson.Submission(raw) {
		return workload.ErrInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func (s *Server) submitSpecification(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		method(w, http.MethodPost)
		return
	}
	var spec workload.Specification
	err := decodeSubmission(w, r, 512<<10, &spec)
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			problem(w, 413, "ResourceExhausted", "request too large")
			return
		}
		problem(w, 400, "InvalidArgument", "invalid workload specification")
		return
	}
	adapter, err := catalog.Registry.Resolve(spec)
	if errors.Is(err, workload.ErrUnsupported) {
		problem(w, 422, "UnsupportedWorkload", err.Error())
		return
	}
	policy := execution.Policy{Priority: spec.Priority, MinCPU: spec.Resources.MinCPUPercent, MinRAM: spec.Resources.MinRAMMiB,
		MaxAttempts: spec.Retry.MaxAttempts, RetrySeconds: spec.Retry.BaseDelaySeconds, SideEffectFree: spec.Retry.SideEffectFree}
	if err != nil || !policy.Valid() || spec.Category != workload.DatasetProcessing && policy.MaxAttempts > 1 && !policy.SideEffectFree {
		problem(w, 400, "InvalidArgument", "invalid workload specification")
		return
	}

	cfg := spec.Execution
	input := operationRequest{Operation: cfg.Operation, Policy: policy, MaxRecords: cfg.MaxRecords,
		CheckpointRecords: cfg.CheckpointRecords, PartitionProfile: cfg.PartitionProfile}
	switch adapter.ExecutionID {
	case dataset.Name:
		if input.hasExecutionConfig() {
			problem(w, 400, "InvalidArgument", "line counting has no execution configuration")
			return
		}
		key, ok := submissionKey(w, r)
		if !ok {
			return
		}
		input.Policy.IdempotencyKey = key
		keys := make([]string, len(spec.Inputs))
		for i, a := range spec.Inputs {
			keys[i] = a.Ref
		}
		response, err := s.submitLines(r.Context(), keys, input.Policy)
		if err != nil {
			rpcError(w, err)
			return
		}
		w.Header().Set("Location", "/v1/jobs/"+response.JobId)
		send(w, 201, map[string]string{"job_id": response.JobId})
		return
	case videojob.Name:
		if len(spec.Inputs) != 1 || input.hasExecutionConfig() || policy.MinCPU != 0 || policy.MinRAM != 0 {
			datasetError(w, ingest.ErrInvalid)
			return
		}
		s.planVideo(w, r, spec.Inputs[0].Ref, spec.Runtime.ProjectSHA256, policy)
		return
	case nativejob.C, nativejob.CPP, javajob.Name, buildjob.Name, sciencejob.Name, renderjob.Name:
		if len(spec.Inputs) != 1 || input.hasExecutionConfig() || policy.MinCPU != 0 || policy.MinRAM != 0 {
			datasetError(w, ingest.ErrInvalid)
			return
		}
		s.planApproved(w, r, adapter.ExecutionID, spec.Inputs[0].Ref, spec.Runtime.ProjectSHA256, policy)
		return
	case pythonjob.Name:
		if len(spec.Inputs) != 1 || input.hasExecutionConfig() || policy.MinCPU != 0 || policy.MinRAM != 0 {
			datasetError(w, ingest.ErrInvalid)
			return
		}
		if spec.Inputs[0].Kind == catalog.ProjectBundle {
			s.planApproved(w, r, adapter.ExecutionID, spec.Inputs[0].Ref, spec.Runtime.ProjectSHA256, policy)
		} else if r.URL.Query().Get("execution") == "parallel" {
			problem(w, 400, "InvalidArgument", "parallel Python requires a project package")
		} else {
			s.planPython(w, r, spec.Inputs[0].Ref, spec.Runtime.ProjectSHA256, policy)
		}
		return
	case predefined.Name, project.Runtime:
		// Managed dataset adapters share the existing partition planner.
	default:
		problem(w, 422, "UnsupportedWorkload", "adapter has no submission handler")
		return
	}
	if len(spec.Inputs) != 1 {
		datasetError(w, ingest.ErrInvalid)
		return
	}
	if s.Datasets == nil {
		problem(w, 503, "Unavailable", "dataset storage is disabled")
		return
	}
	id := spec.Inputs[0].Ref
	if !datasetID(w, id) {
		return
	}
	var pkg *project.Package
	if adapter.RequiresApproval {
		if !s.applyProjectApproval(w, spec.Runtime.ProjectSHA256, &input) {
			return
		}
		pkg = s.Project
	}
	s.planOperation(w, r, id, input, pkg)
}

func (s *Server) workloadAdapters(w http.ResponseWriter, r *http.Request) {
	g := s.grants(r.Context())
	if r.Method != http.MethodGet {
		method(w, http.MethodGet)
		return
	}
	type entry struct {
		workload.AdapterDefinition
		Enabled bool `json:"enabled"`
	}
	definitions := catalog.Registry.Definitions()
	adapters := make([]entry, 0, len(definitions))
	for _, d := range definitions {
		var enabled bool
		switch d.ExecutionID {
		case dataset.Name:
			enabled = true
		case predefined.Name:
			enabled = s.Datasets != nil
		case videojob.Name:
			enabled = g.VideoApproval.Valid() && s.Datasets != nil
		case renderjob.Name:
			enabled = g.RenderApproval.Valid()
		case sciencejob.Name:
			enabled = g.ScientificApproval.Valid()
		case buildjob.Name:
			enabled = g.BuildApproval.Valid()
		case javajob.Name:
			enabled = g.JavaApproval != nil
		case nativejob.C, nativejob.CPP:
			enabled = g.NativeApproval != nil && d.ExecutionID == g.NativeApproval.Adapter
		case pythonjob.Name:
			enabled = s.Datasets != nil && g.PythonApproval != nil
		case project.Runtime:
			enabled = s.Datasets != nil && s.Project != nil
		}
		adapters = append(adapters, entry{d, enabled})
	}
	send(w, 200, map[string]any{"specification_version": workload.SpecificationVersion, "categories": workload.Categories(), "adapters": adapters})
}

func (s *Server) jobSpecification(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w, http.MethodGet)
		return
	}
	if id, ok := pathID(w, r); ok {
		spec, err := s.Jobs.WorkloadSpecification(r.Context(), id)
		result(w, spec, err)
	}
}

package controller

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/ingest"
	"grid.local/grid/internal/scheduler"
)

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func send(w http.ResponseWriter, code int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	if data != nil {
		_ = json.NewEncoder(w).Encode(data)
	}
}

func problem(w http.ResponseWriter, code int, name, msg string) {
	send(w, code, map[string]apiError{"error": {name, msg}})
}

func rpcError(w http.ResponseWriter, err error) {
	st := status.Convert(err)
	code := map[codes.Code]int{
		codes.AlreadyExists: 409, codes.InvalidArgument: 400, codes.NotFound: 404, codes.FailedPrecondition: 409,
		codes.Internal: 500, codes.Unavailable: 503, codes.DeadlineExceeded: 504, codes.Canceled: 408,
	}[st.Code()]
	if code == 0 {
		problem(w, 500, "Internal", "state operation failed")
		return
	}
	problem(w, code, st.Code().String(), st.Message())
}

func result(w http.ResponseWriter, data any, err error) {
	if err != nil {
		rpcError(w, failure(err))
		return
	}
	send(w, 200, data)
}

// HTTP keeps the public loopback console projection separate from the
// bearer-protected operator API. All mutations use the same service as gRPC.
func (s *Server) HTTP(token string, serving func() bool) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			method(w, "GET")
			return
		}
		send(w, 200, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			method(w, "GET")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if serving() {
			if _, err := s.Jobs.Cluster(ctx); err == nil && serving() {
				send(w, 200, map[string]string{"status": "ready"})
				return
			}
		}
		problem(w, 503, "Unavailable", "controller not ready")
	})
	mux.HandleFunc("/jobs", s.Feed)

	ops := http.NewServeMux()
	ops.HandleFunc("/v1/jobs/{job}/tasks/{task}/artifacts", s.managedArtifacts)
	ops.HandleFunc("/v1/jobs/{job}/tasks/{task}/artifacts/{entry}", s.managedArtifacts)
	ops.HandleFunc("/v1/jobs/{job}/tasks/{id}/events", limitedReduction(make(chan struct{}, 32), s.executionEvents))
	ops.HandleFunc("/v1/console/{section}", s.console)
	ops.HandleFunc("/v1/cluster", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			method(w, "GET")
			return
		}
		c, err := s.Jobs.Cluster(r.Context())
		result(w, c, err)
	})
	ops.HandleFunc("/v1/workers/{id}/drain", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut && r.Method != http.MethodDelete {
			method(w, "PUT, DELETE")
			return
		}
		id := r.PathValue("id")
		if !scheduler.ValidID(id) {
			problem(w, 400, "InvalidArgument", "invalid worker id")
			return
		}
		drain := r.Method == http.MethodPut
		found, err := s.Jobs.SetDraining(r.Context(), id, drain)
		if err != nil {
			rpcError(w, failure(err))
			return
		}
		if !found {
			problem(w, 404, "NotFound", "worker not found")
			return
		}
		slog.Info("worker drain configured", "worker_id", id, "draining", drain)
		send(w, 204, nil)
	})
	ops.HandleFunc("/v1/workers/{id}/runtimes", s.workerRuntimes)
	ops.HandleFunc("/v1/runtime-profiles/approve", s.approveProfile)
	ops.HandleFunc("/v1/runtime-profiles", s.approvedRuntimes)
	ops.HandleFunc("/v1/project-packages", s.projectPackages)
	ops.HandleFunc("/v1/project-packages/{digest}", s.projectPackages)
	ops.HandleFunc("/v1/workers", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			method(w, "GET")
			return
		}
		workers, err := s.Jobs.Workers(r.Context())
		result(w, workers, err)
	})
	ops.HandleFunc("/v1/jobs", s.jobs)
	ops.HandleFunc("/v1/jobs/{id}/application", s.applicationStatus)
	ops.HandleFunc("/v1/jobs/{id}/workload", s.jobSpecification)
	ops.HandleFunc("/v1/workload-adapters", s.workloadAdapters)
	ops.HandleFunc("/v1/approval-requests", s.approvalRequests)
	ops.HandleFunc("/v1/runtimes", s.runtimes)
	ops.HandleFunc("/v1/workloads/specifications", s.submitSpecification)
	if s.Datasets != nil {
		ops.HandleFunc("/v1/workloads", s.submitWorkload)
		ops.HandleFunc("/v1/datasets", s.datasets)
		ops.HandleFunc("/v1/datasets/{id}", s.dataset)
		ops.HandleFunc("/v1/datasets/{id}/files/{file}", s.datasetFile)
		ops.HandleFunc("/v1/datasets/{id}/partitions", s.partitions)
		ops.HandleFunc("/v1/datasets/{id}/applications", s.submitApplication)
		ops.HandleFunc("/v1/datasets/{id}/jobs", s.submitOperation)
	}
	// Aggregations can hold a database reader and a large temporary file.
	// Shed excess requests instead of creating an unbounded waiting queue.
	slots := make(chan struct{}, 2)
	ops.HandleFunc("/v1/jobs/{id}/artifact", limitedReduction(slots, s.artifact))
	ops.HandleFunc("/v1/jobs/{id}/result", limitedReduction(slots, s.globalResult))
	ops.HandleFunc("/v1/media", s.videoUpload)
	ops.HandleFunc("/v1/tasks/{id}/result", s.partitionResult)
	ops.HandleFunc("/v1/tasks/{id}/artifacts/{name}", s.projectArtifact)
	ops.HandleFunc("/v1/tasks/{id}/checkpoint", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			method(w, http.MethodGet)
			return
		}
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		progress, err := s.Jobs.Checkpoint(r.Context(), id)
		if err == nil && progress == nil {
			send(w, http.StatusNoContent, nil)
			return
		}
		result(w, progress, err)
	})
	ops.HandleFunc("/v1/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			method(w, "GET")
			return
		}
		if id, ok := pathID(w, r); ok {
			job, err := s.Jobs.Inspect(r.Context(), id)
			result(w, job, err)
		}
	})
	ops.HandleFunc("/v1/jobs/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			method(w, "POST")
			return
		}
		if _, err := s.Cancel(r.Context(), &pb.CancelRequest{JobId: r.PathValue("id")}); err != nil {
			rpcError(w, err)
			return
		}
		send(w, 204, nil)
	})
	ops.HandleFunc("/v1/jobs/{id}/eta", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			method(w, http.MethodGet)
			return
		}
		if id, ok := pathID(w, r); ok {
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()
			e, err := s.Jobs.ETA(ctx, id, s.PollWindow)
			result(w, e, err)
		}
	})
	ops.HandleFunc("/v1/jobs/{id}/eta/history", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			method(w, http.MethodGet)
			return
		}
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var after int64
		if cursor := r.URL.Query().Get("after"); cursor != "" {
			n, err := strconv.ParseInt(cursor, 10, 64)
			if err != nil || n < 0 {
				problem(w, 400, "InvalidArgument", "invalid estimate cursor")
				return
			}
			after = n
		}
		history, err := s.Jobs.ETAHistory(r.Context(), id, after)
		result(w, history, err)
	})
	ops.HandleFunc("/v1/jobs/{id}/recovery", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			method(w, http.MethodGet)
			return
		}
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		var after int64
		if cursor := r.URL.Query().Get("after"); cursor != "" {
			n, err := strconv.ParseInt(cursor, 10, 64)
			if err != nil || n < 0 {
				problem(w, 400, "InvalidArgument", "invalid event cursor")
				return
			}
			after = n
		}
		events, err := s.Jobs.RecoveryEvents(r.Context(), id, after)
		result(w, events, err)
	})
	ops.HandleFunc("/v1/jobs/{id}/tasks", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			method(w, "GET")
			return
		}
		if id, ok := pathID(w, r); ok {
			tasks, err := s.Jobs.Tasks(r.Context(), id)
			result(w, tasks, err)
		}
	})
	ops.HandleFunc("/v1/tasks/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			method(w, "POST")
			return
		}
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		if err := s.Jobs.CancelTask(r.Context(), id); err != nil {
			rpcError(w, failure(err))
			return
		}
		send(w, 204, nil)
	})
	ops.HandleFunc("/v1/tasks/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			method(w, "GET")
			return
		}
		if id, ok := pathID(w, r); ok {
			task, err := s.Jobs.Task(r.Context(), id)
			result(w, task, err)
		}
	})
	missing := func(w http.ResponseWriter, r *http.Request) { problem(w, 404, "NotFound", "route not found") }
	ops.HandleFunc("/", missing)
	mux.HandleFunc("/", missing)
	mux.HandleFunc("/v1/", func(w http.ResponseWriter, r *http.Request) {
		if !operatorOrigin(w, r) {
			return
		}
		values := r.Header.Values("Authorization")
		if token == "" || len(values) != 1 || subtle.ConstantTimeCompare([]byte(values[0]), []byte("Bearer "+token)) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			problem(w, 401, "Unauthenticated", "invalid credentials")
			return
		}
		if !serving() {
			problem(w, 503, "Unavailable", "controller draining")
			return
		}
		ops.ServeHTTP(w, r)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		timeout := 5 * time.Second
		if r.URL.Path == "/v1/console/events" || strings.HasPrefix(r.URL.Path, "/v1/jobs/") && strings.HasSuffix(r.URL.Path, "/events") {
			timeout = 2 * time.Minute
		}
		if (r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/v1/jobs/") && (strings.HasSuffix(r.URL.Path, "/artifact") || strings.HasSuffix(r.URL.Path, "/result"))) ||
			(r.Method == "POST" && (r.URL.Path == "/v1/project-packages" || r.URL.Path == "/v1/media")) ||
			(r.Method == "GET" && (strings.HasPrefix(r.URL.Path, "/v1/tasks/") || strings.HasPrefix(r.URL.Path, "/v1/jobs/")) && (strings.Contains(r.URL.Path, "/artifacts/") || strings.HasSuffix(r.URL.Path, "/artifacts"))) ||
			(r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/v1/project-packages/")) ||
			(r.Method == "POST" && (r.URL.Path == "/v1/datasets" || r.URL.Path == "/v1/workloads" || r.URL.Path == "/v1/workloads/specifications")) ||
			(strings.HasPrefix(r.URL.Path, "/v1/datasets/") && (strings.Contains(r.URL.Path, "/files/") || strings.HasSuffix(r.URL.Path, "/partitions") || strings.HasSuffix(r.URL.Path, "/jobs") || strings.HasSuffix(r.URL.Path, "/applications") || r.Method == "DELETE")) {
			timeout = ingest.TransferTimeout
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		req := r.WithContext(ctx)
		mux.ServeHTTP(w, req)
		slog.Debug("http request", "method", r.Method, "route", req.Pattern, "elapsed_ms", time.Since(start).Milliseconds())
	})
}

func limitedReduction(slots chan struct{}, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			w.Header().Set("Retry-After", "2")
			problem(w, 429, "ResourceExhausted", "too many concurrent result requests")
			return
		}
		next(w, r)
	}
}

func method(w http.ResponseWriter, allowed string) {
	w.Header().Set("Allow", allowed)
	problem(w, 405, "MethodNotAllowed", "method not allowed")
}

func pathID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !validID(id) {
		problem(w, 400, "InvalidArgument", "invalid resource id")
		return "", false
	}
	return id, true
}

func submissionKey(w http.ResponseWriter, r *http.Request) (string, bool) {
	values := r.Header.Values("Idempotency-Key")
	if len(values) == 0 {
		return "", true
	}
	if len(values) != 1 || values[0] == "" || !(execution.Policy{IdempotencyKey: values[0]}).Valid() {
		problem(w, 400, "InvalidArgument", "invalid idempotency key")
		return "", false
	}
	return values[0], true
}

func (s *Server) jobs(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case "GET":
		jobs, err := s.Jobs.Recent(r.Context())
		result(w, jobs, err)
	case "POST":
		var body struct {
			Keys         []string `json:"input_keys"`
			Priority     int32    `json:"priority"`
			MaxAttempts  int32    `json:"max_attempts"`
			RetrySeconds int32    `json:"retry_seconds"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10))
		decoder.DisallowUnknownFields()
		err := decoder.Decode(&body)
		if err == nil {
			if err = decoder.Decode(new(any)); err == io.EOF {
				err = nil
			} else if err == nil {
				err = errors.New("trailing data")
			}
		}
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				problem(w, 413, "ResourceExhausted", "request too large")
				return
			}
			problem(w, 400, "InvalidArgument", "invalid JSON body")
			return
		}
		key, ok := submissionKey(w, r)
		if !ok {
			return
		}
		out, err := s.Submit(r.Context(), &pb.SubmitRequest{IdempotencyKey: key, InputKeys: body.Keys, Priority: body.Priority, MaxAttempts: body.MaxAttempts, RetrySeconds: body.RetrySeconds})
		if err != nil {
			rpcError(w, err)
			return
		}
		w.Header().Set("Location", "/v1/jobs/"+out.JobId)
		send(w, 201, map[string]string{"job_id": out.JobId})
	default:
		method(w, "GET, POST")
	}
}

// Keep this projection independent of the operator model. A line count is
// itself the complete result of a legacy job.
func (s *Server) Feed(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		method(w, "GET")
		return
	}
	w.Header().Set("Vary", "Origin")
	switch origin := r.Header.Get("Origin"); origin {
	case "http://localhost:3000", "http://127.0.0.1:3000", "http://tauri.localhost", "https://tauri.localhost", "tauri://localhost":
		w.Header().Set("Access-Control-Allow-Origin", origin)
	case "":
	default:
		problem(w, 403, "PermissionDenied", "origin denied")
		return
	}
	jobs, err := s.Jobs.Recent(r.Context())
	if err != nil {
		rpcError(w, failure(err))
		return
	}
	type progress struct {
		ID         string          `json:"id"`
		State      execution.State `json:"state"`
		Partitions int32           `json:"partitions"`
		Completed  int32           `json:"completed"`
	}
	out := make([]progress, len(jobs))
	for i, j := range jobs {
		out[i] = progress{j.ID, j.State, j.Partitions, j.Completed}
	}
	send(w, http.StatusOK, out)
}

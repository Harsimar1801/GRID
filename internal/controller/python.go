package controller

import (
	"net/http"
	"strconv"

	"grid.local/grid/internal/execution"
	"grid.local/grid/internal/ingest"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/workload/buildjob"
	"grid.local/grid/internal/workload/javajob"
	"grid.local/grid/internal/workload/nativejob"
	"grid.local/grid/internal/workload/pythonjob"
	"grid.local/grid/internal/workload/videojob"
)

func (s *Server) projectArtifact(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w, http.MethodGet)
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if s.Datasets != nil && s.Datasets.Objects != nil {
		s.serveArtifacts(w, r, "", id, r.PathValue("name"), true)
		return
	}
	raw, err := s.Jobs.PartitionResult(r.Context(), id)
	if err != nil {
		resultError(w, err)
		return
	}
	if video, parseErr := videojob.ParseResult(raw); parseErr == nil && video.Name == r.PathValue("name") {
		s.videoDownload(w, r, id, video)
		return
	}
	result, err := pythonjob.ParseResult(raw)
	if err == nil {
		for _, a := range result.Artifacts {
			if a.Name == r.PathValue("name") {
				writeProjectArtifact(w, a.Data, "", a.Name)
				return
			}
		}
	}
	if rBuild, err := buildjob.ParseResult(raw); err == nil && rBuild.Artifact != nil && rBuild.Artifact.Name == r.PathValue("name") {
		a := rBuild.Artifact
		writeProjectArtifact(w, a.Data, a.SHA256, a.Name)
		return
	}
	build, parseErr := nativejob.ParseResult(raw)
	if parseErr != nil {
		build, parseErr = javajob.ParseResult(raw)
	}
	if parseErr == nil {
		if a := build.Executable; a != nil && a.Name == r.PathValue("name") {
			writeProjectArtifact(w, a.Data, a.SHA256, a.Name)
			return
		}
		for _, a := range build.Artifacts {
			if a.Name == r.PathValue("name") {
				writeProjectArtifact(w, a.Data, a.SHA256, a.Name)
				return
			}
		}
	}
	problem(w, 404, "NotFound", "project artifact not found")
}

func writeProjectArtifact(w http.ResponseWriter, data []byte, digest, name string) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	if digest != "" {
		w.Header().Set("X-Checksum-SHA256", digest)
	}
	_, _ = w.Write(data)
}

func (s *Server) planPython(w http.ResponseWriter, r *http.Request, id, approval string, policy execution.Policy) {
	g := s.grants(r.Context())
	p := g.PythonApproval
	if p == nil || p.Parallel != nil || p.ID() != approval {
		problem(w, 403, "PermissionDenied", "Python invocation is outside controller approval")
		return
	}
	if s.Datasets == nil {
		problem(w, 503, "Unavailable", "dataset storage is disabled")
		return
	}
	if !datasetID(w, id) {
		return
	}
	key, ok := submissionKey(w, r)
	if !ok {
		return
	}
	policy.IdempotencyKey = key
	d, err := s.Datasets.Catalog.Get(r.Context(), id)
	if err != nil {
		datasetError(w, err)
		return
	}
	if len(d.Files) != 1 || d.Files[0].Hash != p.Input || d.Files[0].Size < 1 || d.Files[0].Size > pythonjob.MaxInput {
		datasetError(w, ingest.ErrInvalid)
		return
	}
	f := d.Files[0]
	m := partition.Manifest{Version: 1, DatasetID: d.ID, Format: d.Format, Files: d.Files,
		Parts: []partition.Part{{ID: f.Hash, Size: f.Size, SHA256: f.Hash, Spans: []partition.Span{{FileID: f.ID, Length: f.Size}}}}}
	job, err := s.Jobs.SubmitPython(r.Context(), m, p, policy)
	if err != nil {
		rpcError(w, failure(err))
		return
	}
	if s.Wake != nil {
		s.Wake()
	}
	w.Header().Set("Location", "/v1/jobs/"+job)
	send(w, 201, map[string]any{"job_id": job, "partitions": 1})
}

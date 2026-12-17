package controller

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"os"

	"github.com/minio/minio-go/v7"
	"grid.local/grid/internal/projectbundle"
)

func packageError(w http.ResponseWriter, err error) {
	var large *http.MaxBytesError
	switch {
	case errors.Is(err, projectbundle.ErrSize), errors.As(err, &large):
		problem(w, 413, "ResourceExhausted", "project package exceeds archive limits")
	case errors.Is(err, projectbundle.ErrInvalid):
		problem(w, 400, "InvalidArgument", "malformed or unsupported project package")
	case errors.Is(err, projectbundle.ErrIntegrity):
		problem(w, 502, "IntegrityFailure", "stored project package failed verification")
	case minio.ToErrorResponse(err).Code == "NoSuchKey":
		problem(w, 404, "NotFound", "project package not found")
	default:
		problem(w, 503, "Unavailable", "project package operation failed")
	}
}

func (s *Server) projectPackages(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("digest")
	if r.Method == http.MethodPost && id == "" {
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/zip" {
			problem(w, 415, "UnsupportedMediaType", "expected application/zip")
			return
		}
	} else if r.Method == http.MethodGet && id != "" {
		if !projectbundle.ValidDigest(id) {
			packageError(w, projectbundle.ErrInvalid)
			return
		}
	} else {
		if id == "" {
			method(w, "POST")
		} else {
			method(w, "GET")
		}
		return
	}
	if s.Datasets == nil || s.Datasets.Objects == nil {
		problem(w, 503, "Unavailable", "project storage is unavailable")
		return
	}
	if s.packageStages.Add(1) > 2 {
		s.packageStages.Add(-1)
		problem(w, 429, "ResourceExhausted", "too many concurrent project transfers")
		return
	}
	defer s.packageStages.Add(-1)
	setDatasetDeadlines(w, true)
	stage, err := os.CreateTemp("", "grid-bundle-*.zip")
	if err != nil {
		packageError(w, err)
		return
	}
	defer os.Remove(stage.Name())
	defer stage.Close()
	ctx := r.Context()
	objects := s.Datasets.Objects
	const prefix = "project-packages/v1/"
	var src io.Reader
	if id == "" {
		src = http.MaxBytesReader(w, r.Body, projectbundle.MaxArchive)
	} else {
		reader, err := objects.Open(ctx, prefix+id)
		if err != nil {
			packageError(w, err)
			return
		}
		defer reader.Close()
		src = reader
	}
	n, digest, err := projectbundle.Stage(stage, src)
	if id != "" && (errors.Is(err, projectbundle.ErrSize) || err == nil && id != digest) {
		err = projectbundle.ErrIntegrity
	}
	if err != nil {
		packageError(w, err)
		return
	}
	manifest, err := projectbundle.Inspect(stage, n)
	if err != nil {
		if id != "" {
			err = projectbundle.ErrIntegrity
		}
		packageError(w, err)
		return
	}
	if _, err = stage.Seek(0, io.SeekStart); err != nil {
		packageError(w, err)
		return
	}
	if id == "" {
		if err = objects.Put(ctx, prefix+digest, stage, n); err != nil {
			packageError(w, err)
			return
		}
		send(w, 201, map[string]any{
			"sha256": digest, "size_bytes": n, "manifest": manifest, "status": "validated",
			"logs": []string{"archive structure, manifest and file checksums verified"},
		})
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="grid-project.zip"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.Copy(w, stage)
}

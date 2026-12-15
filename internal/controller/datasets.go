package controller

import (
	"bufio"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"grid.local/grid/internal/ingest"
)

func datasetError(w http.ResponseWriter, err error) {
	var large *http.MaxBytesError
	switch {
	case errors.Is(err, ingest.ErrInUse):
		problem(w, 409, "FailedPrecondition", "dataset has an active job")
	case errors.Is(err, ingest.ErrSize), errors.As(err, &large):
		problem(w, 413, "ResourceExhausted", "upload exceeds size or file count limit")
	case errors.Is(err, ingest.ErrInvalid):
		problem(w, 400, "InvalidArgument", "malformed or unsupported dataset")
	case errors.Is(err, ingest.ErrQuota):
		problem(w, 409, "QuotaExceeded", "dataset storage quota exceeded")
	case errors.Is(err, ingest.ErrBusy):
		problem(w, 429, "ResourceExhausted", "too many concurrent uploads")
	case errors.Is(err, ingest.ErrMissing):
		problem(w, 404, "NotFound", "dataset or file not found")
	case errors.Is(err, ingest.ErrIntegrity):
		problem(w, 502, "IntegrityFailure", "stored file failed verification")
	default:
		problem(w, 503, "Unavailable", "dataset storage operation failed")
	}
}

func datasetID(w http.ResponseWriter, value string) bool {
	id, err := uuid.Parse(value)
	if err != nil || id.String() != value {
		problem(w, 400, "InvalidArgument", "invalid dataset or file ID")
		return false
	}
	return true
}

func (s *Server) datasets(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		after := r.URL.Query().Get("after")
		if after == "" {
			after = uuid.Nil.String()
		}
		if !datasetID(w, after) {
			return
		}
		const pageSize = 100
		items, err := s.Datasets.Catalog.List(r.Context(), after, pageSize+1)
		if err != nil {
			datasetError(w, err)
			return
		}
		next := ""
		if len(items) > pageSize {
			items = items[:pageSize]
			next = items[pageSize-1].ID
		}
		reserved, err := s.Datasets.Catalog.ReservedBytes(r.Context())
		if err != nil {
			datasetError(w, err)
			return
		}
		send(w, 200, struct {
			Reserved int64            `json:"reserved_bytes"`
			Datasets []ingest.Dataset `json:"datasets"`
			Next     string           `json:"next,omitempty"`
		}{reserved, items, next})
	case http.MethodPost:
		format := r.URL.Query().Get("format")
		maxFiles := int64(1)
		if format == "images" {
			maxFiles = ingest.MaxFiles
		}
		limit := min(s.Datasets.Quota, s.Datasets.MaxFile*maxFiles) + (1 << 20)
		if r.ContentLength > limit {
			datasetError(w, ingest.ErrSize)
			return
		}
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "multipart/form-data" {
			problem(w, 415, "UnsupportedMediaType", "expected multipart/form-data")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		reader, err := r.MultipartReader()
		if err != nil {
			datasetError(w, ingest.ErrInvalid)
			return
		}
		setDatasetDeadlines(w, true)
		d, err := s.Datasets.Upload(r.Context(), r.URL.Query().Get("name"), format, reader)
		if err != nil {
			w.Header().Set("Connection", "close")
			datasetError(w, err)
			return
		}
		w.Header().Set("Location", "/v1/datasets/"+d.ID)
		send(w, 201, d)
	default:
		method(w, "GET, POST")
	}
}

func (s *Server) dataset(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !datasetID(w, id) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		d, err := s.Datasets.Catalog.Get(r.Context(), id)
		if err != nil {
			datasetError(w, err)
			return
		}
		send(w, 200, d)
	case http.MethodDelete:
		setDatasetDeadlines(w, false)
		if err := s.Datasets.Remove(r.Context(), id); err != nil {
			datasetError(w, err)
			return
		}
		send(w, 204, nil)
	default:
		method(w, "GET, DELETE")
	}
}

func (s *Server) datasetFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		method(w, "GET")
		return
	}
	id, file := r.PathValue("id"), r.PathValue("file")
	if !datasetID(w, id) || !datasetID(w, file) {
		return
	}
	f, err := s.Datasets.Catalog.File(r.Context(), id, file)
	if err != nil {
		datasetError(w, err)
		return
	}
	setDatasetDeadlines(w, false)
	if r.URL.Query().Get("verify") == "true" {
		if err = s.Datasets.Verify(r.Context(), id, f); err != nil {
			datasetError(w, err)
			return
		}
		send(w, 200, f)
		return
	}
	source, err := s.Datasets.Objects.Open(r.Context(), ingest.Key(id, file))
	if err != nil {
		datasetError(w, err)
		return
	}
	defer source.Close()
	reader := bufio.NewReader(source)
	if _, err = reader.Peek(1); err != nil {
		datasetError(w, errors.Join(ingest.ErrIntegrity, err))
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
	w.Header().Set("Content-Length", strconv.FormatInt(f.Size, 10))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	if err = ingest.CopyVerified(w, reader, f); err != nil {
		panic(http.ErrAbortHandler)
	}
}

func setDatasetDeadlines(w http.ResponseWriter, readBody bool) {
	controller := http.NewResponseController(w)
	deadline := time.Now().Add(ingest.TransferTimeout)
	if readBody {
		_ = controller.SetReadDeadline(deadline)
	}
	_ = controller.SetWriteDeadline(deadline)
}

// Package ingest manages validated, immutable dataset uploads.
package ingest

import (
	"context"
	"errors"
	"io"
	"time"
)

var (
	ErrMissing   = errors.New("dataset or file not found")
	ErrInvalid   = errors.New("malformed or unsupported dataset")
	ErrSize      = errors.New("dataset upload exceeds limits")
	ErrQuota     = errors.New("dataset storage quota exceeded")
	ErrIntegrity = errors.New("stored file failed integrity verification")
	ErrInUse     = errors.New("dataset has an active job")
)

type Dataset struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Format    string    `json:"format"`
	CreatedAt time.Time `json:"created_at"`
	Size      int64     `json:"size_bytes"`
	Files     []File    `json:"files,omitempty"`
}

type File struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size_bytes"`
	Hash string `json:"sha256"`
}

func Key(datasetID, fileID string) string { return "ingested/" + datasetID + "/" + fileID }

type Catalog interface {
	ClaimCleanup(context.Context) (string, error)
	ReservedBytes(context.Context) (int64, error)
	Create(context.Context, *Dataset) error
	Reserve(context.Context, string, File, int64) error
	Publish(context.Context, string) error
	List(context.Context, string, int) ([]Dataset, error)
	Get(context.Context, string) (Dataset, error)
	File(context.Context, string, string) (File, error)
	BeginDelete(context.Context, string, bool) ([]File, error)
	FinishDelete(context.Context, string) error
}

type Objects interface {
	AbortUpload(context.Context, string) error
	Prepare(context.Context) error
	Put(context.Context, string, io.Reader, int64) error
	Open(context.Context, string) (io.ReadCloser, error)
	Delete(context.Context, string) error
}

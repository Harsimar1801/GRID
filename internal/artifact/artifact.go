package artifact

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"regexp"
	"time"
)

const DefaultQuota = 2 << 30
const DefaultRetention = 7 * 24 * time.Hour

var (
	ErrQuota      = errors.New("artifact storage quota exceeded")
	ErrExpired    = errors.New("artifact retention elapsed")
	ErrIntegrity  = errors.New("artifact unavailable or corrupt")
	ErrConcurrent = errors.New("artifact publication already exists")
	namePattern   = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$")
	digestPattern = regexp.MustCompile("^[a-f0-9]{64}$")
)

type Entry struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size_bytes"`
}

type Task struct {
	Job, Attempt, Adapter string
	Result, Config        []byte
}

type Manifest struct {
	Version   int       `json:"version"`
	Job       string    `json:"job_id"`
	Task      string    `json:"task_id"`
	Attempt   string    `json:"attempt_id"`
	ExpiresAt time.Time `json:"expires_at"`
	Entries   []Entry   `json:"artifacts"`
}

type Source struct {
	Entry
	Reader io.Reader
}

func New(id, name, kind string, data []byte) Entry {
	sum := sha256.Sum256(data)
	return Entry{ID: id, Name: name, Kind: kind, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(data))}
}

func (e Entry) Valid() bool {
	return namePattern.MatchString(e.ID) && namePattern.MatchString(e.Name) && digestPattern.MatchString(e.SHA256) && e.Size >= 0 && e.Size <= 64<<20
}

func Key(batch, id string) string { return "artifacts/v1/" + batch + "/" + id }

type Objects interface {
	Put(context.Context, string, io.Reader, int64) error
	Open(context.Context, string) (io.ReadCloser, error)
	Delete(context.Context, string) error
	AbortUpload(context.Context, string) error
}

// Verify checks length and digest before any bytes can escape to a client.
// Spool to disk so large media never occupies proportional heap space.
func Verify(ctx context.Context, objects Objects, key string, e Entry) (*os.File, error) {
	if !e.Valid() {
		return nil, ErrIntegrity
	}
	reader, err := objects.Open(ctx, key)
	if err != nil {
		return nil, ErrIntegrity
	}
	defer reader.Close()
	f, err := os.CreateTemp("", "grid-artifact-*")
	if err != nil {
		return nil, err
	}
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(sum, f), io.LimitReader(reader, e.Size+1))
	if err != nil || n != e.Size || hex.EncodeToString(sum.Sum(nil)) != e.SHA256 {
		Close(f)
		return nil, ErrIntegrity
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		Close(f)
		return nil, err
	}
	return f, nil
}

func Close(f *os.File) { f.Close(); os.Remove(f.Name()) }

package controller

import (
	"crypto/sha256"
	"log/slog"
	"os"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	pb "grid.local/grid/gen/grid/v1"
)

// Upload fragments are disposable. No cursor grants access or publishes
// data. A new stream must pass the full approval and lease check first.
type uploads struct {
	mu      sync.Mutex
	entries map[string]*fragment
	closed  bool
}

type fragment struct {
	file   *os.File
	header [32]byte
	size   int64
	expiry *time.Timer // nil while held by the sole writer
}

func (u *uploads) take(h *pb.VideoHeader) (*fragment, error) {
	raw, err := proto.Marshal(h)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid upload header")
	}
	digest := sha256.Sum256(raw)
	u.mu.Lock()
	defer u.mu.Unlock()
	unavailable := status.Error(codes.Unavailable, "upload staging busy")
	if u.closed {
		return nil, unavailable
	}
	if f := u.entries[h.AttemptId]; f != nil {
		if f.header != digest {
			return nil, status.Error(codes.FailedPrecondition, "upload identity changed")
		}
		if f.expiry == nil || !f.expiry.Stop() {
			return nil, unavailable
		}
		f.expiry = nil
		return f, nil
	}
	if len(u.entries) >= 8 {
		return nil, unavailable
	}
	file, err := os.CreateTemp("", "grid-media-out-*")
	if err != nil {
		return nil, unavailable
	}
	if u.entries == nil {
		u.entries = make(map[string]*fragment)
	}
	f := &fragment{file: file, header: digest}
	u.entries[h.AttemptId] = f
	return f, nil
}

func (u *uploads) discard(id string, f *fragment) {
	delete(u.entries, id)
	closeErr := f.file.Close()
	if err := os.Remove(f.file.Name()); err != nil || closeErr != nil {
		slog.Warn("upload staging cleanup failed")
	}
}

func (u *uploads) release(id string, keep bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	f := u.entries[id]
	if !keep || u.closed || f.size == 0 {
		u.discard(id, f)
		return
	}
	f.expiry = time.AfterFunc(20*time.Second, func() {
		u.mu.Lock()
		defer u.mu.Unlock()
		if u.entries[id] == f {
			u.discard(id, f)
		}
	})
}

// CloseUploads also makes late returns from draining handlers discard data.
func (s *Server) CloseUploads() {
	u := &s.uploads
	u.mu.Lock()
	defer u.mu.Unlock()
	u.closed = true
	for id, f := range u.entries {
		if f.expiry != nil {
			f.expiry.Stop()
			u.discard(id, f)
		}
	}
}

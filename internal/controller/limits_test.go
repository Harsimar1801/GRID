package controller

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/ingest"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/predefined"
)

type responseBytes []byte

func (r responseBytes) OpenRange(context.Context, string, int64, int64) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(r)), nil
}

func TestVerifyBeforeWorkerDelivery(t *testing.T) {
	for _, size := range []int{24, 1<<20 + 1} {
		data := bytes.Repeat([]byte("a"), size)
		part := partition.Part{Size: int64(size), SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), Spans: []partition.Span{{FileID: "file", Length: int64(size)}}}
		for _, bad := range []responseBytes{bytes.Repeat([]byte("b"), size), data[:size-1], append(bytes.Clone(data), 'b')} {
			var dst bytes.Buffer
			if err := verifiedInput(t.Context(), bad, "ds", part, &dst); !errors.Is(err, ingest.ErrIntegrity) || dst.Len() != 0 {
				t.Fatal("invalid input reached worker", size, err)
			}
		}
		var dst bytes.Buffer
		if err := verifiedInput(t.Context(), responseBytes(data), "ds", part, &dst); err != nil || !bytes.Equal(data, dst.Bytes()) {
			t.Fatal("valid input", err)
		}
	}
}

type stalledInput struct {
	grpc.ServerStreamingServer[pb.FetchInputResponse]
	release chan struct{}
	done    chan struct{}
}

func (s *stalledInput) Send(*pb.FetchInputResponse) error {
	defer close(s.done)
	<-s.release
	return nil
}

func TestStalledInputStops(t *testing.T) {
	for _, want := range []codes.Code{codes.DeadlineExceeded, codes.Unavailable} {
		stream := &stalledInput{release: make(chan struct{}), done: make(chan struct{})}
		drain := make(chan struct{})
		limit := 10 * time.Millisecond
		if want == codes.Unavailable {
			close(drain)
			limit = time.Second
		}
		err := sendInputChunk(t.Context(), drain, stream, &pb.FetchInputResponse{Data: []byte("test")}, limit)
		close(stream.release)
		if status.Code(err) != want {
			t.Fatal(err)
		}
		select {
		case <-stream.done:
		case <-time.After(time.Second):
			t.Fatal("sender still blocked")
		}
	}
}

type busyResults struct {
	Repository
	ready   chan time.Duration
	release chan struct{}
}

func (b *busyResults) OperationResults(ctx context.Context, _ string) (predefined.Config, predefined.Stream, error) {
	deadline, _ := ctx.Deadline()
	b.ready <- time.Until(deadline)
	select {
	case <-b.release:
	case <-ctx.Done():
	}
	return predefined.Config{}, nil, workload.ErrInvalid
}

func TestBoundedConcurrentResults(t *testing.T) {
	db := &busyResults{ready: make(chan time.Duration, 3), release: make(chan struct{})}
	h := (&Server{Jobs: db}).HTTP("test", func() bool { return true })
	request := func(route string) int {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/v1/jobs/814a49cb-2c64-45aa-b727-252e16aa6caa/"+route, nil)
		r.Header.Set("Authorization", "Bearer test")
		h.ServeHTTP(w, r)
		return w.Code
	}
	done := make(chan int, 3)
	for i, route := range []string{"artifact", "result", "artifact"} {
		go func() { done <- request(route) }()
		select {
		case left := <-db.ready:
			if i == 2 {
				close(db.release)
				t.Fatal("admitted excess reduction")
			}
			if left < time.Minute {
				t.Error("short aggregation deadline", left)
			}
		case code := <-done:
			if i != 2 || code != 429 {
				close(db.release)
				t.Fatal(code)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("blocked on admission")
		}
	}
	close(db.release)
	for range 2 {
		if code := <-done; code != 422 {
			t.Fatal(code)
		}
	}
	if code := request("artifact"); code != 422 {
		t.Fatal("leaked slot", code)
	}
}

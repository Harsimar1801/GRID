package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"mime/multipart"
	"os"
	"testing"
	"time"

	"grid.local/grid/internal/ingest"
	"grid.local/grid/internal/postgres"
	"grid.local/grid/internal/sandbox"
	"grid.local/grid/internal/storage"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/dataset"
)

// Only used by the serial stage probe. Time the full read, including the
// lazy S3 request and verification, rather than object handle creation.
type timedObjects struct {
	storage.Objects
	put, verify time.Duration
}

func (o *timedObjects) Put(ctx context.Context, key string, r io.Reader, size int64) error {
	start := time.Now()
	err := o.Objects.Put(ctx, key, r, size)
	o.put = time.Since(start)
	return err
}

type timedRead struct {
	io.ReadCloser
	start   time.Time
	elapsed *time.Duration
}

func (r timedRead) Close() error {
	err := r.ReadCloser.Close()
	*r.elapsed = time.Since(r.start)
	return err
}

func (o *timedObjects) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	start := time.Now()
	r, err := o.Objects.Open(ctx, key)
	if err != nil {
		return nil, err
	}
	return timedRead{r, start, &o.verify}, nil
}

func TestPerformanceStages(t *testing.T) {
	if os.Getenv("GRID_PERF_STAGES") != "true" {
		t.Skip("set GRID_PERF_STAGES=true for local S3 and pinned Docker measurements")
	}
	cfg := storageConfig(t)
	db := credentialStore(t, cfg)
	if err := postgres.Migrate(t.Context(), db.Pool); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Connect(cfg.Objects)
	if err != nil {
		t.Fatal(err)
	}
	obj := &timedObjects{Objects: store}
	svc := ingest.New(db, obj, 4<<20, 64<<20)
	ctx := t.Context()
	for _, size := range []int{64 << 10, 2 << 20} {
		data := bytes.Repeat([]byte("one two\n"), size/8)
		var buf bytes.Buffer
		m := multipart.NewWriter(&buf)
		f, err := m.CreateFormFile("file", "input.txt")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write(data); err != nil {
			t.Fatal(err)
		}
		if err = m.Close(); err != nil {
			t.Fatal(err)
		}
		for range 5 {
			obj.put, obj.verify = 0, 0
			reader := multipart.NewReader(bytes.NewReader(buf.Bytes()), m.Boundary())
			start := time.Now()
			d, err := svc.Upload(ctx, "stages", "text", reader)
			elapsed := time.Since(start)
			if err != nil {
				t.Fatal(err)
			}
			if err = svc.Remove(ctx, d.ID); err != nil {
				t.Fatal(err)
			}
			if d.Size != int64(size) || len(d.Files) != 1 || d.Files[0].Hash != fmt.Sprintf("%x", sha256.Sum256(data)) || obj.put <= 0 || obj.verify <= 0 {
				t.Fatal("unexpected upload or missing timings")
			}
			t.Logf("ingest bytes=%d total_us=%d put_us=%d verify_us=%d", size, elapsed.Microseconds(), obj.put.Microseconds(), obj.verify.Microseconds())
		}
	}
	start := time.Now()
	engine, err := sandbox.New(ctx, os.Getenv("GRID_TEST_IMAGE_ID"), 1, 128, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("sandbox_probe_ms=%d", time.Since(start).Milliseconds())
	for range 5 {
		start = time.Now()
		runCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		result, err := engine.Execute(runCtx, workload.Partition{Adapter: dataset.Name, Input: "datasets/stages"}, func(w io.Writer) error { _, err := io.WriteString(w, "x\n"); return err })
		cancel()
		if err != nil || result.Value != 1 {
			t.Fatal("unexpected line count or execution error", err)
		}
		t.Logf("one_line_sandbox_ms=%d", time.Since(start).Milliseconds())
	}
}

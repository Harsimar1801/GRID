package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/dataset"
	"grid.local/grid/internal/workload/predefined"
)

func TestQuarantinedEngineRejectsStaging(t *testing.T) {
	d := &Docker{}
	d.blocked.Store(true)
	_, err := d.Execute(t.Context(), workload.Partition{Adapter: dataset.Name, Input: "datasets/example"}, func(io.Writer) error {
		t.Fatal("staged after cleanup failure")
		return nil
	})
	if !errors.Is(err, ErrCleanup) || d.busy.Load() {
		t.Fatal("quarantine", err)
	}
}

func TestIsolationPolicy(t *testing.T) {
	d := Docker{memory: 96, image: "sha256:" + strings.Repeat("a", 64)}
	args := d.createArgs("test", "/tmp/input", 5*time.Second, dataset.Name)
	for _, required := range []string{"--pull=never", "--network=none", "--ipc=none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges",
		"--user=65532:65532", "--pids-limit=32", "--cpus=1", "--memory=96m", "--memory-swap=96m",
		"type=bind,source=/tmp/input,target=/input/data,readonly", "/output:rw,noexec,nosuid,nodev,size=1m,mode=0700,uid=65532,gid=65532",
		"--entrypoint=/grid-lines", "--rm", "GRID_TIMEOUT=5s", "GOMAXPROCS=1", "GRID_MEMORY_BYTES=100663296"} {
		if !slices.Contains(args, required) {
			t.Errorf("missing %s", required)
		}
	}
	for _, arg := range args {
		if strings.Contains(arg, "docker.sock") || strings.Contains(arg, "privileged") || strings.Contains(arg, "host:") {
			t.Fatal("unsafe runtime argument")
		}
	}
	if args[len(args)-1] != d.image {
		t.Fatal("image not pinned")
	}
	t.Setenv("GRID_TOKEN", "secret")
	t.Setenv("HTTP_PROXY", "http://proxy")
	t.Setenv("DOCKER_HOST", "tcp://remote")
	cmd := d.command(t.Context(), "/tmp/test", args...)
	if strings.Contains(strings.Join(cmd.Env, " "), "secret") || strings.Contains(strings.Join(cmd.Env, " "), "proxy") || strings.Contains(strings.Join(cmd.Args, " "), "remote") {
		t.Fatal("host configuration leaked")
	}
	for _, p := range []workload.Partition{{Adapter: "shell", Input: "datasets/a"}, {Adapter: dataset.Name, Input: "../x"}} {
		if _, err := d.Execute(t.Context(), p, nil); !errors.Is(err, workload.ErrInvalid) {
			t.Fatal(err)
		}
	}
	var c capture
	if _, err := io.Copy(&c, strings.NewReader(strings.Repeat("z", 20000))); err != nil || !c.overflow || len(c.String()) != 4096 {
		t.Fatal("unbounded log capture")
	}
}

func TestUnavailableRuntimeAndLimits(t *testing.T) {
	id := "sha256:" + strings.Repeat("b", 64)
	for _, tc := range [][3]int{{0, 128, 1}, {1, 63, 1}, {1, 4097, 1}, {1, 128, 0}} {
		if _, err := New(t.Context(), id, uint32(tc[0]), uint32(tc[1]), tc[2]); !errors.Is(err, ErrLimits) {
			t.Fatal(err)
		}
	}
	if _, err := New(t.Context(), "untrusted:latest", 1, 128, 1); !errors.Is(err, ErrImage) {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := New(t.Context(), id, 1, 128, 1); !errors.Is(err, ErrRuntime) {
		t.Fatal(err)
	}
}

func TestDockerIsolation(t *testing.T) {
	id := os.Getenv("GRID_TEST_IMAGE_ID")
	if id == "" {
		t.Skip("set GRID_TEST_IMAGE_ID to the local grid-lines:v1 image ID")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	d, err := New(ctx, id, 4, 64, 3)
	if err != nil {
		t.Fatal(err)
	}
	p := workload.Partition{Adapter: dataset.Name, Input: "datasets/a"}
	result, err := d.Execute(ctx, p, func(w io.Writer) error {
		if _, err := d.Execute(ctx, p, nil); err == nil {
			t.Fatal("exceeded single slot")
		}
		_, err := io.WriteString(w, "one\ntwo\n三")
		return err
	})
	if err != nil || result.Value != 3 {
		t.Fatal(result, err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "data")
	if err := os.WriteFile(file, []byte("line\n"), 0644); err != nil {
		t.Fatal(err)
	}
	name := "grid-lines-" + uuid.NewString()
	defer d.remove(dir, name)
	// Force the in-container watchdog to fire before processing.
	args := d.createArgs(name, file, time.Nanosecond, dataset.Name)
	if err := d.command(ctx, dir, args...).Run(); err != nil {
		t.Fatal(err)
	}
	out, err := d.command(ctx, dir, "start", "--attach", name).Output()
	if err == nil || len(out) != 0 {
		t.Fatal("watchdog failed to stop container")
	}
	if !d.remove(dir, name) {
		t.Fatal("watchdog cleanup")
	}
	// Request a tighter effective memory cap than the program expects.
	// The trusted binary must reject the mismatch before reading the data.
	args = d.createArgs(name, file, 10*time.Second, dataset.Name)
	args[slices.Index(args, "GRID_MEMORY_BYTES=67108864")] = "GRID_MEMORY_BYTES=134217728"
	if err := d.command(ctx, dir, args...).Run(); err != nil {
		t.Fatal(err)
	}
	diagnostics, err := d.command(ctx, dir, "start", "--attach", name).CombinedOutput()
	if err == nil || !strings.Contains(string(diagnostics), "isolation_failed") {
		t.Fatal("incorrect resource policy accepted")
	}
	if !d.remove(dir, name) {
		t.Fatal("rejected container cleanup")
	}

	// Cancel while Docker is preparing the new container. Execute must wait
	// for cleanup before releasing the slot, even when its caller is gone.
	interrupted, stop := context.WithCancel(ctx)
	defer stop()
	var staged string
	_, err = d.Execute(interrupted, p, func(dst io.Writer) error {
		input := dst.(*os.File)
		staged = input.Name()
		if err := input.Truncate(dataset.MaxBytes); err != nil {
			return err
		}
		time.AfterFunc(100*time.Millisecond, stop)
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal("worker cancellation", err)
	}
	if _, err := os.Stat(filepath.Dir(staged)); !os.IsNotExist(err) {
		t.Fatal("staging directory still exists")
	}
	if d.busy.Load() || d.blocked.Load() {
		t.Fatal("worker did not clean up after cancellation")
	}
}

func TestDockerPredefinedImage(t *testing.T) {
	id := os.Getenv("GRID_TEST_IMAGE_ID")
	if id == "" {
		t.Skip("set GRID_TEST_IMAGE_ID to the rebuilt trusted image")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	executor, err := New(ctx, id, 1, 64, 1)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	img.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 255})
	var input bytes.Buffer
	if err := png.Encode(&input, img); err != nil {
		t.Fatal(err)
	}
	p := workload.Partition{Adapter: predefined.Name, Operation: []byte(`{"kind":"image.grayscale"}`)}
	result, err := executor.Execute(ctx, p, func(w io.Writer) error { _, err := w.Write(input.Bytes()); return err })
	if err != nil {
		t.Fatal(err)
	}
	raw, err := predefined.ParseResult(result.Structured)
	if err != nil || raw.Metrics.RecordsOut != 1 {
		t.Fatal(raw, err)
	}
	var output predefined.ImageResult
	if err := json.Unmarshal(raw.Data, &output); err != nil {
		t.Fatal(err)
	}
	decoded, err := png.Decode(bytes.NewReader(output.Content))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, a := decoded.At(0, 0).RGBA()
	if r == 0 || r != g || g != b || a != 65535 {
		t.Fatal("unexpected grayscale pixel", r, g, b, a)
	}
}

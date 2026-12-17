package sandbox

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/workload/pythonjob"
)

func TestPythonAdmissionBeforeDataset(t *testing.T) {
	id := "sha256:" + strings.Repeat("c", 64)
	cache := pythonCache(t, id)
	cache.engine = &fakeRuntimeEngine{images: map[string]runtimeImage{id: {ID: id, OS: "linux", Size: 1024}}}
	f, digest := dependencyPackage(t, "[]")
	a := &pythonjob.Approval{Worker: "owner", Package: digest, Image: id, Version: "3.13.2", Input: strings.Repeat("b", 64), Args: []string{}, CPU: 50, RAM: 128, Seconds: 15}
	p := Python{Approval: a, Cache: cache, Bundle: f.Name()}
	reject := func() {
		t.Helper()
		requested := false
		_, err := p.Execute(t.Context(), func(io.Writer) error { requested = true; return nil })
		if !errors.Is(err, ErrApproval) || requested {
			t.Errorf("dataset requested before local approval checks, requested=%t error=%v", requested, err)
		}
	}
	reject()
	if _, err := cache.Prepare(t.Context(), runtimeprofile.Python, id); err != nil {
		t.Fatal(err)
	}
	reject()
	if _, err := cache.PrepareDependencies(t.Context(), f, digest, id); err != nil {
		t.Fatal(err)
	}
	p.Bundle, a.Package = javaBundle(t, map[string]string{"Main.java": "class Main {}"}, nil, nil)
	reject()
	p.Bundle, a.Package = f.Name(), digest
	cache.registry = runtimeprofile.Registry{}
	reject()
}

func TestPythonCancellation(t *testing.T) {
	id := os.Getenv("GRID_TEST_RUNTIME_PYTHON_IMAGE")
	if id == "" {
		t.Skip("set approved Python image ID")
	}
	cache := pythonCache(t, id)
	ctx := t.Context()
	cap, err := cache.Prepare(ctx, runtimeprofile.Python, id)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cache.Clean(ctx, runtimeprofile.Python); err != nil {
			t.Error(err)
		}
	}()
	f, err := os.Create(filepath.Join(t.TempDir(), "project.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z := zip.NewWriter(f)
	for name, content := range map[string]string{
		projectbundle.ManifestName: `{"version":1,"runtime":"python","entry_point":"main.py","inputs":[],"dependencies":[]}`,
		"main.py":                  "import time\ntime.sleep(60)\n",
	} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(w, content); err != nil {
			t.Fatal(err)
		}
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	const input = "sample"
	a := &pythonjob.Approval{Worker: "sample", Package: fmt.Sprintf("%x", sha256.Sum256(raw)), Image: id, Version: cap.Version,
		Input: fmt.Sprintf("%x", sha256.Sum256([]byte(input))), Args: []string{}, CPU: 50, RAM: 128, Seconds: 20}
	if _, err = cache.PrepareDependencies(ctx, f, a.Package, id); err != nil {
		t.Fatal(err)
	}
	adapter := Python{Cache: cache, Approval: a, Bundle: f.Name()}
	records, _, err := cache.receipts()
	if err != nil {
		t.Fatal(err)
	}
	name := pythonName(records[runtimeprofile.Python].Tag)
	engine, closeEngine, err := cache.docker()
	if err != nil {
		t.Fatal(err)
	}
	defer closeEngine()
	d := engine.(runtimeDocker)

	work, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan error, 1)
	go func() {
		_, err := adapter.Execute(work, func(w io.Writer) error { _, e := io.WriteString(w, input); return e })
		done <- err
	}()
	running := false
	for deadline := time.Now().Add(12 * time.Second); time.Now().Before(deadline); {
		state, err := d.docker.command(ctx, d.config, "inspect", "--format", "{{.State.Running}}", name).Output()
		if err == nil && strings.TrimSpace(string(state)) == "true" {
			running = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	stop()
	if err := <-done; !running || !errors.Is(err, context.Canceled) {
		t.Fatal("cancel running Python container", running, err)
	}
	out, err := d.docker.command(ctx, d.config, "ps", "-aq", "--filter", "name=^/"+name+"$").Output()
	if err != nil || len(out) != 0 {
		t.Fatal("Python container remained after cancel", err)
	}
	a.Seconds = 1
	if _, err := adapter.Execute(ctx, func(w io.Writer) error { _, e := io.WriteString(w, input); return e }); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("timeout", err)
	}
}

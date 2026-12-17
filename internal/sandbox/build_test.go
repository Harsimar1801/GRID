package sandbox

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/workload/buildjob"
)

func buildSample(t *testing.T, k runtimeprofile.Kind, script string) (string, string) {
	t.Helper()
	root := filepath.Join("../../examples/build", string(k))
	if script != "" {
		dir := t.TempDir()
		if err := os.CopyFS(dir, os.DirFS(root)); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "build.js"), []byte(script), 0600); err != nil {
			t.Fatal(err)
		}
		root = dir
	}
	var buf bytes.Buffer
	if err := projectbundle.PackDirectory(&buf, root); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "build.zip")
	if err := os.WriteFile(file, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return file, fmt.Sprintf("%x", sha256.Sum256(buf.Bytes()))
}

func TestBuildDocker(t *testing.T) {
	image := os.Getenv("GRID_TEST_BUILD_IMAGE")
	if image == "" {
		t.Skip("requires approved offline build image")
	}
	for _, kind := range []runtimeprofile.Kind{runtimeprofile.CMake, runtimeprofile.Maven, runtimeprofile.Gradle, runtimeprofile.Go, runtimeprofile.Node} {
		t.Run(string(kind), func(t *testing.T) {
			reg, err := runtimeprofile.NewRegistry([]runtimeprofile.Profile{{Kind: kind, ImageID: image}})
			if err != nil {
				t.Fatal(err)
			}
			cache, err := NewRuntimeCache(t.TempDir(), reg, 4<<30)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := cache.Clean(context.Background(), kind); err != nil {
					t.Error(err)
				}
				if _, err := os.Stat(cache.buildPath(kind)); !errors.Is(err, os.ErrNotExist) {
					t.Error("cache not cleaned")
				}
			})
			cap, err := cache.Prepare(t.Context(), kind, image)
			if err != nil {
				t.Fatal("prepare", err)
			}
			file, digest := buildSample(t, kind, "")
			a := &buildjob.Approval{Worker: "build-worker", Profile: kind, Image: image, Package: digest, Version: cap.Version, Seconds: 60, CPU: 100, RAM: 512}
			b := Build{Cache: cache, Approval: a, Bundle: file}
			run := func(hit bool) buildjob.Result {
				t.Helper()
				start := time.Now()
				raw, err := b.Execute(t.Context())
				elapsed := time.Since(start)
				if err != nil {
					t.Fatal(err)
				}
				r, err := a.Verify(raw)
				if err != nil || r.CacheHit != hit || r.Artifact == nil {
					t.Fatalf("build failed %v hit=%t stdout=%s stderr=%s", err, r.CacheHit, r.Build.Stdout, r.Build.Stderr)
				}
				t.Logf("tool=%s hit=%v elapsed=%v bytes=%d sha256=%s", a.Version, hit, elapsed, len(r.Artifact.Data), r.Artifact.SHA256)
				return r
			}
			cold := run(false)
			warm := run(true)
			if warm.Artifact.SHA256 != cold.Artifact.SHA256 || len(warm.Build.Stdout) != 0 || len(warm.Build.Stderr) != 0 {
				t.Fatal("different warm output")
			}
			switch kind {
			case runtimeprofile.Maven, runtimeprofile.Gradle:
				data := cold.Artifact.Data
				z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
				if err != nil {
					t.Fatal(err)
				}
				class, err := z.Open("Grid.class")
				if err != nil {
					t.Fatal(err)
				}
				if err = class.Close(); err != nil {
					t.Fatal(err)
				}
			case runtimeprofile.Go, runtimeprofile.CMake:
				if !bytes.Contains(cold.Artifact.Data, []byte(map[runtimeprofile.Kind]string{runtimeprofile.Go: "Cube", runtimeprofile.CMake: "dot"}[kind])) {
					t.Fatal("library missing expected symbol")
				}
			case runtimeprofile.Node:
				if string(cold.Artifact.Data) != "export default [1,4,9,16];\n" {
					t.Fatal("unexpected Node output")
				}
				if err := os.WriteFile(cache.buildPath(kind), []byte("corrupt"), 0600); err != nil {
					t.Fatal(err)
				}
				run(false)
				a.CPU = 50
				run(false)
				a.Version = "999"
				if _, err := b.Execute(t.Context()); !errors.Is(err, ErrApproval) {
					t.Fatal("wrong tool version", err)
				}
				a.Version = cap.Version
				b.Bundle, a.Package = buildSample(t, kind, `const fs = require('node:fs');
if (process.getuid() !== 65532 || fs.existsSync('/sys/class/net/eth0') ||
    fs.existsSync('/var/run/docker.sock') ||
    fs.readFileSync('/sys/fs/cgroup/memory.max','utf8').trim() !== '536870912' ||
    fs.readFileSync('/sys/fs/cgroup/pids.max','utf8').trim() !== '64' ||
    !fs.readFileSync('/sys/fs/cgroup/cpu.max','utf8').startsWith('50000 ')) process.exit(4);
console.error("expected failure"); process.exit(7);`)
				raw, err := b.Execute(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				r, err := a.Verify(raw)
				if err != nil || r.Artifact != nil || *r.Build.Exit != 7 || !bytes.Contains(r.Build.Stderr, []byte("expected failure")) {
					t.Fatal("limits/failed build", err)
				}
				if hit, err := b.cached(); hit != nil || err != nil {
					t.Fatal("cached failure")
				}
				b.Bundle, a.Package = buildSample(t, kind, "setTimeout(()=>{}, 60000);")
				a.Seconds = 2
				if _, err := b.Execute(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
					t.Fatal("timeout", err)
				}
				a.Seconds = 45
				cancelBuild(t, &b)
			}
		})
	}
}

func cancelBuild(t *testing.T, b *Build) {
	t.Helper()
	records, _, err := b.Cache.receipts()
	if err != nil {
		t.Fatal(err)
	}
	engine, closeEngine, err := b.Cache.docker()
	if err != nil {
		t.Fatal(err)
	}
	defer closeEngine()
	d := engine.(runtimeDocker)
	name := buildName(records[b.Approval.Profile].Tag)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := b.Execute(ctx); done <- err }()
	running := false
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); {
		out, err := d.docker.command(ctx, d.config, "inspect", "--format", "{{.State.Running}}", name).Output()
		if err == nil && strings.TrimSpace(string(out)) == "true" {
			running = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	cancel()
	if err := <-done; !running || !errors.Is(err, context.Canceled) {
		t.Fatal("cancel running build", running, err)
	}
	out, err := d.docker.command(t.Context(), d.config, "ps", "-aq", "--filter", "name=^/"+name+"$").Output()
	if err != nil || len(out) != 0 {
		t.Fatal("container remained", err)
	}
	if hit, err := b.cached(); err != nil || hit != nil {
		t.Fatal("cached cancellation")
	}
}

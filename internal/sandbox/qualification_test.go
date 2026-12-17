package sandbox

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"grid.local/grid/internal/runtimeprofile"
)

func pythonCache(t *testing.T, id string) *RuntimeCache {
	t.Helper()
	r, err := runtimeprofile.NewRegistry([]runtimeprofile.Profile{{Kind: runtimeprofile.Python, ImageID: id}})
	if err != nil {
		t.Fatal(err)
	}
	cache, err := NewRuntimeCache(t.TempDir(), r, 2<<30)
	if err != nil {
		t.Fatal(err)
	}
	return cache
}

func TestRuntimeIsolationApproval(t *testing.T) {
	id := "sha256:" + strings.Repeat("a", 64)
	code := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(qualification)))
	cache := pythonCache(t, id)
	fake := &fakeRuntimeEngine{images: map[string]runtimeImage{id: {ID: id, OS: "linux", Size: 900}}}
	cache.engine = fake
	ctx := t.Context()
	verify := func(want error) {
		t.Helper()
		if err := cache.VerifyIsolation(ctx, runtimeprofile.Python, id, code); !errors.Is(err, want) {
			t.Fatalf("want %v got %v", want, err)
		}
	}
	verify(ErrApproval)
	if _, err := cache.Prepare(ctx, runtimeprofile.Python, id); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		kind           runtimeprofile.Kind
		image, program string
	}{
		{runtimeprofile.Python, id, ""}, {runtimeprofile.Python, "", code},
		{runtimeprofile.Python, "latest", code}, {runtimeprofile.Python, id, fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(qualification+" ")))},
		{runtimeprofile.Java, id, code}, {"shell", id, code},
	} {
		if err := cache.VerifyIsolation(ctx, tc.kind, tc.image, tc.program); !errors.Is(err, ErrApproval) {
			t.Fatal(err)
		}
	}
	cache.limit = 899
	verify(ErrRuntimeQuota)
	cache.limit = 900
	records, _, err := cache.receipts()
	if err != nil {
		t.Fatal(err)
	}
	tag := records[runtimeprofile.Python].Tag
	for _, img := range []runtimeImage{{ID: id, OS: "linux", Size: 900, Volumes: 1}, {ID: id, OS: "linux", Size: 901}, {ID: code, OS: "linux", Size: 900}} {
		fake.images[tag] = img
		verify(ErrRuntimeImageMismatch)
	}
	delete(fake.images, tag)
	verify(ErrRuntimeImageMissing)
	if fake.probes != 1 || fake.qualifications != 0 {
		t.Fatal("unexpected execution")
	}
	fake.images[tag] = fake.images[id]
	fake.qualificationErr = ErrCleanup
	verify(ErrCleanup)
	verify(ErrApproval)
	if fake.qualifications != 1 || cache.Discover(ctx).Profiles[0].Status != runtimeprofile.Failed {
		t.Fatal("unconfirmed cleanup did not quarantine profile")
	}
}

func TestRuntimeIsolationPolicy(t *testing.T) {
	id := "sha256:" + strings.Repeat("c", 64)
	args := runtimeArgs("check", id, []string{"python3", "-I", "--version"})
	for _, required := range []string{"--no-healthcheck", "--read-only", "--network=none", "--ipc=none", "--cgroupns=private",
		"--user=65532:65532", "--security-opt=no-new-privileges", "--cap-drop=ALL", "--pull=never",
		"--cpus=0.25", "--memory=192m", "--memory-swap=192m", "--pids-limit=64", "--log-driver=none", "--entrypoint=/usr/bin/env",
		"/input:ro,noexec,nosuid,nodev,size=1m,mode=0555", "/output:rw,noexec,nosuid,nodev,size=1m,mode=0700,uid=65532,gid=65532",
		"/tmp:rw,noexec,nosuid,nodev,size=4m,mode=0700,uid=65532,gid=65532"} {
		if !slices.Contains(args, required) {
			t.Errorf("missing %s", required)
		}
	}
	for _, bad := range []string{"--mount", "--volume", "--privileged", "--env", "--device", "--cap-add", "=host", "docker.sock", "--publish"} {
		if strings.Contains(strings.Join(args, " "), bad) {
			t.Fatalf("unexpected %s", bad)
		}
	}
	if i := slices.Index(args, id); i < 0 || args[i+1] != "-i" {
		t.Fatal("environment not cleared")
	}
}

func TestRuntimeIsolationDocker(t *testing.T) {
	id := os.Getenv("GRID_TEST_RUNTIME_PYTHON_IMAGE")
	if id == "" {
		t.Skip("requires reviewed local Python image")
	}
	ctx := t.Context()
	cache := pythonCache(t, id)
	t.Setenv("GRID_TEST_PRIVATE", "never-forward")
	if _, err := cache.Prepare(ctx, runtimeprofile.Python, id); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cache.Clean(context.Background(), runtimeprofile.Python); err != nil {
			t.Error(err)
		}
	}()
	code := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(qualification)))
	if err := cache.VerifyIsolation(ctx, runtimeprofile.Python, id, code); err != nil {
		t.Fatal(err)
	}
	records, _, err := cache.receipts()
	if err != nil {
		t.Fatal(err)
	}
	name := probeName(records[runtimeprofile.Python].Tag)
	engine, closeEngine, err := cache.docker()
	if err != nil {
		t.Fatal(err)
	}
	defer closeEngine()
	d := engine.(runtimeDocker)
	checkRemoved := func() {
		t.Helper()
		out, err := d.docker.command(ctx, d.config, "ps", "-aq", "--filter", "name=^/"+name+"$").Output()
		if err != nil || len(out) != 0 {
			t.Fatal("residual container", err)
		}
	}
	checkRemoved()
	slow := []string{"python3", "-I", "-S", "-c", "import time; time.sleep(15)"}
	short, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if _, err := d.runIsolated(short, id, name, slow, ""); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	checkRemoved()
	work, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan error, 1)
	go func() { _, err := d.runIsolated(work, id, name, slow, ""); done <- err }()
	running := false
	for until := time.Now().Add(10 * time.Second); time.Now().Before(until); {
		state, err := d.docker.command(ctx, d.config, "inspect", "--format", "{{.State.Running}}", name).Output()
		if err == nil && strings.TrimSpace(string(state)) == "true" {
			running = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	stop()
	if err := <-done; !running || !errors.Is(err, context.Canceled) {
		t.Fatal("cancel running container", running, err)
	}
	checkRemoved()
}

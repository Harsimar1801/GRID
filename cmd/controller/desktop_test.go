package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/pki"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/storage"
)

// Drive the actual sidecar over anonymous pipes. Only stdin EOF should be
// needed to leave the cluster, including on Windows without POSIX signals.
func TestDesktopAgent(t *testing.T) {
	image := os.Getenv("GRID_TEST_IMAGE_ID")
	if image == "" {
		t.Skip("set GRID_TEST_IMAGE_ID for a trusted local image")
	}
	cfg := storageConfig(t)
	cfg.Scheduling = scheduler.Defaults()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	dir := t.TempDir()
	binary := filepath.Join(dir, "grid-worker.exe")
	if err := exec.CommandContext(ctx, "go", "build", "-o", binary, "../worker").Run(); err != nil {
		t.Fatal(err)
	}
	l := start(t, cfg)
	fp, err := pki.Issue(cfg.TLSDir, filepath.Join(dir, "bundle"), "desktop-test")
	if err != nil {
		t.Fatal(err)
	}
	if err = credentialStore(t, cfg).Approve(ctx, "desktop-test", fp); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Connect(cfg.Objects)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	key := "datasets/desktop-" + uuid.NewString()
	if err = store.Put(ctx, key, strings.NewReader("a\nb\n"), 4); err != nil {
		t.Fatal(err)
	}
	defer store.Delete(ctx, key)
	job, err := l.rpc.Submit(ctx, &pb.SubmitRequest{InputKeys: []string{key}, MaxAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	settings := map[string]any{"address": l.cfg.RPC, "cpu": 2, "ram": 128, "tasks": 2, "minimum": 0, "drain": 0, "image": image}
	var pin string
	for _, action := range []string{"enroll", "start"} {
		cmd := exec.CommandContext(ctx, binary, "--desktop")
		cmd.Dir = dir
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err = cmd.Start(); err != nil {
			t.Fatal(err)
		}
		if err = json.NewEncoder(in).Encode(map[string]any{"action": action, "settings": settings, "pin": pin, "consent": action == "start"}); err != nil {
			t.Fatal(err)
		}
		frames := bufio.NewScanner(out)
		seen := map[string]bool{}
		for frames.Scan() {
			line := frames.Text()
			for _, secret := range []string{"session_id", "lease_id", "PRIVATE KEY", cfg.Token, key} {
				if strings.Contains(line, secret) {
					t.Fatal("private data in event")
				}
			}
			var v struct {
				Msg, State, Fingerprint, Operation string
				Success                            bool
			}
			if err = json.Unmarshal(frames.Bytes(), &v); err != nil {
				t.Fatal(err)
			}
			seen[v.Msg] = true
			seen[v.State] = true
			switch v.Msg {
			case "enrolled":
				pin = v.Fingerprint
			case "execution started":
				if action != "start" || v.Operation == "" {
					t.Fatal("unexpected execution")
				}
			case "execution reported":
				if !v.Success {
					t.Fatal("execution failed")
				}
				if err = in.Close(); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err = frames.Err(); err != nil && err != io.EOF {
			t.Fatal(err)
		}
		if err = cmd.Wait(); err != nil || !seen["registered"] || !seen["stopped"] || seen["worker departure unconfirmed"] {
			t.Fatal(action, err, seen)
		}
		if action == "enroll" && (len(pin) != 64 || seen["worker telemetry accepted"] || seen["isolated execution enabled"]) {
			t.Fatal("enrollment must only register")
		}
		if action == "start" && (!seen["worker telemetry accepted"] || !seen["execution started"] || !seen["execution ended"] || !seen["execution reported"]) {
			t.Fatal("incomplete event sequence")
		}
	}
	got, err := l.rpc.Inspect(ctx, &pb.InspectRequest{JobId: job.JobId})
	if err != nil || got.Lines != 2 || got.Completed != 1 {
		t.Fatal("result", err)
	}
}

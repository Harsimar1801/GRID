package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	pb "grid.local/grid/gen/grid/v1"
	"grid.local/grid/internal/pairing"
	"grid.local/grid/internal/pki"
	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/storage"
)

// Exercise the extracted release sidecar. No real profile, startup setting or
// LAN listener is involved. The same worker must rejoin after an actual restart.
func TestPackagedDesktop(t *testing.T) {
	exe := os.Getenv("GRID_TEST_DESKTOP_WORKER")
	if !filepath.IsAbs(exe) {
		t.Skip("set GRID_TEST_DESKTOP_WORKER to the verified extracted sidecar")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Second)
	defer cancel()
	cfg := storageConfig(t)
	cfg.Scheduling = scheduler.Defaults()
	l := start(t, cfg)
	db := credentialStore(t, cfg)
	dir := t.TempDir()
	settings := map[string]any{"address": l.cfg.RPC, "cpu": 1, "ram": 512, "tasks": 1}
	code := pairing.Code()
	pin := ""
	run := func(action string, onFrame func(map[string]any) bool) {
		t.Helper()
		cmd := exec.CommandContext(ctx, exe, "--desktop")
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
		defer in.Close()
		request := map[string]any{"action": action, "settings": settings, "consent": true, "pin": pin}
		if action == "setup-pair" {
			request["code"] = code
		}
		if json.NewEncoder(in).Encode(request) != nil {
			t.Fatal("pipe")
		}
		frames := bufio.NewScanner(out)
		for frames.Scan() {
			if strings.Contains(frames.Text(), code) || strings.Contains(frames.Text(), "PRIVATE KEY") {
				t.Fatal("credential in logs")
			}
			var v map[string]any
			if json.Unmarshal(frames.Bytes(), &v) != nil {
				t.Fatal("invalid frame")
			}
			if v["msg"] == "desktop error" {
				t.Error(v["reason"])
			}
			if onFrame(v) {
				in.Close()
			}
		}
		if err = cmd.Wait(); err != nil || frames.Err() != nil {
			t.Fatal(action, err, frames.Err())
		}
	}
	run("setup-prepare", func(v map[string]any) bool {
		if v["msg"] == "setup prepared" {
			settings["image"] = v["image"]
		}
		return false
	})
	if settings["image"] == nil {
		t.Fatal("missing runtime pin")
	}
	listener, e := net.Listen("tcp4", "127.0.0.1:"+pairing.Port)
	if e != nil {
		t.Fatal(e)
	}
	rpc := l.cfg.RPC
	done := make(chan error, 1)
	go func() {
		done <- pairing.Serve(ctx, listener, rpc, cfg.TLSDir, code, func(path string) error {
			fp, e := pki.Issue(cfg.TLSDir, path, "packaged")
			if e != nil {
				return e
			}
			return db.Approve(ctx, "packaged", fp)
		})
	}()
	run("setup-pair", func(v map[string]any) bool {
		if v["msg"] == "enrolled" {
			pin, _ = v["fingerprint"].(string)
		}
		if v["msg"] == "isolated execution enabled" {
			t.Fatal("automatic start")
		}
		return false
	})
	if len(pin) != 64 {
		t.Fatal("registration failed")
	}
	if e = <-done; e != nil {
		t.Fatal(e)
	}
	verified := false
	run("setup-test", func(v map[string]any) bool { verified = verified || v["msg"] == "setup verified"; return false })
	if !verified {
		t.Fatal("missing TLS check")
	}
	store, e := storage.Connect(cfg.Objects)
	if e != nil {
		t.Fatal(e)
	}
	key := "datasets/packaged-" + uuid.NewString()
	if e = store.Put(ctx, key, strings.NewReader("a\nb\n"), 4); e != nil {
		t.Fatal(e)
	}
	defer store.Delete(ctx, key)
	stopped, restarted, complete := false, false, false
	var id string
	run("start", func(v map[string]any) bool {
		switch v["state"] {
		case "registered":
			if !stopped {
				l.stop()
				stopped = true
			} else if restarted && id == "" {
				job, err := l.rpc.Submit(ctx, &pb.SubmitRequest{InputKeys: []string{key}, MaxAttempts: 1})
				if err != nil {
					t.Fatal(err)
				}
				id = job.JobId
			}
		case "reconnecting":
			if stopped && !restarted {
				l = start(t, l.cfg)
				restarted = true
			}
		}
		if v["msg"] == "execution reported" {
			complete = v["success"] == true
			return true
		}
		return false
	})
	if !complete || !restarted || id == "" {
		t.Fatal("no successful execution after reconnect")
	}
	result, e := l.rpc.Inspect(ctx, &pb.InspectRequest{JobId: id})
	if e != nil || result.Lines != 2 || result.Completed != 1 {
		t.Fatal("incorrect output")
	}
}

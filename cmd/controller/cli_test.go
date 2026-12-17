package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise the shipped binary through the real operator handler and store.
func TestOperatorCLI(t *testing.T) {
	binary := os.Getenv("GRID_TEST_CLI_BIN")
	if binary == "" {
		t.Skip("set GRID_TEST_CLI_BIN to the absolute path of a built CLI")
	}
	if !filepath.IsAbs(binary) {
		t.Fatal("GRID_TEST_CLI_BIN must be absolute")
	}
	live := start(t, isolated(t))
	dir := t.TempDir()
	call := func(token string, args ...string) ([]byte, error) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), binary, append([]string{"--profile", "integration"}, args...)...)
		cmd.Env = append(cmd.Environ(), "APPDATA="+dir, "XDG_CONFIG_HOME="+dir, "GRID_TOKEN="+token)
		return cmd.Output()
	}
	invoke := func(args ...string) []byte {
		t.Helper()
		out, err := call(live.cfg.Token, args...)
		if err != nil {
			if exit, ok := err.(*exec.ExitError); ok {
				t.Fatalf("%v: %s", args, exit.Stderr)
			}
			t.Fatal(args, err)
		}
		return out
	}
	invoke("profile", "set", "http://"+live.cfg.HTTP)
	invoke("auth", "status")
	if out, err := call("invalid-fixture", "cluster", "status"); err == nil || len(out) != 0 {
		t.Fatal("unauthenticated cluster request accepted")
	}
	var cluster struct{ ID string }
	if err := json.Unmarshal(invoke("cluster", "status"), &cluster); err != nil || cluster.ID == "" {
		t.Fatal("missing cluster status", err)
	}
	invoke("workers", "list")
	invoke("runtimes", "list")
	spec := filepath.Join(dir, "spec.json")
	if err := os.WriteFile(spec, []byte(`{"version":1,"category":"dataset","runtime":{"adapter":{"name":"dataset.lines","version":1}},"inputs":[{"kind":"dataset-object","ref":"datasets/cli-fixture"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	var job struct {
		ID string `json:"job_id"`
	}
	first := invoke("workload", "submit", spec, "--idempotency-key", "cli-fixture")
	if err := json.Unmarshal(first, &job); err != nil || job.ID == "" {
		t.Fatal("missing job", err)
	}
	if second := invoke("workload", "submit", spec, "--idempotency-key", "cli-fixture"); string(first) != string(second) {
		t.Fatal("submission replay changed")
	}
	invoke("workload", "status", job.ID, "--tasks")
	invoke("workload", "cancel", job.ID)
	if out := invoke("workload", "status", job.ID); !strings.Contains(string(out), `"cancelled"`) {
		t.Fatal("missing cancellation")
	}
}

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRuntimeSettingsWithoutParticipation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "registry.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"profiles":[{"kind":"gcc","image_id":"sha256:`+strings.Repeat("a", 64)+`"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"GRID_WORKER_RUNTIME_REGISTRY": path, "GRID_RUNTIME_CACHE_BYTES": "1048576", "GRID_WORKER_STATE_DIR": dir}
	get := func(key string) string { return env[key] }
	c, err := read("runtime", get)
	if err != nil || c.Participate || c.RuntimeCacheBytes != 1048576 || len(c.RuntimeProfiles.Profiles()) != 1 || c.WorkerStateDir != dir {
		t.Fatal(c.RuntimeCacheBytes, err)
	}
	c, err = read("worker", get)
	if err != nil || c.Participate || len(c.RuntimeProfiles.Profiles()) != 0 {
		t.Fatal("implicit participation", err)
	}
	env["GRID_RUNTIME_CACHE_BYTES"] = "-1"
	if _, err = read("runtime", get); err == nil {
		t.Fatal("accepted invalid budget")
	}
}

package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"grid.local/grid/internal/workload/buildjob"
)

func TestBuildWorkerConsent(t *testing.T) {
	dir := t.TempDir()
	image := "sha256:" + strings.Repeat("a", 64)
	a := buildjob.Approval{Worker: "owner", Profile: "node", Image: image, Package: strings.Repeat("a", 64), Version: "18", CPU: 50, RAM: 512, Seconds: 60}
	approval, registry := filepath.Join(dir, "approval.json"), filepath.Join(dir, "registry.json")
	if err := os.WriteFile(approval, a.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(registry, []byte(fmt.Sprintf(`{"version":1,"profiles":[{"kind":"node","image_id":%q}]}`, image)), 0600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"GRID_RPC_ADDR": "127.0.0.1:55051", "GRID_CPU_SLOTS": "1", "GRID_MEMORY_MIB": "512", "GRID_WORKER_ID": "owner", "GRID_WORKER_BUILD_APPROVAL": approval, "GRID_WORKER_RUNTIME_REGISTRY": registry, "GRID_RUNTIME_CACHE_BYTES": "4294967296", "GRID_EXECUTION_IMAGE_ID": image, "GRID_WORKER_BUILD_BUNDLE": "example.zip"}
	if cfg, err := WorkerSettings(env); err != nil || cfg.Participate || cfg.BuildApproval != nil {
		t.Fatal("implicit participation", err)
	}
	env["GRID_PARTICIPATE"] = "true"
	if cfg, err := WorkerSettings(env); err != nil || cfg.BuildApproval.ID() != a.ID() {
		t.Fatal("approved", err)
	}
	for key, value := range map[string]string{"GRID_MEMORY_MIB": "256", "GRID_WORKER_ID": "another", "GRID_WORKER_RUNTIME_REGISTRY": "", "GRID_RUNTIME_CACHE_BYTES": "0", "GRID_RPC_ADDR": "192.0.2.1:55051", "GRID_WORKER_BUILD_BUNDLE": ""} {
		old := env[key]
		env[key] = value
		if _, err := WorkerSettings(env); err == nil {
			t.Error("accepted", key)
		}
		env[key] = old
	}
}

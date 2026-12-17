package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"grid.local/grid/internal/workload/sciencejob"
)

func TestScientificWorkerConsent(t *testing.T) {
	dir := t.TempDir()
	image := "sha256:" + strings.Repeat("a", 64)
	a := sciencejob.Approval{Worker: "owner", Image: image, Operation: sciencejob.Operation{Statistics: &sciencejob.Statistics{Values: []float64{1, 2}}}, Version: "2.3.5+scipy1.16.3", CPU: 50, RAM: 512, Seconds: 60}
	approval, registry := filepath.Join(dir, "approval.json"), filepath.Join(dir, "registry.json")
	if err := os.WriteFile(approval, a.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(registry, []byte(fmt.Sprintf(`{"version":1,"profiles":[{"kind":"scientific","image_id":%q}]}`, image)), 0600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"GRID_RPC_ADDR": "127.0.0.1:55051", "GRID_CPU_SLOTS": "1", "GRID_MEMORY_MIB": "512", "GRID_WORKER_ID": "owner", "GRID_WORKER_SCIENTIFIC_APPROVAL": approval, "GRID_WORKER_RUNTIME_REGISTRY": registry, "GRID_RUNTIME_CACHE_BYTES": "4294967296", "GRID_EXECUTION_IMAGE_ID": image}
	if cfg, err := WorkerSettings(env); err != nil || cfg.Participate || cfg.ScientificApproval != nil {
		t.Fatal("implicit participation", err)
	}
	env["GRID_PARTICIPATE"] = "true"
	if cfg, err := WorkerSettings(env); err != nil || cfg.ScientificApproval.ID() != a.ID() {
		t.Fatal("approved", err)
	}
	for key, value := range map[string]string{"GRID_MEMORY_MIB": "256", "GRID_WORKER_ID": "another", "GRID_WORKER_RUNTIME_REGISTRY": "", "GRID_RUNTIME_CACHE_BYTES": "0", "GRID_RPC_ADDR": "192.0.2.1:55051"} {
		old := env[key]
		env[key] = value
		if _, err := WorkerSettings(env); err == nil {
			t.Error("accepted", key)
		}
		env[key] = old
	}
}

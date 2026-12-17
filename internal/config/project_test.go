package config

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"grid.local/grid/internal/project"
)

func TestWorkerProjectOptIn(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	image := "sha256:" + strings.Repeat("a", 64)
	raw, _ := json.Marshal(project.Manifest{Runtime: project.Runtime, Image: image, Column: "amount", Workers: []string{"approved"}})
	signed, err := project.Sign(raw, key.Seed())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "project.json")
	if err = os.WriteFile(path, signed, 0600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"GRID_RPC_ADDR": "127.0.0.1:55051", "GRID_CPU_SLOTS": "1", "GRID_MEMORY_MIB": "128", "GRID_WORKER_PROJECT": path, "GRID_PROJECT_SIGNER": hex.EncodeToString(pub), "GRID_EXECUTION_IMAGE_ID": image, "GRID_WORKER_ID": "approved"}
	if c, err := WorkerSettings(env); err != nil || c.Participate || c.Project != nil {
		t.Fatal("implicit participation", err)
	}
	env["GRID_PARTICIPATE"] = "true"
	if c, err := WorkerSettings(env); err != nil || c.Project == nil {
		t.Fatal("approved worker", err)
	}
	for field, value := range map[string]string{"GRID_RPC_ADDR": "192.0.2.1:55051", "GRID_WORKER_ID": "other", "GRID_EXECUTION_IMAGE_ID": "sha256:" + strings.Repeat("b", 64), "GRID_PROJECT_SIGNER": ""} {
		old := env[field]
		env[field] = value
		if _, err := WorkerSettings(env); err == nil {
			t.Error("accepted mismatch", field)
		}
		env[field] = old
	}
}

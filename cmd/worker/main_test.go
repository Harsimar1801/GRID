package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"grid.local/grid/internal/config"
)

func TestDisabledWorkerLeavesNoIdentity(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "profile")
	if err := run(t.Context(), config.Config{WorkerStateDir: dir}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("disabled worker touched its profile", err)
	}
}

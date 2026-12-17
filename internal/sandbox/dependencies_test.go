package sandbox

import (
	"archive/zip"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/runtimeprofile"
)

func dependencyPackage(t *testing.T, deps string) (*os.File, string) {
	t.Helper()
	f, err := os.Create(filepath.Join(t.TempDir(), "project.zip"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	z := zip.NewWriter(f)
	for name, body := range map[string]string{
		"grid.json": `{"version":1,"runtime":"python","entry_point":"main.py","inputs":[],"dependencies":` + deps + `}`,
		"main.py":   "raise AssertionError('project code should never run')",
	} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	return f, fmt.Sprintf("%x", sha256.Sum256(raw))
}

func TestDependencyPreparationCache(t *testing.T) {
	id := "sha256:" + strings.Repeat("b", 64)
	cache := pythonCache(t, id)
	engine := &fakeRuntimeEngine{images: map[string]runtimeImage{id: {ID: id, OS: "linux", Size: 500}}}
	cache.engine = engine
	ctx := t.Context()
	f, digest := dependencyPackage(t, `[{"name":"demo","version":"1.2"}]`)
	prep := func(digest, image string) (DependencyPreparation, error) {
		t.Helper()
		if _, err := f.Seek(0, 0); err != nil {
			t.Fatal(err)
		}
		return cache.PrepareDependencies(ctx, f, digest, image)
	}
	if _, err := prep(digest, id); !errors.Is(err, ErrApproval) {
		t.Fatal(err)
	}
	if _, err := cache.Prepare(ctx, runtimeprofile.Python, id); err != nil {
		t.Fatal(err)
	}
	if _, err := prep(strings.Repeat("a", 64), id); !errors.Is(err, projectbundle.ErrIntegrity) {
		t.Fatal(err)
	}
	engine.qualificationErr = errDependencyMismatch
	if status, err := prep(digest, id); !errors.Is(err, errDependencyMismatch) || status.Status != "failed" {
		t.Fatal(status, err)
	}
	engine.qualificationErr = nil
	for _, hit := range []bool{false, true} {
		if status, err := prep(digest, id); err != nil || status.Status != "ready" || status.CacheHit != hit {
			t.Fatal(status, err)
		}
	}
	if engine.qualifications != 2 {
		t.Fatal(engine.qualifications)
	}
	if err := cache.Clean(ctx, runtimeprofile.Python); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Prepare(ctx, runtimeprofile.Python, id); err != nil {
		t.Fatal(err)
	}
	if status, err := prep(digest, id); err != nil || status.CacheHit {
		t.Fatal(status, err)
	}
}

func TestDependencyPreparationDocker(t *testing.T) {
	id := os.Getenv("GRID_TEST_RUNTIME_PYTHON_IMAGE")
	if id == "" {
		t.Skip("requires approved local Python image")
	}
	cache := pythonCache(t, id)
	if _, err := cache.Prepare(t.Context(), runtimeprofile.Python, id); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cache.Clean(t.Context(), runtimeprofile.Python); err != nil {
			t.Error(err)
		}
	}()
	good, digest := dependencyPackage(t, `[]`)
	if report, err := cache.PrepareDependencies(t.Context(), good, digest, id); err != nil || report.Status != "ready" {
		t.Fatal(report, err)
	}
	bad, digest := dependencyPackage(t, `[{"name":"grid-fixture-not-installed","version":"1.0"}]`)
	if _, err := cache.PrepareDependencies(t.Context(), bad, digest, id); !errors.Is(err, errDependencyMismatch) {
		t.Fatal(err)
	}
}

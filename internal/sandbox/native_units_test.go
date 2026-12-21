package sandbox

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/workload/nativejob"
)

func TestNativeCompileUnitCache(t *testing.T) {
	image := os.Getenv("GRID_TEST_NATIVE_IMAGE")
	if image == "" {
		t.Skip("set reviewed native image pin")
	}
	ctx := t.Context()
	registry, err := runtimeprofile.NewRegistry([]runtimeprofile.Profile{{Kind: runtimeprofile.GCC, ImageID: image}})
	if err != nil {
		t.Fatal(err)
	}
	cache, err := NewRuntimeCache(t.TempDir(), registry, 3<<30)
	if err != nil {
		t.Fatal(err)
	}
	cap, err := cache.Prepare(ctx, runtimeprofile.GCC, image)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cache.Clean(context.Background(), runtimeprofile.GCC); err != nil {
			t.Error(err)
		}
	})
	makeProject := func(sum string) (string, string) {
		dir := t.TempDir()
		files := map[string]string{
			"grid.json": `{"version":1,"runtime":"gcc","sources":["main.c","sum.c"],"inputs":[],"dependencies":[]}`,
			"main.c":    "#include <stdio.h>\nint sum(void);\nint main(void) { printf(\"%d\\n\", sum()); return 0; }\n",
			"sum.c":     sum,
		}
		for name, text := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0644); err != nil {
				t.Fatal(err)
			}
		}
		f, err := os.Create(filepath.Join(t.TempDir(), "project.zip"))
		if err != nil {
			t.Fatal(err)
		}
		e := projectbundle.PackDirectory(f, dir)
		if closeErr := f.Close(); e != nil || closeErr != nil {
			t.Fatal(e, closeErr)
		}
		raw, e := os.ReadFile(f.Name())
		if e != nil {
			t.Fatal(e)
		}
		return f.Name(), fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	bundle, hash := makeProject("int sum(void) { return 55; }\n")
	approval := &nativejob.Approval{Placement: runtimeprofile.Placement{Architecture: runtime.GOARCH}, Worker: "test", Adapter: nativejob.C,
		Package: hash, Compiler: runtimeprofile.GCC, Image: image, Version: cap.Version, Standard: "c17", Flags: []string{"-O2"},
		Run: true, CPU: 100, RAM: 256, BuildSeconds: 25, RunSeconds: 25, Units: []string{"main.c", "sum.c"}}
	runner := Native{Cache: cache, Approval: approval, Bundle: bundle}
	unit := func(index int, hit bool) []byte {
		t.Helper()
		raw, e := runner.ExecuteGraph(ctx, index, 2, nil)
		if e != nil {
			t.Fatal(e)
		}
		u, e := approval.VerifyUnit(index, raw)
		if e != nil || u.CacheHit != hit {
			t.Fatal("unexpected object cache status", u.CacheHit, e)
		}
		return raw
	}
	first := unit(0, false)
	second := unit(1, false)
	unit(0, true)
	key := approval.UnitKey(0)
	cacheFile := filepath.Join(cache.dir, "gcc-unit-"+key+".json")
	if err := os.WriteFile(cacheFile, []byte("bad cache"), 0600); err != nil {
		t.Fatal(err)
	}
	unit(0, false)
	unit(0, true)
	output, err := runner.ExecuteGraph(ctx, 2, 2, func(_ context.Context, i int) ([]byte, error) {
		return [][]byte{first, second}[i], nil
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := nativejob.ParseResult(output)
	if err != nil || result.Run == nil || strings.TrimSpace(string(result.Run.Stdout)) != "55" {
		t.Fatal(err, result.Run)
	}
	if _, err = runner.ExecuteGraph(ctx, 2, 2, func(context.Context, int) ([]byte, error) { return first, nil }); !errors.Is(err, nativejob.ErrInvalid) {
		t.Fatal("duplicate dependency accepted", err)
	}
	runner.Bundle, approval.Package = makeProject("int sum(void) { this must fail; }\n")
	if approval.UnitKey(0) == key {
		t.Fatal("cache key ignored changed project")
	}
	if _, err = runner.ExecuteGraph(ctx, 1, 2, nil); !errors.Is(err, nativejob.ErrInvalid) {
		t.Fatal("invalid C source accepted", err)
	}
}

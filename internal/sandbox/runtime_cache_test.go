package sandbox

import (
	"context"
	"errors"
	"strings"
	"testing"

	"grid.local/grid/internal/runtimeprofile"
)

type fakeRuntimeEngine struct {
	images                 map[string]runtimeImage
	probes, tags, removals int
	probeErr               error
	qualifications         int
	qualificationErr       error
}

func (f *fakeRuntimeEngine) verifyDependencies(context.Context, string, string, string) error {
	f.qualifications++
	return f.qualificationErr
}
func (f *fakeRuntimeEngine) qualifyPython(context.Context, string, string) error {
	f.qualifications++
	return f.qualificationErr
}
func (f *fakeRuntimeEngine) inspect(_ context.Context, ref string) (runtimeImage, error) {
	if img, ok := f.images[ref]; ok {
		return img, nil
	}
	return runtimeImage{}, ErrRuntimeImageMissing
}
func (f *fakeRuntimeEngine) probe(context.Context, runtimeprofile.Kind, string, string) (string, error) {
	f.probes++
	return "3.13.2", f.probeErr
}
func (f *fakeRuntimeEngine) tag(_ context.Context, id, tag string) error {
	f.tags++
	f.images[tag] = f.images[id]
	return nil
}
func (f *fakeRuntimeEngine) untag(_ context.Context, tag string) error {
	f.removals++
	delete(f.images, tag)
	return nil
}
func (f *fakeRuntimeEngine) removeProbe(string) bool { return true }

type interruptedRuntime struct {
	*fakeRuntimeEngine
	blocked string
}

func (e *interruptedRuntime) removeProbe(name string) bool { return name != e.blocked }

func TestRuntimeCacheReconcilesBeforeReuse(t *testing.T) {
	id := "sha256:" + strings.Repeat("a", 64)
	for _, kind := range []runtimeprofile.Kind{runtimeprofile.Python, runtimeprofile.GCC, runtimeprofile.Clang, runtimeprofile.Java, runtimeprofile.FFmpeg, runtimeprofile.Node, runtimeprofile.Scientific} {
		t.Run(string(kind), func(t *testing.T) {
			r, err := runtimeprofile.NewRegistry([]runtimeprofile.Profile{{Kind: kind, ImageID: id}})
			if err != nil {
				t.Fatal(err)
			}
			cache, err := NewRuntimeCache(t.TempDir(), r, 2<<30)
			if err != nil {
				t.Fatal(err)
			}
			e := &interruptedRuntime{fakeRuntimeEngine: &fakeRuntimeEngine{images: map[string]runtimeImage{id: {ID: id, OS: "linux", Size: 1024}}}}
			cache.engine = e
			prepare := func() error { _, err := cache.Prepare(t.Context(), kind, id); return err }
			if err := prepare(); err != nil {
				t.Fatal(err)
			}
			receipts, _, err := cache.receipts()
			if err != nil {
				t.Fatal(err)
			}
			tag := receipts[kind].Tag
			switch kind {
			case runtimeprofile.Python:
				e.blocked = pythonName(tag)
			case runtimeprofile.GCC, runtimeprofile.Clang:
				e.blocked = nativeName(tag, "run")
			case runtimeprofile.Java:
				e.blocked = javaName(tag, "compile")
			case runtimeprofile.Node:
				e.blocked = buildName(tag)
			case runtimeprofile.FFmpeg:
				e.blocked = videoName(tag)
			case runtimeprofile.Scientific:
				e.blocked = probeName(tag)
			}
			for range 2 {
				if err := prepare(); !errors.Is(err, ErrCleanup) || e.probes != 1 {
					t.Fatal("reused profile with unconfirmed cleanup", err)
				}
				if cache.Discover(t.Context()).Profiles[0].Status != runtimeprofile.Failed {
					t.Fatal("profile still available")
				}
			}
			e.blocked = ""
			if err := prepare(); err != nil || e.probes != 2 {
				t.Fatal("expected requalification after cleanup", err)
			}
		})
	}
}

func TestRuntimeCacheConsentQuotaAndCleanup(t *testing.T) {
	id := "sha256:" + strings.Repeat("a", 64)
	different := "sha256:" + strings.Repeat("b", 64)
	approved := runtimeprofile.Profile{Kind: runtimeprofile.Python, ImageID: id}
	r, err := runtimeprofile.NewRegistry([]runtimeprofile.Profile{approved})
	if err != nil {
		t.Fatal(err)
	}
	cache, err := NewRuntimeCache(t.TempDir(), r, 80)
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeRuntimeEngine{images: map[string]runtimeImage{}}
	cache.engine = fake
	ctx := t.Context()
	get := func(want runtimeprofile.Status) {
		t.Helper()
		s := cache.Discover(ctx)
		if !s.Valid() || len(s.Profiles) != 1 || s.Profiles[0].Status != want {
			t.Fatalf("want %s, got %+v", want, s)
		}
	}
	get(runtimeprofile.Missing)
	fake.images[id] = runtimeImage{ID: id, OS: "linux", Size: 90}
	get(runtimeprofile.OverBudget)
	if _, err = cache.Prepare(ctx, runtimeprofile.Python, different); err == nil {
		t.Fatal("no consent")
	}
	if _, err = cache.Prepare(ctx, runtimeprofile.Python, id); !errors.Is(err, ErrRuntimeQuota) {
		t.Fatal(err)
	}
	if fake.probes != 0 || fake.tags != 0 {
		t.Fatal("prepared before authorization and quota")
	}
	cache.limit = 100
	get(runtimeprofile.Unprepared)
	fake.probeErr = errors.New("boom")
	if _, err = cache.Prepare(ctx, runtimeprofile.Python, id); err == nil {
		t.Fatal("accepted failed probe")
	}
	get(runtimeprofile.Failed)
	fake.probeErr = nil
	if p, err := cache.Prepare(ctx, runtimeprofile.Python, id); err != nil || p.Version != "3.13.2" {
		t.Fatal(p, err)
	}
	get(runtimeprofile.Ready)
	if _, err = cache.Prepare(ctx, runtimeprofile.Python, id); err != nil || fake.probes != 2 || fake.tags != 1 {
		t.Fatal("did not reuse cache", err)
	}
	cache.limit = 50
	get(runtimeprofile.OverBudget)
	cache.limit = 100
	entries, _, err := cache.receipts()
	if err != nil {
		t.Fatal(err)
	}
	tag := entries[runtimeprofile.Python].Tag
	fake.images[tag] = runtimeImage{ID: different, OS: "linux", Size: 90}
	get(runtimeprofile.Mismatch)
	if err = cache.Clean(ctx, runtimeprofile.Python); !errors.Is(err, ErrRuntimeImageMismatch) || fake.removals != 0 {
		t.Fatal("removed substituted image", err)
	}
	fake.images[tag] = fake.images[id]
	cache.registry, err = runtimeprofile.NewRegistry(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = cache.Clean(ctx, runtimeprofile.Python); err != nil || fake.removals != 1 {
		t.Fatal(err)
	}
	if s := cache.Discover(ctx); s.Used != 0 {
		t.Fatal(s)
	}
	if _, ok := fake.images[id]; !ok {
		t.Fatal("removed owner image")
	}
}

func TestRuntimeVersionDetection(t *testing.T) {
	cases := []struct {
		k         runtimeprofile.Kind
		out, want string
	}{
		{runtimeprofile.Python, "Python 3.13.2\n", "3.13.2"},
		{runtimeprofile.GCC, "14.2.0\n", "14.2.0"},
		{runtimeprofile.Clang, "clang version 19.1.5 (build)\n", "19.1.5"},
		{runtimeprofile.Java, "openjdk version \"21.0.4\" 2024-07-16\n", "21.0.4"},
		{runtimeprofile.FFmpeg, "ffmpeg version n7.1 Copyright...\n", "7.1"},
		{runtimeprofile.Scientific, "2.3.5+scipy1.16.3\n", "2.3.5+scipy1.16.3"},
	}
	for _, tc := range cases {
		t.Run(string(tc.k), func(t *testing.T) {
			args, prefix := versionProbe(tc.k)
			if len(args) == 0 {
				t.Fatal("missing probe")
			}
			if got, err := parseRuntimeVersion(tc.k, prefix, tc.out); err != nil || got != tc.want {
				t.Fatal(got, err)
			}
			if _, err := parseRuntimeVersion(tc.k, prefix, "invalid data\n"); err == nil {
				t.Fatal("accepted malformed output")
			}
		})
	}
}

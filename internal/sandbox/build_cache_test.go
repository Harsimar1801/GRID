package sandbox

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/workload/buildjob"
	"grid.local/grid/internal/workload/nativejob"
)

func TestBuildPreparation(t *testing.T) {
	_, prefix := versionProbe(runtimeprofile.Maven)
	v, err := parseRuntimeVersion(runtimeprofile.Maven, prefix, "\x1b[0mApache Maven 3.8.7\n\x1b[0m")
	if err != nil || v != "3.8.7" {
		t.Fatal(v, err)
	}
	if err = creationOutcome(nil, context.DeadlineExceeded, errors.New("CLI killed")); !errors.Is(err, ErrCleanup) || !errors.Is(err, ErrLaunch) {
		t.Fatal("late create unaccounted", err)
	}
	if err = creationOutcome(context.Canceled, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
func TestBuildCachePolicy(t *testing.T) {
	a := &buildjob.Approval{Worker: "worker", Package: strings.Repeat("a", 64), Image: "sha256:" + strings.Repeat("b", 64), Profile: "node", Version: "18", CPU: 50, RAM: 512, Seconds: 30}
	reg, err := runtimeprofile.NewRegistry([]runtimeprofile.Profile{{Kind: a.Profile, ImageID: a.Image}})
	if err != nil {
		t.Fatal(err)
	}
	cache, err := NewRuntimeCache(t.TempDir(), reg, 100)
	if err != nil {
		t.Fatal(err)
	}
	cache.engine = &fakeRuntimeEngine{images: map[string]runtimeImage{a.Image: {ID: a.Image, OS: "linux", Size: 100}}}
	if _, err = cache.Prepare(t.Context(), a.Profile, a.Image); !errors.Is(err, ErrRuntimeQuota) {
		t.Fatal("cache reservation", err)
	}
	cache.limit += buildReserve(a.Profile)
	cap, err := cache.Prepare(t.Context(), a.Profile, a.Image)
	if err != nil {
		t.Fatal(err)
	}
	a.Version = cap.Version
	b := Build{Cache: cache, Approval: a, Bundle: "project.zip"}
	if !b.Ready(t.Context()) {
		t.Fatal("prepared profile missing")
	}
	exit := 0
	data := []byte("export default 42")
	r := buildjob.Result{Adapter: buildjob.Name, Profile: a.Profile, Approval: a.ID(), Build: nativejob.StageResult{Exit: &exit, Stdout: []byte("built"), Stderr: []byte{}}, Artifact: &nativejob.Artifact{Name: "grid.js", Data: data, SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}}
	raw, _ := json.Marshal(r)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := b.publish(ctx, raw); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled publication", err)
	}
	check := func(want bool) {
		t.Helper()
		hit, err := b.cached()
		if err != nil || (hit != nil) != want {
			t.Fatal("cache hit", want, err)
		}
	}
	check(false)
	if err := b.publish(t.Context(), raw); err != nil {
		t.Fatal(err)
	}
	check(true)
	a.Package = strings.Repeat("c", 64)
	check(false)
	a.Package = strings.Repeat("a", 64)
	a.Worker = "other"
	check(false)
	a.Worker = "worker"
	file := cache.buildPath(a.Profile)
	cached, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	cached[0] ^= 1
	if err = os.WriteFile(file, cached, 0600); err != nil {
		t.Fatal(err)
	}
	check(false)
	r.Artifact.Data[0] ^= 1
	raw, _ = json.Marshal(r)
	digest := buildDigest(a, raw)
	if err = os.WriteFile(file, append(digest[:], raw...), 0600); err != nil {
		t.Fatal(err)
	}
	check(false)
	if err = cache.Clean(t.Context(), a.Profile); err != nil {
		t.Fatal(err)
	}
	if b.Ready(t.Context()) {
		t.Fatal("cleaned profile ready")
	}
}

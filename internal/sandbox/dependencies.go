package sandbox

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/runtimeprofile"
)

var errDependencyMismatch = errors.New("approved runtime lacks one or more exact dependency versions")

const dependencyCheck = `
import importlib.metadata as metadata
import json
import re
import sys
import sysconfig

want = {item["name"]: item["version"] for item in json.load(sys.stdin)}
paths = sorted({sysconfig.get_path(key) for key in ("purelib", "platlib")})
found = {}
for dist in metadata.distributions(path=paths):
    name = dist.metadata.get("Name")
    if name:
        normalized = re.sub(r"[-_.]+", "-", name).lower()
        if normalized in want:
            found.setdefault(normalized, []).append(dist.version)
if all(found.get(name) == [version] for name, version in want.items()):
    print("GRID_DEPENDENCIES_READY")
else:
    print("GRID_DEPENDENCIES_MISMATCH")
`

type DependencyPreparation struct {
	Status   string   `json:"status"`
	CacheKey string   `json:"cache_key,omitempty"`
	CacheHit bool     `json:"cache_hit"`
	Logs     []string `json:"logs"`
}

// PrepareDependencies reconciles an explicit dependency lock against the
// immutable, owner-approved offline environment. No project files are mounted.
func (c *RuntimeCache) PrepareDependencies(ctx context.Context, source *os.File, digest, image string) (result DependencyPreparation, err error) {
	result.Status = "failed"
	result.Logs = []string{"dependency preparation rejected"}
	if !projectbundle.ValidDigest(digest) || !runtimeprofile.ValidImageID(image) {
		return result, ErrApproval
	}
	stage, err := os.CreateTemp("", "grid-dependencies-*.zip")
	if err != nil {
		return result, err
	}
	defer os.Remove(stage.Name())
	defer stage.Close()
	size, actual, err := projectbundle.Stage(stage, source)
	if err != nil {
		return result, err
	}
	if actual != digest {
		return result, projectbundle.ErrIntegrity
	}
	manifest, err := projectbundle.Inspect(stage, size)
	if err != nil {
		return result, err
	}
	if manifest.Runtime != runtimeprofile.Python {
		return result, ErrApproval
	}
	p, ok := c.registry.Find(manifest.Runtime)
	if !ok || p.ImageID != image {
		return result, ErrApproval
	}
	unlock, err := c.lock()
	if err != nil {
		return result, err
	}
	defer unlock()
	records, used, err := c.receipts()
	if err != nil {
		return result, err
	}
	rec := records[manifest.Runtime]
	if rec.Profile != p || rec.Status != runtimeprofile.Ready {
		return result, ErrApproval
	}
	if used > c.limit {
		return result, ErrRuntimeQuota
	}
	engine, closeEngine, err := c.docker()
	if err != nil {
		return result, err
	}
	defer closeEngine()
	img, err := engine.inspect(ctx, rec.Tag)
	if err != nil {
		return result, err
	}
	if !verifiedRuntimeImage(img, p) || img.Size != rec.Size {
		return result, ErrRuntimeImageMismatch
	}
	var lock []byte
	result.CacheKey, lock = dependencyKey(rec, manifest.Dependencies)
	receipt := filepath.Join(c.dir, "dependency-"+result.CacheKey)
	if entries, err := os.ReadDir(c.dir); err == nil {
		for _, entry := range entries {
			if entry.Name() == filepath.Base(receipt) && entry.Type().IsRegular() {
				return DependencyPreparation{"ready", result.CacheKey, true, []string{"reused verified dependencies in approved image"}}, nil
			}
		}
	}
	result.Logs = []string{"checked approved image and package digest", "isolated dependency verification failed"}
	err = engine.verifyDependencies(ctx, image, probeName(rec.Tag), string(lock))
	if errors.Is(err, ErrCleanup) {
		rec.Status, rec.Version = runtimeprofile.Failed, ""
		return result, errors.Join(err, c.save(rec))
	}
	if err != nil {
		return result, err
	}
	// Keep one reusable receipt per worker cache. Its key includes the image,
	// runtime receipt identity, checker and exact normalized dependency lock.
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return result, ErrRuntimeCache
	}
	for _, entry := range entries {
		key, ok := strings.CutPrefix(entry.Name(), "dependency-")
		if ok && projectbundle.ValidDigest(key) && entry.Type().IsRegular() {
			if err = os.Remove(filepath.Join(c.dir, entry.Name())); err != nil {
				return result, ErrRuntimeCache
			}
		}
	}
	f, err := os.OpenFile(receipt, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return result, ErrRuntimeCache
	}
	if err = f.Close(); err != nil {
		return result, ErrRuntimeCache
	}
	return DependencyPreparation{"ready", result.CacheKey, false, []string{"checked approved image and package digest", "verified exact dependency versions in isolated runtime"}}, nil
}

func dependencyKey(rec runtimeReceipt, deps []projectbundle.Dependency) (string, []byte) {
	slices.SortFunc(deps, func(a, b projectbundle.Dependency) int { return strings.Compare(a.Name, b.Name) })
	lock, _ := json.Marshal(deps)
	return fmt.Sprintf("%x", sha256.Sum256([]byte("grid-python-dependencies-v1\n"+rec.Tag+"\n"+rec.ImageID+"\n"+dependencyCheck+"\n"+string(lock)))), lock
}

func (d runtimeDocker) verifyDependencies(ctx context.Context, image, name, lock string) error {
	out, err := d.runIsolated(ctx, image, name, []string{"python3", "-I", "-S", "-B", "-c", dependencyCheck}, lock)
	if err != nil {
		return err
	}
	switch strings.TrimSpace(out) {
	case "GRID_DEPENDENCIES_READY":
		return nil
	case "GRID_DEPENDENCIES_MISMATCH":
		return errDependencyMismatch
	default:
		return ErrLaunch
	}
}

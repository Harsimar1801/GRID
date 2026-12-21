package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"grid.local/grid/internal/controljson"
	"grid.local/grid/internal/runtimeprofile"
)

var (
	ErrRuntimeImageMissing  = errors.New("approved image is missing; load it into the local Docker engine after review")
	ErrRuntimeImageMismatch = errors.New("runtime image does not match the approved Linux image ID or declares volumes")
	ErrRuntimeQuota         = errors.New("runtime cache storage limit exceeded")
	ErrRuntimeCache         = errors.New("invalid runtime cache state")
)

const cacheTagPrefix = "grid-runtime-cache:"

type runtimeImage struct {
	Architecture string
	ID           string
	OS           string
	Size         int64
	Volumes      int
}

type runtimeEngine interface {
	inspect(context.Context, string) (runtimeImage, error)
	probe(context.Context, runtimeprofile.Kind, string, string) (string, error)
	qualifyPython(context.Context, string, string) error
	verifyDependencies(context.Context, string, string, string) error
	tag(context.Context, string, string) error
	untag(context.Context, string) error
	removeProbe(string) bool
}

type runtimeReceipt struct {
	runtimeprofile.Profile
	Size    int64
	Tag     string
	Version string
	Status  runtimeprofile.Status
}

type RuntimeCache struct {
	dir      string
	registry runtimeprofile.Registry
	limit    int64
	engine   runtimeEngine
}

func NewRuntimeCache(state string, registry runtimeprofile.Registry, limit int64) (*RuntimeCache, error) {
	if state == "" {
		root, err := os.UserConfigDir()
		if err != nil {
			return nil, ErrRuntimeCache
		}
		state = filepath.Join(root, "grid")
	}
	return &RuntimeCache{dir: filepath.Join(state, "runtime-cache-v1"), registry: registry, limit: limit}, nil
}

func (c *RuntimeCache) docker() (runtimeEngine, func(), error) {
	if c.engine != nil {
		return c.engine, func() {}, nil
	}
	return localRuntimeDocker()
}

func (c *RuntimeCache) path(k runtimeprofile.Kind) string {
	return filepath.Join(c.dir, string(k)+".json")
}

func (c *RuntimeCache) receipts() (map[runtimeprofile.Kind]runtimeReceipt, int64, error) {
	entries, err := os.ReadDir(c.dir)
	out := make(map[runtimeprofile.Kind]runtimeReceipt)
	if errors.Is(err, os.ErrNotExist) {
		return out, 0, nil
	}
	if err != nil {
		return nil, 0, ErrRuntimeCache
	}
	var used int64
	for _, entry := range entries {
		kind := runtimeprofile.Kind(strings.TrimSuffix(entry.Name(), ".json"))
		if !kind.Valid() || entry.Name() != string(kind)+".json" {
			continue
		}
		if !entry.Type().IsRegular() {
			return nil, 0, ErrRuntimeCache
		}
		f, err := os.Open(c.path(kind))
		if err != nil {
			return nil, 0, ErrRuntimeCache
		}
		data, err := io.ReadAll(io.LimitReader(f, 4097))
		f.Close()
		var rec runtimeReceipt
		if err != nil || len(data) > 4096 || !controljson.Unique(data) || json.Unmarshal(data, &rec) != nil {
			return nil, 0, ErrRuntimeCache
		}
		tagID, tagged := strings.CutPrefix(rec.Tag, cacheTagPrefix)
		if !tagged || uuid.Validate(tagID) != nil || rec.Kind != kind || !runtimeprofile.ValidImageID(rec.ImageID) ||
			rec.Size <= 0 || rec.Size > runtimeprofile.MaxBytes || !validReceipt(rec) {
			return nil, 0, ErrRuntimeCache
		}
		out[kind] = rec
		used += rec.Size + buildReserve(rec.Kind)
	}
	return out, used, nil
}

func validReceipt(r runtimeReceipt) bool {
	if r.Status == runtimeprofile.Ready {
		return runtimeprofile.ValidVersion(r.Version)
	}
	return r.Version == "" && (r.Status == runtimeprofile.Preparing || r.Status == runtimeprofile.Failed)
}

func (c *RuntimeCache) save(r runtimeReceipt) error {
	f, err := os.CreateTemp(c.dir, "runtime-*.tmp")
	if err != nil {
		return ErrRuntimeCache
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(r)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil || os.Rename(f.Name(), c.path(r.Kind)) != nil {
		return ErrRuntimeCache
	}
	return nil
}

func (c *RuntimeCache) lock() (func(), error) {
	if err := os.MkdirAll(c.dir, 0700); err != nil {
		return nil, ErrRuntimeCache
	}
	info, err := os.Lstat(c.dir)
	if err != nil || !info.IsDir() || enforceMode && info.Mode().Perm()&0077 != 0 {
		return nil, ErrRuntimeCache
	}
	f, err := os.OpenFile(filepath.Join(c.dir, "cache.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, ErrRuntimeCache
	}
	if err = lockProfile(f); err != nil {
		f.Close()
		return nil, errors.New("runtime cache is busy")
	}
	return func() { f.Close() }, nil
}

func verifiedRuntimeImage(img runtimeImage, p runtimeprofile.Profile) bool {
	return img.ID == p.ImageID && img.OS == "linux" && img.Volumes == 0 && img.Size > 0 && img.Size <= runtimeprofile.MaxBytes
}

// Discover only inspects local metadata. It never prepares, pulls or starts an image.
func (c *RuntimeCache) Discover(ctx context.Context) runtimeprofile.Snapshot {
	records, used, cacheErr := c.receipts()
	snapshot := runtimeprofile.Snapshot{Profiles: []runtimeprofile.Capability{}, Used: used, Limit: c.limit}
	profiles := c.registry.Profiles()
	if len(profiles) == 0 {
		return snapshot
	}
	engine, closeEngine, err := c.docker()
	if err == nil {
		defer closeEngine()
	}
	for _, p := range profiles {
		rec, ok := records[p.Kind]
		cap := runtimeprofile.Capability{Profile: p}
		switch {
		case cacheErr != nil:
			cap.Status = runtimeprofile.InvalidCache
		case ok && rec.ImageID != p.ImageID:
			cap.Status = runtimeprofile.Mismatch
		case ok && rec.Status != runtimeprofile.Ready:
			cap.Status = rec.Status
		case ok && p.Kind == runtimeprofile.Scientific && !strings.Contains(rec.Version, "+scipy"):
			// Older receipts only proved a NumPy import.
			cap.Status = runtimeprofile.Unprepared
		case err != nil:
			cap.Status = runtimeprofile.Unavailable
		default:
			ref := p.ImageID
			if ok {
				ref = rec.Tag
			}
			img, inspectErr := engine.inspect(ctx, ref)
			switch {
			case errors.Is(inspectErr, ErrRuntimeImageMissing):
				cap.Status = runtimeprofile.Missing
			case inspectErr != nil:
				cap.Status = runtimeprofile.Unavailable
			case !verifiedRuntimeImage(img, p) || ok && img.Size != rec.Size:
				cap.Status = runtimeprofile.Mismatch
			case ok && used > c.limit:
				cap.Status = runtimeprofile.OverBudget
			case !ok && used+img.Size+buildReserve(p.Kind) > c.limit:
				cap.Status = runtimeprofile.OverBudget
			case !ok:
				cap.Status = runtimeprofile.Unprepared
			default:
				cap = capability(rec, img.Architecture)
			}
		}
		snapshot.Profiles = append(snapshot.Profiles, cap)
	}
	return snapshot
}

// Prepare requires the owner to supply the exact approved image ID. It only
// admits a preloaded local image and reserves its size before running a probe.
func (c *RuntimeCache) Prepare(ctx context.Context, kind runtimeprofile.Kind, approval string) (runtimeprofile.Capability, error) {
	p, ok := c.registry.Find(kind)
	if !ok || p.ImageID != approval {
		return runtimeprofile.Capability{}, errors.New("preparation requires the matching locally approved image ID")
	}
	unlock, err := c.lock()
	if err != nil {
		return runtimeprofile.Capability{}, err
	}
	defer unlock()
	records, used, err := c.receipts()
	if err != nil {
		return runtimeprofile.Capability{}, err
	}
	engine, closeEngine, err := c.docker()
	if err != nil {
		return runtimeprofile.Capability{}, err
	}
	defer closeEngine()
	img, err := engine.inspect(ctx, p.ImageID)
	if err != nil {
		return runtimeprofile.Capability{}, err
	}
	if !verifiedRuntimeImage(img, p) {
		return runtimeprofile.Capability{}, ErrRuntimeImageMismatch
	}
	rec, exists := records[kind]
	if exists && (rec.Profile != p || rec.Size != img.Size) {
		return runtimeprofile.Capability{}, ErrRuntimeImageMismatch
	}
	if used-rec.Size-buildReserve(rec.Kind)+img.Size+buildReserve(kind) > c.limit {
		return runtimeprofile.Capability{}, ErrRuntimeQuota
	}
	if exists {
		prepared, err := engine.inspect(ctx, rec.Tag)
		if err == nil {
			if !verifiedRuntimeImage(prepared, p) || prepared.Size != rec.Size {
				return runtimeprofile.Capability{}, ErrRuntimeImageMismatch
			}
		} else if !errors.Is(err, ErrRuntimeImageMissing) {
			return runtimeprofile.Capability{}, err
		}
		if cleanupErr := c.reconcileRuntime(engine, rec); cleanupErr != nil {
			return runtimeprofile.Capability{}, cleanupErr
		}
		if err == nil && rec.Status == runtimeprofile.Ready && (kind != runtimeprofile.Scientific || strings.Contains(rec.Version, "+scipy")) {
			return capability(rec, prepared.Architecture), nil
		}
	} else {
		rec = runtimeReceipt{Profile: p, Size: img.Size, Tag: cacheTagPrefix + uuid.NewString()}
	}
	rec.Status, rec.Version = runtimeprofile.Preparing, ""
	if err = c.save(rec); err != nil {
		return runtimeprofile.Capability{}, err
	}
	detected, err := engine.probe(ctx, kind, p.ImageID, probeName(rec.Tag))
	if err == nil && !runtimeprofile.ValidVersion(detected) {
		err = errors.New("runtime probe returned an invalid version")
	}
	if err == nil {
		err = engine.tag(ctx, p.ImageID, rec.Tag)
	}
	if err == nil {
		tagged, inspectErr := engine.inspect(ctx, rec.Tag)
		if inspectErr != nil {
			err = inspectErr
		} else if !verifiedRuntimeImage(tagged, p) || tagged.Size != rec.Size {
			err = ErrRuntimeImageMismatch
		}
	}
	if err != nil {
		rec.Status = runtimeprofile.Failed
		return runtimeprofile.Capability{}, errors.Join(err, c.save(rec))
	}
	rec.Status, rec.Version = runtimeprofile.Ready, detected
	return capability(rec, img.Architecture), c.save(rec)
}

func probeName(tag string) string {
	return "grid-runtime-probe-" + strings.TrimPrefix(tag, cacheTagPrefix)
}
func capability(r runtimeReceipt, arch string) runtimeprofile.Capability {
	if !runtimeprofile.SupportedArch(arch) {
		arch = ""
	}
	return runtimeprofile.Capability{Architecture: arch, Profile: r.Profile, Status: r.Status, Version: r.Version, Size: r.Size}
}

// Called under the cache lock, after checking the tag. A stale ready
// receipt is insufficient evidence of cleanup after a process interruption.
func (c *RuntimeCache) reconcileRuntime(engine runtimeEngine, rec runtimeReceipt) error {
	names := []string{probeName(rec.Tag)}
	switch rec.Kind {
	case runtimeprofile.Python:
		names = append(names, pythonName(rec.Tag))
	case runtimeprofile.GCC, runtimeprofile.Clang:
		names = append(names, nativeName(rec.Tag, "compile"), nativeName(rec.Tag, "run"))
	case runtimeprofile.Java:
		names = append(names, javaName(rec.Tag, "compile"), javaName(rec.Tag, "run"))
	case runtimeprofile.Blender:
		names = append(names, renderName(rec.Tag))
	case runtimeprofile.FFmpeg:
		names = append(names, videoName(rec.Tag))
	default:
		if rec.Kind.Build() {
			names = append(names, buildName(rec.Tag))
		}
	}
	failed := false
	for _, name := range names {
		if !engine.removeProbe(name) {
			failed = true
		}
	}
	if failed {
		rec.Status, rec.Version = runtimeprofile.Failed, ""
		return errors.Join(ErrCleanup, c.save(rec))
	}
	return nil
}

// Clean removes the private tag after checking its pin. It never prunes or
// deletes by image ID and can retire a profile removed from local policy.
func (c *RuntimeCache) Clean(ctx context.Context, kind runtimeprofile.Kind) error {
	if !kind.Valid() {
		return errors.New("unsupported runtime kind")
	}
	unlock, err := c.lock()
	if err != nil {
		return err
	}
	defer unlock()
	entries, _, err := c.receipts()
	if err != nil {
		return err
	}
	rec, ok := entries[kind]
	if !ok {
		return nil
	}
	engine, closeEngine, err := c.docker()
	if err != nil {
		return err
	}
	defer closeEngine()
	img, err := engine.inspect(ctx, rec.Tag)
	if err != nil && !errors.Is(err, ErrRuntimeImageMissing) {
		return err
	}
	if err == nil && !verifiedRuntimeImage(img, rec.Profile) {
		return ErrRuntimeImageMismatch
	}
	if cleanupErr := c.reconcileRuntime(engine, rec); cleanupErr != nil {
		return cleanupErr
	}
	if kind == runtimeprofile.GCC || kind == runtimeprofile.Clang {
		if err = pruneNativeCache(c.dir, string(kind)+"-unit-", 0); err != nil {
			return ErrRuntimeCache
		}
	}
	if kind.Build() {
		if err := c.clearBuild(kind); err != nil {
			return err
		}
	}
	if err == nil {
		if err = engine.untag(ctx, rec.Tag); err != nil {
			return err
		}
	}
	if err = os.Remove(c.path(kind)); err != nil {
		return ErrRuntimeCache
	}
	return nil
}

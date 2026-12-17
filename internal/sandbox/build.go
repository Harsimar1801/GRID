package sandbox

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"grid.local/grid/internal/monitor"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/workload/buildjob"
	"grid.local/grid/internal/workload/nativejob"
)

//go:embed build_runner.py
var buildRunner string

type Build struct {
	Cache    *RuntimeCache
	Approval *buildjob.Approval
	Bundle   string
}

func buildName(tag string) string { return "grid-build-" + strings.TrimPrefix(tag, cacheTagPrefix) }

// Reserve one result plus its atomic replacement per prepared build profile.
func buildReserve(k runtimeprofile.Kind) int64 {
	if k.Build() {
		return 2 * (nativejob.MaxResult + sha256.Size)
	}
	return 0
}
func (c *RuntimeCache) buildPath(kind runtimeprofile.Kind) string {
	return filepath.Join(c.dir, "build-"+string(kind)+".cache")
}
func (c *RuntimeCache) clearBuild(kind runtimeprofile.Kind) error {
	for _, suffix := range []string{"", ".tmp"} {
		if err := os.Remove(c.buildPath(kind) + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return ErrRuntimeCache
		}
	}
	return nil
}

// A one-entry direct-mapped cache per profile. The content key includes the
// full ZIP digest, pinned toolchain, owner, resource policy and embedded runner.
func buildKey(a *buildjob.Approval) [sha256.Size]byte {
	return sha256.Sum256([]byte("GRID offline build v1\x00" + a.ID() + "\x00" + monitorRunner + "\n" + buildRunner))
}
func buildDigest(a *buildjob.Approval, payload []byte) [sha256.Size]byte {
	key := buildKey(a)
	return sha256.Sum256(append(key[:], payload...))
}
func (p *Build) cached() ([]byte, error) {
	a := p.Approval
	path := p.Cache.buildPath(a.Profile)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return nil, ErrRuntimeCache
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, ErrRuntimeCache
	}
	defer f.Close()
	buf, err := io.ReadAll(io.LimitReader(f, nativejob.MaxResult+sha256.Size+1))
	if err != nil {
		return nil, ErrRuntimeCache
	}
	if len(buf) <= sha256.Size || len(buf) > nativejob.MaxResult+sha256.Size {
		return nil, nil
	}
	payload := buf[sha256.Size:]
	if buildDigest(a, payload) != [sha256.Size]byte(buf[:sha256.Size]) {
		return nil, nil
	}
	r, err := a.Verify(payload)
	if err != nil || r.CacheHit || r.Artifact == nil {
		return nil, nil
	}
	r.CacheHit = true
	r.Build.Stdout, r.Build.Stderr = []byte{}, []byte{}
	return json.Marshal(r)
}

func (p *Build) publish(ctx context.Context, payload []byte) error {
	a := p.Approval
	r, err := a.Verify(payload)
	if err != nil || r.Artifact == nil || r.CacheHit {
		return buildjob.ErrInvalid
	}
	// Cached artifacts may be reused across jobs. Keep logs out of the
	// cache itself as well as the warm receipt.
	r.Build.Stdout, r.Build.Stderr = []byte{}, []byte{}
	payload, err = json.Marshal(r)
	if err != nil {
		return ErrRuntimeCache
	}
	path := p.Cache.buildPath(a.Profile)
	tmp := path + ".tmp"
	if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return ErrRuntimeCache
	}
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return ErrRuntimeCache
	}
	defer os.Remove(tmp)
	digest := buildDigest(a, payload)
	_, err = f.Write(append(digest[:], payload...))
	if err == nil {
		err = f.Sync()
	}
	if errors.Join(err, f.Close()) != nil {
		return ErrRuntimeCache
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if os.Rename(tmp, path) != nil {
		return ErrRuntimeCache
	}
	return nil
}

// Ready avoids advertising an unprepared profile. Execute always rechecks
// under the cache lock, including on hits.
func (p *Build) Ready(ctx context.Context) bool {
	if p.Cache == nil || !p.Approval.Valid() || p.Bundle == "" {
		return false
	}
	return p.Cache.profileReady(ctx, p.Approval.Profile, p.Approval.Image, p.Approval.Version)
}
func (c *RuntimeCache) profileReady(ctx context.Context, kind runtimeprofile.Kind, image, version string) bool {
	profile, ok := c.registry.Find(kind)
	if !ok || profile.ImageID != image {
		return false
	}
	// Check only the selected profile to keep the claim path bounded.
	selected := *c
	selected.registry, _ = runtimeprofile.NewRegistry([]runtimeprofile.Profile{profile})
	for _, cap := range selected.Discover(ctx).Profiles {
		if cap.Kind == kind && cap.Status == runtimeprofile.Ready && cap.ImageID == image && cap.Version == version {
			return true
		}
	}
	return false
}

func (p *Build) Execute(parent context.Context) (raw []byte, err error) {
	a := p.Approval
	if !a.Valid() || p.Cache == nil || p.Bundle == "" {
		return nil, ErrApproval
	}
	profile, ok := p.Cache.registry.Find(a.Profile)
	if !ok || profile.ImageID != a.Image {
		return nil, ErrApproval
	}
	ctx, cancel := context.WithTimeout(parent, time.Duration(a.Seconds)*time.Second)
	defer cancel()
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "grid-build-")
	if err != nil {
		return nil, ErrLaunch
	}
	defer func() {
		if os.RemoveAll(dir) != nil {
			err = errors.Join(err, ErrCleanup)
		}
	}()
	if strings.ContainsAny(dir, ",\"\r\n") {
		return nil, ErrLaunch
	}
	archive := filepath.Join(dir, "project.zip")
	monitor.Status(ctx, "prepare", "checking_dependencies")
	m, err := stageProjectBundle(p.Bundle, archive, a.Package)
	if err != nil {
		return nil, err
	}
	if m.Runtime != a.Profile {
		return nil, ErrApproval
	}
	unlock, err := p.Cache.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	records, used, err := p.Cache.receipts()
	if err != nil {
		return nil, err
	}
	rec := records[a.Profile]
	if rec.Status != runtimeprofile.Ready || rec.Profile != profile || rec.Version != a.Version || used > p.Cache.limit {
		return nil, ErrApproval
	}
	engine, closeEngine, err := p.Cache.docker()
	if err != nil {
		return nil, err
	}
	defer closeEngine()
	img, err := engine.inspect(ctx, rec.Tag)
	if err != nil {
		return nil, err
	}
	if !verifiedRuntimeImage(img, profile) || img.Size != rec.Size {
		return nil, ErrRuntimeImageMismatch
	}
	d, ok := engine.(runtimeDocker)
	if !ok {
		return nil, ErrRuntime
	}
	if err = d.docker.checkLimits(ctx, d.config); err != nil {
		return nil, err
	}
	defer func() {
		if errors.Is(err, ErrCleanup) {
			rec.Status, rec.Version = runtimeprofile.Failed, ""
			err = errors.Join(err, p.Cache.save(rec))
		}
	}()
	name := buildName(rec.Tag)
	if !d.removeProbe(name) {
		return nil, ErrCleanup
	}
	monitor.Dependency(ctx, "Validated offline build manifest and prepared image")
	if hit, err := p.cached(); err != nil || hit != nil {
		if err == nil {
			if err = enterRuntimeStage(ctx, "build"); err != nil {
				return nil, err
			}
			monitor.Status(ctx, "build", "cache_hit")
		}
		return hit, errors.Join(err, ctx.Err())
	}
	request := map[string]string{"profile": string(a.Profile), "approval": a.ID()}
	payload, err := d.runBuildStage(ctx, buildLimits{a.Image, a.CPU, a.RAM}, name, archive, "", true, buildjob.Name, request, a.Seconds)
	if err != nil {
		return nil, err
	}
	report, err := a.Verify(payload)
	if err != nil || report.CacheHit {
		return nil, buildjob.ErrInvalid
	}
	stageExit(ctx, "build", *report.Build.Exit)
	report.Build.Stdout = safeLog(report.Build.Stdout)
	report.Build.Stderr = safeLog(report.Build.Stderr)
	payload, err = json.Marshal(report)
	if err != nil {
		return nil, err
	}
	if report.Artifact != nil {
		if err = p.publish(ctx, payload); err != nil {
			return nil, err
		}
	}
	return payload, ctx.Err()
}

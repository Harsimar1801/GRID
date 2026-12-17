package sandbox

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"strings"

	"grid.local/grid/internal/runtimeprofile"
)

//go:embed testdata/qualification.py
var qualification string

var ErrApproval = errors.New("local verification requires a prepared Python profile and explicit approval of the image and verification program digests")

// VerifyIsolation is a local owner action. Approval lasts for one invocation.
// It cannot accept submitted code or configure any worker execution permission.
func (c *RuntimeCache) VerifyIsolation(ctx context.Context, kind runtimeprofile.Kind, image, code string) error {
	p, ok := c.registry.Find(kind)
	if !ok || kind != runtimeprofile.Python || image != p.ImageID ||
		code != fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(qualification))) {
		return ErrApproval
	}
	unlock, err := c.lock()
	if err != nil {
		return err
	}
	defer unlock()
	records, used, err := c.receipts()
	if err != nil {
		return err
	}
	rec := records[kind]
	if rec.Profile != p || rec.Status != runtimeprofile.Ready {
		return ErrApproval
	}
	if used > c.limit {
		return ErrRuntimeQuota
	}
	engine, closeEngine, err := c.docker()
	if err != nil {
		return err
	}
	defer closeEngine()
	img, err := engine.inspect(ctx, rec.Tag)
	if err != nil {
		return err
	}
	if !verifiedRuntimeImage(img, p) || img.Size != rec.Size {
		return ErrRuntimeImageMismatch
	}
	err = engine.qualifyPython(ctx, image, probeName(rec.Tag))
	if errors.Is(err, ErrCleanup) {
		rec.Status, rec.Version = runtimeprofile.Failed, ""
		return errors.Join(err, c.save(rec))
	}
	return err
}

func (d runtimeDocker) qualifyPython(ctx context.Context, image, name string) error {
	out, err := d.runIsolated(ctx, image, name, []string{"python3", "-I", "-S", "-B", "-"}, qualification)
	if err != nil {
		return err
	}
	if strings.TrimSpace(out) != "GRID_ISOLATION_OK" {
		return ErrLimits
	}
	return nil
}

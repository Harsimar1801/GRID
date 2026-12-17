package sandbox

import (
	"context"
	"io"
	"os"
	"path/filepath"

	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/runtimeprofile"
)

// ObserveBundle reads only the owner's configured file. No downloads or
// preparation during discovery. Execution must verify it again under its lock.
func (c *RuntimeCache) ObserveBundle(ctx context.Context, kind runtimeprofile.Kind, path, digest string) (int64, uint32, bool) {
	if c == nil || ctx.Err() != nil {
		return 0, 0, false
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return 0, 0, false
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()
	size, sum, err := projectbundle.Stage(io.Discard, f)
	if err != nil || sum != digest || ctx.Err() != nil {
		return 0, 0, false
	}
	m, err := projectbundle.Inspect(f, size)
	if err != nil || m.Runtime != kind {
		return 0, 0, false
	}
	if kind == runtimeprofile.Python {
		records, _, err := c.receipts()
		if err != nil || records[kind].Status != runtimeprofile.Ready {
			return 0, 0, false
		}
		key, _ := dependencyKey(records[kind], m.Dependencies)
		receipt, err := os.Lstat(filepath.Join(c.dir, "dependency-"+key))
		if err != nil || !receipt.Mode().IsRegular() {
			return 0, 0, false
		}
	}
	return size, uint32(len(m.Dependencies) + len(m.Jars)), true
}

// A concurrent atomic replacement can cause a conservative miss.
func (b *Build) HasVerifiedResult() bool {
	if b == nil || b.Cache == nil || !b.Approval.Valid() {
		return false
	}
	data, err := b.cached()
	return err == nil && data != nil
}

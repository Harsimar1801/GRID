package sandbox

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Set by the native package build. An ordinary agent cannot import a payload.
var datasetHash string

func desktopTag() string { return "grid-desktop:" + datasetHash }
func datasetContext(data []byte, digest string) (*bytes.Buffer, error) {
	sum := sha256.Sum256(data)
	if len(data) == 0 || hex.EncodeToString(sum[:]) != digest {
		return nil, ErrImage
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, f := range []struct {
		name string
		body []byte
	}{
		{"Dockerfile", []byte("FROM scratch\nCOPY grid-lines /grid-lines\nUSER 65532:65532\nLABEL grid.predefined=\"1\"\nENTRYPOINT [\"/grid-lines\"]\n")},
		{"grid-lines", data}} {
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Size: int64(len(f.body)), Mode: 0555}); err != nil {
			return nil, err
		}
		if _, err := tw.Write(f.body); err != nil {
			return nil, err
		}
	}
	return &buf, tw.Close()
}

// DesktopEngine checks the same local endpoint and empty config as execution.
func DesktopEngine(ctx context.Context) string {
	cli, e := exec.LookPath("docker")
	if e != nil {
		return "missing"
	}
	dir, e := os.MkdirTemp("", "grid-engine-")
	if e != nil {
		return "unavailable"
	}
	defer os.RemoveAll(dir)
	d := Docker{cli: cli}
	val, e := d.command(ctx, dir, "version", "--format", "{{.Server.Os}}/{{.Server.Arch}}").Output()
	if e != nil {
		return "stopped"
	}
	if strings.TrimSpace(string(val)) != "linux/amd64" {
		return "incompatible"
	}
	return "ready"
}
func PrepareDataset(ctx context.Context) (string, error) {
	exe, e := os.Executable()
	if e != nil || datasetHash == "" {
		return "", ErrImage
	}
	file := filepath.Join(filepath.Dir(exe), "grid-lines")
	info, e := os.Lstat(file)
	if e != nil || !info.Mode().IsRegular() || info.Size() > 64<<20 {
		return "", ErrImage
	}
	data, e := os.ReadFile(file)
	if e != nil {
		return "", ErrImage
	}
	input, e := datasetContext(data, datasetHash)
	if e != nil {
		return "", e
	}
	cli, e := exec.LookPath("docker")
	if e != nil {
		return "", ErrRuntime
	}
	dir, e := os.MkdirTemp("", "grid-prepare-")
	if e != nil {
		return "", ErrLaunch
	}
	defer os.RemoveAll(dir)
	d := Docker{cli: cli}
	cmd := d.command(ctx, dir, "build", "--network=none", "--pull=false", "--platform=linux/amd64", "--iidfile", filepath.Join(dir, "image"), "-t", desktopTag(), "-")
	cmd.Stdin = input
	if cmd.Run() != nil {
		return "", errors.New("Docker could not prepare the bundled runtime. Check Linux containers, BuildKit and free space.")
	}
	raw, e := os.ReadFile(filepath.Join(dir, "image"))
	id := strings.TrimSpace(string(raw))
	if e != nil || !imageID.MatchString(id) {
		return "", ErrImage
	}
	// Pin only if the tag resolves to the result of this build.
	val, e := d.command(ctx, dir, "image", "inspect", "--format", "{{.Id}}", desktopTag()).Output()
	local := strings.TrimSpace(string(val))
	if e != nil || local != id {
		return "", ErrImage
	}
	return local, nil
}

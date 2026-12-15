package sandbox

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var containerID = regexp.MustCompile("^[a-f0-9]{64}$")

// CleanupProfile holds the same lock as a worker while removing only its
// owned containers and abandoned staging. It neither probes nor runs an image.
func CleanupProfile(ctx context.Context, state, worker string) error {
	cli, err := exec.LookPath("docker")
	if err != nil {
		return ErrRuntime
	}
	dir, lock, err := openProfile(state, worker)
	if err != nil {
		return err
	}
	defer lock.Close()
	config, err := os.MkdirTemp("", "grid-cleanup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(config)
	return (&Docker{cli: cli, root: dir}).reconcile(ctx, config)
}

// An OS lock survives goroutine failures and is released by process exit.
// It fences cleanup from other live instances sharing this profile.
func NewProfile(ctx context.Context, id string, cpu, memory uint32, concurrent int, state, worker string) (*Docker, error) {
	dir, lock, err := openProfile(state, worker)
	if err != nil {
		return nil, err
	}
	d, err := newDocker(ctx, id, cpu, memory, concurrent, dir)
	if err != nil {
		lock.Close()
		return nil, err
	}
	d.lock = lock
	return d, nil
}

func openProfile(state, worker string) (string, *os.File, error) {
	if state == "" {
		root, err := os.UserConfigDir()
		if err != nil {
			return "", nil, err
		}
		state = filepath.Join(root, "grid")
	}
	abs, err := filepath.Abs(state)
	if err != nil {
		return "", nil, err
	}
	dir := filepath.Join(abs, fmt.Sprintf("execution-%x", sha256.Sum256([]byte(worker))))
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", nil, err
	}
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() || st.Mode().Perm()&0077 != 0 && enforceMode {
		return "", nil, ErrCleanup
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return "", nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "agent.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return "", nil, err
	}
	if err = lockProfile(lock); err != nil {
		lock.Close()
		return "", nil, fmt.Errorf("cannot lock worker profile, check for a running agent: %w", err)
	}
	return dir, lock, nil
}
func (d *Docker) Close() error {
	if d.lock != nil {
		return d.lock.Close()
	}
	return nil
}
func (d *Docker) StageDir() string { return d.root }

func (d *Docker) reconcile(ctx context.Context, config string) error {
	if d.root == "" {
		return nil
	}
	d.owner = fmt.Sprintf("%x", sha256.Sum256([]byte(d.root)))
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := d.command(ctx, config, "ps", "-aq", "--no-trunc", "--filter", "label=grid.owner="+d.owner).Output()
	if err != nil {
		return ErrCleanup
	}
	for _, id := range strings.Fields(string(out)) {
		if !containerID.MatchString(id) || d.command(ctx, config, "rm", "--force", id).Run() != nil {
			return ErrCleanup
		}
	}
	return clearStaging(d.root)
}

func clearStaging(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if (e.IsDir() && strings.HasPrefix(e.Name(), "grid-task-")) || (e.Type().IsRegular() && strings.HasPrefix(e.Name(), "grid-partition-")) {
			if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

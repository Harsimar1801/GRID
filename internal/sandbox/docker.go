// Package sandbox launches one locally pinned GRID operation on a local Linux
// Docker daemon. Neither the workload nor the controller supplies CLI options.
package sandbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"grid.local/grid/internal/workload"
	"grid.local/grid/internal/workload/dataset"
	"grid.local/grid/internal/workload/predefined"
)

const imageTag = "grid-lines:v1"

var (
	ErrRuntime = errors.New("Docker unavailable: install Docker CLI, start the local Linux engine and check local daemon permissions")
	ErrLimits  = errors.New("Docker isolation unavailable: enable Linux cgroup v2 CPU, RAM, swap and PID limits with built-in seccomp")
	ErrImage   = errors.New("build grid-lines:v1 locally and set GRID_EXECUTION_IMAGE_ID to its full sha256 image ID")
	ErrLaunch  = errors.New("container failed: check Docker bind mount access to the worker temporary directory and the trusted image")
	ErrCleanup = errors.New("container removal unconfirmed: check the local Docker engine and GRID containers before restarting the worker")
	imageID    = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
)

type Docker struct {
	cli, image  string
	root, owner string
	lock        *os.File
	memory      uint32
	busy        atomic.Bool
	blocked     atomic.Bool
	predefined  bool
}

// SupportsProject binds the probed sandbox to a locally pinned dependency.
func (d *Docker) SupportsProject(image string) bool {
	return d.predefined && image != "" && d.image == image
}

func (d *Docker) SupportsPredefined() bool { return d.predefined }

// command uses an empty Docker config to exclude host proxy injection and
// forces the local daemon. Never inherit registry, GRID or cloud credentials.
func (d *Docker) command(ctx context.Context, dir string, args ...string) *exec.Cmd {
	endpoint := "unix:///var/run/docker.sock"
	if runtime.GOOS == "windows" {
		endpoint = "npipe:////./pipe/docker_engine"
	}
	cmd := exec.CommandContext(ctx, d.cli, append([]string{"--host", endpoint, "--config", dir}, args...)...)
	cmd.Env = []string{"HOME=" + dir, "USERPROFILE=" + dir, "TMPDIR=" + dir, "TEMP=" + dir, "TMP=" + dir}
	configureCLI(cmd)
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

func New(ctx context.Context, id string, cpu, memory uint32, concurrent int) (*Docker, error) {
	return newDocker(ctx, id, cpu, memory, concurrent, "")
}
func newDocker(ctx context.Context, id string, cpu, memory uint32, concurrent int, root string) (*Docker, error) {
	if cpu < 1 || memory < 64 || memory > 4096 || concurrent < 1 {
		return nil, ErrLimits
	}
	if !imageID.MatchString(id) {
		return nil, ErrImage
	}
	cli, err := exec.LookPath("docker")
	if err != nil {
		return nil, ErrRuntime
	}
	d := &Docker{root: root, cli: cli, image: id, memory: memory}
	probe, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "grid-probe-")
	if err != nil {
		return nil, ErrLaunch
	}
	defer os.RemoveAll(dir)
	if err := d.checkLimits(probe, dir); err != nil {
		return nil, err
	}
	tag := imageTag
	if datasetHash != "" {
		// Only the release sidecar recognizes its isolated, versioned dataset tag.
		if pinned, e := d.command(probe, dir, "image", "inspect", "--format", "{{.Id}}", desktopTag()).Output(); e == nil && strings.TrimSpace(string(pinned)) == id {
			tag = desktopTag()
		}
	}
	local, err := d.command(probe, dir, "image", "inspect", "--format", `{{.Id}}|{{index .Config.Labels "grid.predefined"}}|{{.Os}}|{{if index .Config "Volumes"}}volume{{end}}{{range .Config.Env}}{{if ne (index (split . "=") 0) "PATH"}}env{{end}}{{end}}`, tag).Output()
	localID, metadata, _ := strings.Cut(strings.TrimSpace(string(local)), "|")
	version, policy, _ := strings.Cut(metadata, "|")
	if err != nil || localID != id || policy != "linux|" {
		return nil, ErrImage
	}
	if err = d.reconcile(probe, dir); err != nil {
		return nil, err
	}
	// Verify effective restrictions and bind mount visibility before claiming.
	if _, err := d.Execute(probe, workload.Partition{Adapter: dataset.Name, Input: "datasets/probe"}, func(io.Writer) error { return nil }); err != nil {
		return nil, err
	}
	if version == "1" {
		d.predefined = true
		if _, err := d.Execute(probe, workload.Partition{Adapter: predefined.Name, Operation: []byte(`{"kind":"text.lines"}`)}, func(io.Writer) error { return nil }); err != nil {
			return nil, err
		}
	}
	return d, nil
}

type Stage func(io.Writer) error

func (d *Docker) Execute(ctx context.Context, p workload.Partition, stage Stage) (result workload.Result, err error) {
	operation := p.Adapter
	switch p.Adapter {
	case dataset.Name:
		if _, err = (dataset.Lines{}).Plan([]string{p.Input}); err != nil || p.Operation != nil {
			return result, workload.ErrInvalid
		}
	case predefined.Name:
		cfg, decodeErr := predefined.Decode(p.Operation)
		operation = cfg.Kind
		if decodeErr != nil || !d.predefined {
			return result, workload.ErrInvalid
		}
	default:
		return result, workload.ErrInvalid
	}
	if !d.busy.CompareAndSwap(false, true) {
		return result, errors.New("worker slot occupied")
	}
	defer d.busy.Store(false)
	// A preceding execution can quarantine this engine during cleanup.
	// Check only after acquiring the slot.
	if d.blocked.Load() {
		return result, ErrCleanup
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		return result, errors.New("execution deadline required")
	}
	if err = ctx.Err(); err != nil {
		return result, err
	}
	dir, err := os.MkdirTemp(d.root, "grid-task-")
	if err != nil {
		return result, ErrLaunch
	}
	defer func() {
		if os.RemoveAll(dir) != nil {
			err = ErrCleanup
			d.blocked.Store(true)
		}
	}()
	input := filepath.Join(dir, "data")
	if strings.ContainsAny(input, ",\"\r\n") || !filepath.IsAbs(input) {
		return result, ErrLaunch
	}
	file, err := os.OpenFile(input, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0644)
	if err != nil {
		return result, ErrLaunch
	}
	err = stage(file)
	closeErr := file.Close()
	if err != nil {
		return result, err
	}
	if closeErr != nil || os.Chmod(input, 0644) != nil {
		return result, ErrLaunch
	}
	if err = ctx.Err(); err != nil {
		return result, err
	}
	name := "grid-lines-" + uuid.NewString()
	defer func() {
		if !d.remove(dir, name) {
			d.blocked.Store(true)
			err = ErrCleanup
		}
	}()
	remaining := min(time.Until(deadline), time.Hour)
	if remaining <= 0 {
		return result, context.DeadlineExceeded
	}
	args := d.createArgs(name, input, remaining, operation)
	if p.Adapter == predefined.Name {
		config := filepath.Join(dir, "operation.json")
		if err := os.WriteFile(config, p.Operation, 0644); err != nil {
			return result, ErrLaunch
		}
		image := args[len(args)-1]
		args = append(args[:len(args)-1], "--mount", "type=bind,source="+config+",target=/input/operation.json,readonly", image)
	}
	// Wait for Docker's create acknowledgement even if the caller cancels.
	// This avoids racing cleanup against a partially created container.
	createCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	createErr := d.command(createCtx, dir, args...).Run()
	cancel()
	if err = ctx.Err(); err != nil {
		return result, err
	}
	if createErr != nil {
		return result, ErrLaunch
	}
	stdout, stderr := &capture{}, &capture{}
	if p.Adapter == predefined.Name {
		stdout.limit = predefined.MaxResult
	}
	cmd := d.command(ctx, dir, "start", "--attach", name)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	runErr := cmd.Run()
	event := collect(stderr.String(), operation, name)
	if err = ctx.Err(); err != nil {
		return result, err
	}
	if event == "isolation_failed" {
		return result, ErrLimits
	}
	if event == "processing_failed" && p.Adapter == predefined.Name {
		return result, workload.ErrInvalid
	}
	if runErr != nil || event != "completed" || stdout.overflow || stderr.overflow {
		return result, ErrLaunch
	}
	if p.Adapter == predefined.Name {
		data := bytes.TrimSpace([]byte(stdout.String()))
		if _, err := predefined.ParseResult(data); err != nil {
			return result, ErrLaunch
		}
		return workload.Result{Structured: data}, nil
	}
	value, err := strconv.ParseInt(strings.TrimSpace(stdout.String()), 10, 64)
	if err != nil || value < 0 || value > dataset.MaxBytes {
		return result, ErrLaunch
	}
	return workload.Result{Value: value}, nil
}

func (d *Docker) createArgs(name, input string, timeout time.Duration, operation string) []string {
	ram := fmt.Sprintf("%dm", d.memory)
	args := append(isolationArgs(name, "1", ram, "32"), "--rm", "--label", "grid.operation="+operation)
	if d.owner != "" {
		args = append(args, "--label", "grid.owner="+d.owner)
	}
	return append(args,
		"--mount", "type=bind,source="+input+",target=/input/data,readonly",
		"--env", "GOMAXPROCS=1", "--env", "GRID_TIMEOUT="+timeout.String(),
		"--env", fmt.Sprintf("GRID_MEMORY_BYTES=%d", int64(d.memory)<<20),
		"--entrypoint=/grid-lines", d.image)
}

func (d *Docker) remove(dir, name string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	for range 3 {
		// --rm normally removed it already. Force removal on cancellation.
		if d.command(ctx, dir, "rm", "--force", name).Run() == nil {
			return true
		}
		out, err := d.command(ctx, dir, "ps", "-aq", "--filter", "name=^/"+name+"$").Output()
		if err == nil && len(bytes.TrimSpace(out)) == 0 {
			return true
		}
		if ctx.Err() != nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

// Drain both pipes even past the capture limit. Only fixed diagnostic codes
// from the trusted binary may enter the structured worker log.
type capture struct {
	buf      bytes.Buffer
	overflow bool
	limit    int
}

func (c *capture) String() string { return c.buf.String() }

func (c *capture) Write(p []byte) (int, error) {
	limit := c.limit
	if limit == 0 {
		limit = 4096
	}
	n := min(len(p), limit-c.buf.Len())
	if n < len(p) {
		c.overflow = true
	}
	c.buf.Write(p[:n])
	return len(p), nil
}

func collect(data, operation, container string) string {
	var last string
	for _, line := range strings.Split(data, "\n") {
		switch line {
		case "isolation_verified", "isolation_failed", "processing_failed", "completed":
			slog.Info("container log", "operation", operation, "container", container, "event", line)
			last = line
		}
	}
	return last
}

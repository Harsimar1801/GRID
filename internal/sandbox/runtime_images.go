package sandbox

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"grid.local/grid/internal/runtimeprofile"
)

type runtimeDocker struct {
	docker *Docker
	config string
}

func localRuntimeDocker() (runtimeEngine, func(), error) {
	cli, err := exec.LookPath("docker")
	if err != nil {
		return nil, nil, ErrRuntime
	}
	dir, err := os.MkdirTemp("", "grid-runtime-")
	if err != nil {
		return nil, nil, ErrRuntime
	}
	return runtimeDocker{docker: &Docker{cli: cli}, config: dir}, func() { os.RemoveAll(dir) }, nil
}

func (d runtimeDocker) inspect(ctx context.Context, ref string) (runtimeImage, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := d.docker.command(ctx, d.config, "image", "inspect", "--format", `{{.Id}}|{{.Os}}|{{.Size}}|{{.Architecture}}|{{if index .Config "Volumes"}}1{{else}}0{{end}}`, ref)
	var out, stderr capture
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		if strings.Contains(stderr.String(), "No such image") {
			return runtimeImage{}, ErrRuntimeImageMissing
		}
		return runtimeImage{}, ErrRuntime
	}
	fields := strings.Split(strings.TrimSpace(out.String()), "|")
	if len(fields) != 5 || out.overflow {
		return runtimeImage{}, ErrRuntimeImageMismatch
	}
	size, err := strconv.ParseInt(fields[2], 10, 64)
	vols, volErr := strconv.Atoi(fields[4])
	if err != nil || volErr != nil {
		return runtimeImage{}, ErrRuntimeImageMismatch
	}
	return runtimeImage{ID: fields[0], OS: fields[1], Architecture: fields[3], Size: size, Volumes: vols}, nil
}

func (d runtimeDocker) tag(ctx context.Context, id, tag string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if d.docker.command(ctx, d.config, "image", "tag", id, tag).Run() != nil {
		return ErrRuntime
	}
	return nil
}

func (d runtimeDocker) untag(ctx context.Context, tag string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if d.docker.command(ctx, d.config, "image", "rm", "--no-prune", tag).Run() != nil {
		return ErrCleanup
	}
	return nil
}

func (d runtimeDocker) removeProbe(name string) bool { return d.docker.remove(d.config, name) }

func versionProbe(kind runtimeprofile.Kind) ([]string, string) {
	switch kind {
	case runtimeprofile.Python:
		return []string{"python3", "-I", "--version"}, "Python "
	case runtimeprofile.GCC:
		return []string{"gcc", "-dumpfullversion"}, ""
	case runtimeprofile.Clang:
		return []string{"clang", "--version"}, "clang version "
	case runtimeprofile.Java:
		return []string{"java", "-XX:-UsePerfData", "-XX:ActiveProcessorCount=1", "-Xmx32m", "-version"}, ""
	case runtimeprofile.CMake:
		return []string{"cmake", "--version"}, "cmake version "
	case runtimeprofile.Maven:
		return []string{"env", "MAVEN_OPTS=-XX:ActiveProcessorCount=1 -Xmx64m -Djansi.force=false", "mvn", "-B", "--version"}, "Apache Maven "
	case runtimeprofile.Gradle:
		return []string{"env", "GRADLE_USER_HOME=/tmp/gradle", "GRADLE_OPTS=-XX:ActiveProcessorCount=1 -Xmx64m", "gradle", "--offline", "--no-daemon", "--version"}, "Gradle "
	case runtimeprofile.Go:
		return []string{"go", "version"}, "go version go"
	case runtimeprofile.Node:
		return []string{"node", "--version"}, "v"
	case runtimeprofile.Blender:
		return []string{"blender", "--version"}, "Blender "
	case runtimeprofile.FFmpeg:
		return []string{"ffmpeg", "-version"}, "ffmpeg version "
	case runtimeprofile.Scientific:
		return []string{"python3", "-I", "-c", "import numpy, scipy; print(numpy.__version__ + '+scipy' + scipy.__version__)"}, ""
	default:
		return nil, ""
	}
}

func parseRuntimeVersion(kind runtimeprofile.Kind, prefix, output string) (string, error) {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if kind == runtimeprofile.Maven {
			// Debian Jansi emits a reset even in Maven batch mode.
			line = strings.ReplaceAll(line, "\x1b[0m", "")
		}
		if kind == runtimeprofile.Clang {
			line = strings.TrimPrefix(strings.TrimPrefix(line, "Debian "), "Ubuntu ")
		}
		if kind == runtimeprofile.Java {
			if strings.HasPrefix(line, "openjdk version ") {
				line = strings.TrimPrefix(line, "openjdk version ")
			} else if strings.HasPrefix(line, "java version ") {
				line = strings.TrimPrefix(line, "java version ")
			} else if strings.HasPrefix(line, "openjdk ") {
				line = strings.TrimPrefix(line, "openjdk ")
			} else {
				continue
			}
		} else {
			rest, ok := strings.CutPrefix(line, prefix)
			if !ok {
				continue
			}
			line = rest
		}
		value, _, _ := strings.Cut(line, " ")
		value = strings.Trim(value, `"`)
		value = strings.TrimPrefix(value, "n") // common upstream FFmpeg release tags
		if runtimeprofile.ValidVersion(value) {
			return value, nil
		}
	}
	return "", errors.New("runtime version probe returned an unsupported version")
}

func (d runtimeDocker) probe(ctx context.Context, kind runtimeprofile.Kind, id, name string) (version string, err error) {
	args, prefix := versionProbe(kind)
	if len(args) == 0 {
		return "", ErrRuntimeImageMismatch
	}
	out, err := d.runIsolated(ctx, id, name, args, "")
	if err != nil {
		return "", err
	}
	return parseRuntimeVersion(kind, prefix, out)
}

// The daemon can finish a timed-out create after a successful empty-name
// cleanup check. Keep the receipt failed and the reserved name recoverable.
func (d runtimeDocker) createIsolated(parent context.Context, args []string) error {
	if err := parent.Err(); err != nil {
		return err
	}
	create, stop := context.WithTimeout(context.WithoutCancel(parent), 8*time.Second)
	defer stop()
	launch := d.docker.command(create, d.config, args...).Run()
	return creationOutcome(parent.Err(), create.Err(), launch)
}
func creationOutcome(parent, deadline, launch error) error {
	if deadline != nil && launch != nil {
		return errors.Join(ErrLaunch, ErrCleanup, parent)
	}
	if parent != nil {
		return parent
	}
	if launch != nil {
		return ErrLaunch
	}
	return nil
}

// Compiled version probes, dependency checks and the local qualification fixture call this.
// No argument, file, environment or command from an assignment is accepted.
func (d runtimeDocker) runIsolated(ctx context.Context, id, name string, args []string, input string) (output string, err error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if !runtimeprofile.ValidImageID(id) {
		return "", ErrRuntimeImageMismatch
	}
	probe, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := d.docker.checkLimits(probe, d.config); err != nil {
		return "", err
	}
	// A timed-out create may still create the container. Remove only its
	// reserved name using an independent timeout, even on cancellation.
	defer func() {
		if !d.removeProbe(name) {
			err = errors.Join(err, ErrCleanup)
		}
	}()
	if err = d.createIsolated(probe, runtimeArgs(name, id, args)); err != nil {
		return "", err
	}
	var out capture
	cmd := d.docker.command(probe, d.config, "start", "--attach", "--interactive", name)
	cmd.Stdin = strings.NewReader(input)
	cmd.Stdout, cmd.Stderr = &out, &out
	runErr := cmd.Run()
	if probe.Err() != nil {
		return "", probe.Err()
	}
	if runErr != nil || out.overflow {
		return "", errors.New("isolated runtime check failed")
	}
	return out.String(), nil
}

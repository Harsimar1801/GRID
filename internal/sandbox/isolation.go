package sandbox

import (
	"context"
	"strings"
)

const isolationInfo = `{{.OSType}} {{.CgroupVersion}} {{.CPUCfsQuota}} {{.MemoryLimit}} {{.SwapLimit}} {{.PidsLimit}}{{range .SecurityOptions}}{{if eq . "name=seccomp,profile=builtin"}} seccomp{{end}}{{end}}`

func (d *Docker) checkLimits(ctx context.Context, dir string) error {
	info, err := d.command(ctx, dir, "info", "--format", isolationInfo).Output()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return ErrRuntime
	}
	if strings.TrimSpace(string(info)) != "linux 2 true true true true seccomp" {
		return ErrLimits
	}
	return nil
}

// All arguments here come from local policy. Never map job fields to Docker flags.
func isolationArgs(name, cpus, ram, processes string) []string {
	return []string{"create", "--pull=never", "--name", name, "--no-healthcheck",
		"--network=none", "--ipc=none", "--cgroupns=private", "--read-only",
		"--cap-drop=ALL", "--security-opt=no-new-privileges", "--user=65532:65532",
		"--pids-limit=" + processes, "--cpus=" + cpus, "--memory=" + ram, "--memory-swap=" + ram,
		"--ulimit=core=0:0", "--ulimit=nofile=256:256", "--log-driver=none",
		"--tmpfs", "/output:rw,noexec,nosuid,nodev,size=1m,mode=0700,uid=65532,gid=65532",
		"--tmpfs", "/tmp:rw,noexec,nosuid,nodev,size=4m,mode=0700,uid=65532,gid=65532"}
}

func runtimeArgs(name, id string, program []string) []string {
	// No bind mounts, image entrypoint, inherited CMD, proxy settings or host env.
	// The reviewed image must provide /usr/bin/env. Its initial loader is trusted.
	flags := append(isolationArgs(name, "0.25", "192m", "64"),
		"--rm", "--interactive", "--workdir=/output",
		"--tmpfs", "/input:ro,noexec,nosuid,nodev,size=1m,mode=0555",
		"--entrypoint=/usr/bin/env", id, "-i",
		"PATH=/usr/local/bin:/usr/bin:/bin:/opt/java/openjdk/bin", "HOME=/tmp", "TMPDIR=/tmp",
		"OPENBLAS_NUM_THREADS=1", "OMP_NUM_THREADS=1")
	return append(flags, program...)
}

package sandbox

import (
	"os/exec"
	"syscall"
)

// A desktop worker has no console for Docker CLI children to inherit.
func configureCLI(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}

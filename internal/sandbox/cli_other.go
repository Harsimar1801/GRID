//go:build !windows

package sandbox

import "os/exec"

func configureCLI(*exec.Cmd) {}

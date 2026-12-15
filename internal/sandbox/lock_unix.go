//go:build unix

package sandbox

import (
	"golang.org/x/sys/unix"
	"os"
)

const enforceMode = true

func lockProfile(f *os.File) error { return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) }

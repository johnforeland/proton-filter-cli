//go:build darwin || linux || freebsd || netbsd || openbsd

package lock

import (
	"os"
	"syscall"
)

func hold(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX) }

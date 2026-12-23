//go:build !windows

package lock

import (
	"errors"
	"os"
	"syscall"
)

// processAlive reports whether pid identifies a running process, by sending
// it signal 0 (which performs the existence/permission check without
// actually delivering a signal). A permission error means the process exists
// but belongs to another user.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = proc.Signal(syscall.Signal(0))
	return err == nil || errors.Is(err, os.ErrPermission)
}

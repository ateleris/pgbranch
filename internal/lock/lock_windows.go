//go:build windows

package lock

import (
	"errors"
	"syscall"
)

// processAlive reports whether pid identifies a running process. Opening the
// process is not enough: that also succeeds for an exited process as long as
// anything still holds a handle to it. A process handle is signaled once the
// process has exited, so a wait that times out means it is still running.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	handle, err := syscall.OpenProcess(syscall.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return errors.Is(err, syscall.ERROR_ACCESS_DENIED)
	}
	defer func() { _ = syscall.CloseHandle(handle) }()

	event, err := syscall.WaitForSingleObject(handle, 0)
	return err != nil || event == syscall.WAIT_TIMEOUT
}

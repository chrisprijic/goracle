//go:build windows

package process

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

// Supported reports whether the platform has file locks.
const Supported = true

var lockFileEx = syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")

const (
	lockShared          = 0x0
	lockExclusive       = 0x2
	lockFailImmediately = 0x1
	errLockViolation    = syscall.Errno(33)
	detachedProcess     = 0x8
)

// Lock takes an exclusive lock on the file without waiting, and makes the
// file if there is none. Windows releases the lock when the holder dies.
// Lock returns nil when another process holds it.
func Lock(name string) (*os.File, error) { return lock(name, os.O_CREATE, lockExclusive) }

// Locked reports whether a process holds the lock of the file, which must
// exist. Two callers at once do not see each other.
func Locked(name string) (bool, error) {
	f, err := lock(name, 0, lockShared)
	if f == nil {
		return err == nil, err
	}
	return false, f.Close()
}

func lock(name string, create int, how uintptr) (*os.File, error) {
	f, err := os.OpenFile(name, os.O_RDWR|create, 0o600)
	if err != nil {
		return nil, err
	}
	var overlapped syscall.Overlapped
	r, _, err := lockFileEx.Call(f.Fd(), how|lockFailImmediately, 0, 1, 0, uintptr(unsafe.Pointer(&overlapped)))
	if r == 0 {
		f.Close()
		if errors.Is(err, errLockViolation) {
			return nil, nil
		}
		return nil, err
	}
	return f, nil
}

// Detach starts cmd with no console and in its own process group.
func Detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | detachedProcess,
		HideWindow:    true,
	}
}

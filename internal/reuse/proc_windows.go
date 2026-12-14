//go:build windows

package reuse

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"
)

var lockFileEx = syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")

const (
	lockExclusive       = 0x2
	lockFailImmediately = 0x1
	errLockViolation    = syscall.Errno(33)
	detachedProcess     = 0x8
)

// tryLock takes an exclusive lock on the file without waiting. Windows
// releases it when the holder dies. It returns nil when another process
// holds the lock.
func tryLock(name string) (*os.File, error) {
	f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	var overlapped syscall.Overlapped
	r, _, err := lockFileEx.Call(f.Fd(), lockExclusive|lockFailImmediately, 0, 1, 0, uintptr(unsafe.Pointer(&overlapped)))
	if r == 0 {
		f.Close()
		if errors.Is(err, errLockViolation) {
			return nil, nil
		}
		return nil, err
	}
	return f, nil
}

func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | detachedProcess,
		HideWindow:    true,
	}
}

// killTree kills the daemon. Processes it started keep running.
func killTree(pid int) {
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}

// socketDir is under the user's own temporary directory.
func socketDir() (string, error) {
	dir := filepath.Join(os.TempDir(), "oracle-gaps")
	return dir, os.MkdirAll(dir, 0o700)
}

func checkSocket(name string) error {
	_, err := os.Lstat(name)
	return err
}

const daemonSupported = true

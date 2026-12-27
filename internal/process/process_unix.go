//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package process

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// Supported reports whether the platform has file locks.
const Supported = true

// Lock takes an exclusive lock on the file without waiting, and makes the
// file if there is none. The kernel releases the lock when the holder dies,
// so none is left stale. Lock returns nil when another process holds it.
func Lock(name string) (*os.File, error) { return lock(name, os.O_CREATE, syscall.LOCK_EX) }

// Locked reports whether a process holds the lock of the file, which must
// exist. Two callers at once do not see each other.
func Locked(name string) (bool, error) {
	f, err := lock(name, 0, syscall.LOCK_SH)
	if f == nil {
		return err == nil, err
	}
	return false, f.Close()
}

func lock(name string, create, how int) (*os.File, error) {
	f, err := os.OpenFile(name, os.O_RDWR|create, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), how|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, nil
		}
		return nil, err
	}
	return f, nil
}

// Detach starts cmd in its own session, so a signal to the caller's terminal
// or process group does not reach it, and its process group holds the
// processes it starts.
func Detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

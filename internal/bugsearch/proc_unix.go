//go:build darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd

package bugsearch

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// errPlatform is nil: bug-search runs on Unix systems with flock.
var errPlatform error

// ownGroup makes cmd the leader of a new process group, so killGroup stops
// it and everything it starts.
func ownGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

func killGroup(pid int) { _ = syscall.Kill(-pid, syscall.SIGKILL) }

// tryLock takes the exclusive flock of f without waiting and reports
// whether it got it. Each open of a file locks apart, even in one process.
func tryLock(f *os.File) (bool, error) {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return false, nil
	}
	return err == nil, err
}

// signalOf is the number of the signal that ended a process, when one did.
func signalOf(ps *os.ProcessState) (int, bool) {
	ws, ok := ps.Sys().(syscall.WaitStatus)
	return int(ws.Signal()), ok && ws.Signaled()
}

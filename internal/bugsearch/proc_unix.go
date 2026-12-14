//go:build unix

package bugsearch

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// errPlatform is nil: bug-search runs on Unix systems.
var errPlatform error

// ownGroup makes cmd the leader of a new process group, so killGroup stops
// it and everything it starts.
func ownGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

func killGroup(pid int) { _ = syscall.Kill(-pid, syscall.SIGKILL) }

// alive reports whether pid names a live process, one this user may signal or not.
func alive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// signalOf is the number of the signal that ended a process, when one did.
func signalOf(ps *os.ProcessState) (int, bool) {
	ws, ok := ps.Sys().(syscall.WaitStatus)
	return int(ws.Signal()), ok && ws.Signaled()
}

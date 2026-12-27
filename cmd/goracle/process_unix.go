//go:build unix

package main

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// supervise starts cmd in a process group of its own, which a cancel kills
// whole, so no process a test started outlives its run.
func supervise(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}

// reap kills what is left of cmd's process group once cmd has ended.
func reap(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

// terminate asks a run to stop. The run ends its tests, cleans up, and
// writes its done line.
func terminate(p *os.Process) error { return p.Signal(syscall.SIGTERM) }

// endGroup asks the processes left in this process's group to stop, when it
// leads the group, as a run that start launched does. The signal comes to
// this process too, which must handle it.
func endGroup() {
	if syscall.Getpgrp() == os.Getpid() {
		_ = syscall.Kill(0, syscall.SIGTERM)
	}
}

// alive reports whether a process with this pid runs.
func alive(pid int) bool { return !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }

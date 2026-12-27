//go:build !unix

package main

import (
	"os"
	"os/exec"
	"strconv"
)

// supervise makes a cancel kill cmd's process tree. Windows has taskkill
// for that. Where it fails, the wait delay kills cmd alone.
func supervise(cmd *exec.Cmd) {
	cmd.Cancel = func() error { return terminate(cmd.Process) }
}

// terminate kills p and the processes it started. Windows has no signal that
// asks a process without a console to stop.
func terminate(p *os.Process) error {
	return exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(p.Pid)).Run()
}

// reap does nothing: once cmd has ended, Windows no longer links the
// processes it started to it.
func reap(*exec.Cmd) {}

// endGroup does nothing: Windows has no process groups to signal.
func endGroup() {}

// alive reports whether a process with this pid may run. Where the system
// cannot tell, it answers yes, so a claim is never taken over.
func alive(pid int) bool {
	_, err := os.FindProcess(pid)
	return err == nil
}

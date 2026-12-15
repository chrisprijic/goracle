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
	cmd.Cancel = func() error {
		return exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
	}
}

// reap does nothing: once cmd has ended, Windows no longer links the
// processes it started to it.
func reap(*exec.Cmd) {}

// alive reports whether a process with this pid may run. Where the system
// cannot tell, it answers yes, so a claim is never taken over.
func alive(pid int) bool {
	_, err := os.FindProcess(pid)
	return err == nil
}

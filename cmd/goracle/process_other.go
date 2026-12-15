//go:build !unix

package main

import (
	"os"
	"os/exec"
)

func supervise(cmd *exec.Cmd) {}

// alive reports whether a process with this pid may run. Where the system
// cannot tell, it answers yes, so a claim is never taken over.
func alive(pid int) bool {
	_, err := os.FindProcess(pid)
	return err == nil
}

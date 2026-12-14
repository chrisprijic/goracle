//go:build !unix

package main

import "os/exec"

func supervise(cmd *exec.Cmd) {}

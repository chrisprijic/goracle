//go:build !(darwin || dragonfly || freebsd || linux || netbsd || openbsd || windows)

package process

import (
	"os"
	"os/exec"
)

// Supported reports whether the platform has file locks.
const Supported = false

// Lock fails with ErrUnsupported.
func Lock(string) (*os.File, error) { return nil, ErrUnsupported }

// Locked fails with ErrUnsupported.
func Locked(string) (bool, error) { return false, ErrUnsupported }

// Detach does nothing.
func Detach(*exec.Cmd) {}

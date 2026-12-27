//go:build !(darwin || dragonfly || freebsd || linux || netbsd || openbsd || windows)

package reuse

import (
	"errors"
	"os"
	"os/exec"
)

var errNoDaemon = errors.New("this platform has no daemon support")

func tryLock(string) (*os.File, error) { return nil, errNoDaemon }
func detach(*exec.Cmd)                 {}
func killTree(int)                     {}
func privateDir(dir string) error      { return os.MkdirAll(dir, 0o700) }
func checkSocket(name string) error    { return errNoDaemon }

const daemonSupported = false

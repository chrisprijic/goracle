//go:build !(darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd)

package bugsearch

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
)

// errPlatform refuses every command before it starts: setup commands run
// with sh, a limit stops a whole process group, a snapshot run holds a
// flock, and trees are linked and sealed with Unix symlinks and file modes.
var errPlatform = errors.New("bug-search runs on Unix systems with flock only, not on " + runtime.GOOS)

func ownGroup(*exec.Cmd)                    {}
func killGroup(int)                         {}
func tryLock(*os.File) (bool, error)        { return false, errPlatform }
func signalOf(*os.ProcessState) (int, bool) { return 0, false }

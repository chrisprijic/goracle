//go:build !unix

package bugsearch

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
)

// errPlatform refuses every command before it starts: setup commands run
// with sh, a limit stops a whole process group, and trees are linked and
// sealed with Unix symlinks and file modes.
var errPlatform = errors.New("bug-search runs on Unix systems only, not on " + runtime.GOOS)

func ownGroup(*exec.Cmd)                    {}
func killGroup(int)                         {}
func alive(int) bool                        { return true }
func signalOf(*os.ProcessState) (int, bool) { return 0, false }

//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package reuse

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

// killTree kills a daemon and the processes in its group.
func killTree(pid int) {
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	_ = syscall.Kill(pid, syscall.SIGKILL)
}

// privateDir makes a directory that only this user can enter, or refuses one
// that others can.
func privateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0o077 != 0 || !ownedByUs(info) {
		return fmt.Errorf("%s is %w private directory", dir, errNotOurs)
	}
	return nil
}

// checkSocket refuses a socket another user made, so a request, which
// carries this process's environment, goes only to this user's daemon.
func checkSocket(name string) error {
	info, err := os.Lstat(name)
	if err != nil {
		return err
	}
	if info.Mode()&fs.ModeSocket == 0 || !ownedByUs(info) {
		return fmt.Errorf("%s is %w socket", name, errNotOurs)
	}
	return nil
}

func ownedByUs(info fs.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}

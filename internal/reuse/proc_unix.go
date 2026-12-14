//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package reuse

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// tryLock takes an exclusive lock on the file without waiting. The kernel
// releases it when the holder dies, so a lock is never left stale. It
// returns nil when another process holds the lock.
func tryLock(name string) (*os.File, error) {
	f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, nil
		}
		return nil, err
	}
	return f, nil
}

// detach starts the daemon in its own session, so a signal to the client's
// terminal or process group does not reach it, and its process group holds
// the processes it starts.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// killTree kills a daemon and the processes in its group.
func killTree(pid int) {
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	_ = syscall.Kill(pid, syscall.SIGKILL)
}

// socketDir is a directory only this user can enter, for daemon sockets.
func socketDir() (string, error) {
	dir := filepath.Join(os.TempDir(), fmt.Sprintf("oracle-gaps-%d", os.Getuid()))
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode().Perm()&0o077 != 0 || !ownedByUs(info) {
		return "", fmt.Errorf("%s is %w private directory", dir, errNotOurs)
	}
	return dir, nil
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

const daemonSupported = true

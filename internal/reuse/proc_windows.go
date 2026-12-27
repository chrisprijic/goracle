//go:build windows

package reuse

import "os"

// killTree kills the daemon. Processes it started keep running.
func killTree(pid int) {
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}

// privateDir makes a directory. It is under the user's own temporary
// directory.
func privateDir(dir string) error { return os.MkdirAll(dir, 0o700) }

func checkSocket(name string) error {
	_, err := os.Lstat(name)
	return err
}

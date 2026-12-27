//go:build !(darwin || dragonfly || freebsd || linux || netbsd || openbsd || windows)

package reuse

import (
	"os"

	"github.com/chrisprijic/goracle/internal/process"
)

func killTree(int)                  {}
func privateDir(dir string) error   { return os.MkdirAll(dir, 0o700) }
func checkSocket(name string) error { return process.ErrUnsupported }

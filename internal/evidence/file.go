package evidence

import (
	"cmp"
	"os"
	"path/filepath"
	"strings"
)

// Root is the directory that printed file names are relative to, for the
// absolute directory dir: the nearest directory at or above it that holds a
// .git entry (oracle-replay/index.mjs lines 89 to 98), or else the nearest
// that holds go.mod, or else dir. Go runs a test in its package directory,
// so a name relative to that alone could name a file of another package.
func Root(dir string) string {
	mod := ""
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		if _, err := os.Lstat(filepath.Join(d, "go.mod")); err == nil && mod == "" {
			mod = d
		}
		if filepath.Dir(d) == d {
			return cmp.Or(mod, dir)
		}
	}
}

// TestFile is how a printed command, a witness and goracle replay name the
// test file at the absolute path: relative to Root of its directory, in
// slash form, with a leading - written as ./- so that a command does not
// read it as a flag (oracle-property.ts lines 2441 to 2458).
func TestFile(path string) string {
	rel, err := filepath.Rel(Root(filepath.Dir(path)), path)
	if err != nil {
		return path
	}
	rel = filepath.ToSlash(rel)
	if strings.HasPrefix(rel, "-") {
		return "./" + rel
	}
	return rel
}

package evidence

import (
	"os"
	"path/filepath"
	"strings"
)

// TestFile is how a printed command, a witness and goracle replay name the
// test file at path: relative to the nearest directory above it that holds
// a .git entry, or else to dir, in slash form, with a leading - written as
// ./- so that a command does not read it as a flag (oracle-property.ts
// lines 2441 to 2458).
func TestFile(path, dir string) string {
	base := dir
	for d := filepath.Dir(path); ; d = filepath.Dir(d) {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			base = d
			break
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	rel, err := filepath.Rel(base, path)
	if err != nil {
		return path
	}
	rel = filepath.ToSlash(rel)
	if strings.HasPrefix(rel, "-") {
		return "./" + rel
	}
	return rel
}

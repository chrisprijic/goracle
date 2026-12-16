// Package declarations reads, from source alone, which production code each
// test of a Go package declares that it owns. It is the Go form of
// upstream's readDeclarations (oracle-gaps/declarations.mjs line 302), for
// tools that list or check a package's owners without running its tests.
package declarations

import (
	"context"
	"path/filepath"

	"github.com/chrisprijic/goracle/internal/ownership"
)

// Declarations are a package's ownership declarations.
type Declarations struct {
	// Tests maps each top-level test that writes an Owns field to the
	// entries its reference tree writes there, as docs/ownership.md says.
	Tests map[string][]string
	// Problems lists the test code whose entries could not be read.
	Problems []Problem
}

// A Problem is test code whose Owns entries could not be read statically:
// a value of a form the reader does not follow, a test file that does not
// parse, or a test package that does not type-check.
type Problem struct {
	Test     string // the top-level test, empty for a whole file or package
	Position string // file.go:line:column
	Reason   string
}

func (p Problem) Error() string {
	if p.Test == "" {
		return p.Position + ": " + p.Reason
	}
	return p.Position + ": " + p.Test + ": " + p.Reason
}

// Read reads the declarations of the package in dir with the current Go
// build settings. Upstream reads one test file at a time. Go reads the
// package, since an entry can reach a test through another of its files.
func Read(dir string) (Declarations, error) {
	path, err := filepath.Abs(dir)
	if err != nil {
		return Declarations{}, err
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return Declarations{}, err
	}
	g, err := ownership.Analyze(context.Background(), real)
	if err != nil {
		return Declarations{}, err
	}
	d := Declarations{Tests: g.Declarations()}
	for _, p := range g.Problems() {
		d.Problems = append(d.Problems, Problem(p))
	}
	return d, nil
}

// Package declarations reads Go oracle ownership without running tests.
package declarations

import (
	"path/filepath"

	"github.com/chrisprijic/goracle/internal/ownership"
)

// Graph resolves file and declaration owners through the static reference
// tree of a Go package. Declarations returns the entries by top-level test.
// Problems lists declarations that could not be resolved statically.
type Graph = ownership.Graph

type Problem = ownership.Problem

// Analyze loads the package in dir with the current Go build settings.
func Analyze(dir string) (*Graph, error) {
	path, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	return ownership.Analyze(real)
}

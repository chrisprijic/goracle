// The module cache boundary in fingerprint.go is a directory boundary.
// Fingerprint reads local sources and trusts versions for cached modules.
//
//	Fingerprint(pkg, nil) // → reads source in /work/cache-extra when GOMODCACHE is /work/cache
//
// A shared string prefix does not imply ancestry. The model compares
// component slices, while the driver feeds the platform's directory syntax
// to the same predicate Fingerprint uses. These are lexical paths on one
// volume. Resolving symbolic links is a separate step.
package reuse

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	g "github.com/chrisprijic/goracle"
)

type components struct {
	Root, Path []string
	Cancel     bool
}

func TestCacheBoundary(t *testing.T) {
	p := g.Property[components, bool]{
		ID:   "cache-boundary",
		Owns: []string{"fingerprint.go#within"},
		Law:  g.Law{Name: "membership", Statement: "Only the cache root and its descendants are inside it. Canceled path segments preserve membership.", Authority: "Fingerprint and docs/reuse.md", Limits: "Absolute paths under the same root on the host platform."},
		Cases: []g.Case[components]{
			{Name: "prefix", History: components{Root: []string{"cache"}, Path: []string{"cache-extra"}}},
			{Name: "descendant", History: components{Root: []string{"cache"}, Path: []string{"cache", "pkg"}, Cancel: true}},
			{Name: "parent", History: components{Root: []string{"lib", "pkg"}, Path: []string{"lib"}}},
		},
		Generate: func(t *g.Tape) components {
			draw := func() []string {
				xs := make([]string, t.Intn(5))
				for i := range xs {
					xs[i] = []string{"a", "ab", "b"}[t.Intn(3)]
				}
				return xs
			}
			return components{draw(), draw(), t.Intn(2) == 0}
		},
		Seeds: []uint64{17}, Runs: 40,
		Model: func(h components) g.Trace[bool] {
			inside := len(h.Path) >= len(h.Root) && slices.Equal(h.Path[:len(h.Root)], h.Root)
			return g.Trace[bool]{{Checkpoint: "inside", Value: inside}}
		},
		Driver: func(h components, r *g.Recorder[bool]) error {
			sep := string(filepath.Separator)
			root := sep + "work" + sep
			path := root
			if h.Cancel {
				path += "tmp" + sep + ".." + sep
			}
			r.Observe("inside", within(path+strings.Join(h.Path, sep), root+strings.Join(h.Root, sep)))
			return nil
		},
		Calibrations: []g.Calibration[components, bool]{{Name: "string prefix", Case: "prefix", Law: "membership", Corrupt: func(t g.Trace[bool]) g.Trace[bool] { t[0].Value = true; return t }}},
	}
	p.Run(t)
}

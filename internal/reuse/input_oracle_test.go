// Fingerprint includes reachable source and declared data, even when
// their timestamps stay fixed. It owns fingerprint.go at the digest
// returned to the gap runner.
//
//	Fingerprint(pkg, nil) // → same digest after an unrelated package changes
//	Fingerprint(pkg, nil) // → new digest after an imported source changes
//	Fingerprint(pkg, []string{"../data"}) // → new digest after data changes
//
// A same-length edit need not advance a timestamp. Each history changes
// one file in a local module, resets its times, then restores its bytes.
// Reachability follows the fixture's import graph and declaration list.
// The model compares identities only. The digest algorithm, remote modules
// and the contents of the Go installation are outside the law.
package reuse

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	g "github.com/chrisprijic/goracle"
)

type digestRelation struct{ Changed, Restored bool }

func TestCacheInputs(t *testing.T) {
	p := g.Property[string, digestRelation]{
		ID:   "cache-inputs",
		Owns: []string{"fingerprint.go#Fingerprint", "fingerprint.go#manifest.packageDir", "fingerprint.go#manifest.tree"},
		Law:  g.Law{Name: "inputs", Statement: "A same-size edit changes the cache identity exactly for a tracked input. Restoring the bytes restores the identity.", Authority: "docs/reuse.md, What a fingerprint covers", Limits: "An absolute package path, its local dependency, a sibling package, test data and a declared external file."},
		Cases: []g.Case[string]{
			{Name: "imported", History: "dep/b.go"},
			{Name: "unrelated", History: "other/c.go"},
			{Name: "package", History: "pkg/notes.txt"},
			{Name: "fixture", History: "pkg/testdata/in"},
			{Name: "declared", History: "../outside/data.txt"},
		},
		Model: func(name string) g.Trace[digestRelation] {
			return g.Trace[digestRelation]{{Checkpoint: "digest", Value: digestRelation{Changed: name != "other/c.go", Restored: true}}}
		},
		Driver: func(name string, r *g.Recorder[digestRelation]) error {
			switch name {
			case "dep/b.go", "other/c.go", "pkg/notes.txt", "pkg/testdata/in", "../outside/data.txt":
			default:
				return fmt.Errorf("unknown fixture input %q", name)
			}
			f := newFixture(t)
			path := filepath.Join(f.root, name)
			before := f.fingerprint(t)
			info, err := os.Stat(path)
			if err != nil {
				return err
			}
			old, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			from, to := "e", "E"
			switch name {
			case "dep/b.go":
				from, to = "return 1", "return 2"
			case "other/c.go":
				from, to = "other", "Other"
			}
			next := bytes.Replace(old, []byte(from), []byte(to), 1)
			if bytes.Equal(old, next) {
				return fmt.Errorf("no edit for %s", name)
			}
			if err := os.WriteFile(path, next, 0600); err != nil {
				return err
			}
			if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
				return err
			}
			changed := f.fingerprint(t)
			if err := os.WriteFile(path, old, 0600); err != nil {
				return err
			}
			r.Observe("digest", digestRelation{changed != before, f.fingerprint(t) == before})
			return nil
		},
		Calibrations: []g.Calibration[string, digestRelation]{
			{Name: "stale import", Case: "imported", Law: "inputs", Corrupt: func(t g.Trace[digestRelation]) g.Trace[digestRelation] { t[0].Value.Changed = false; return t }},
			{Name: "sibling invalidation", Case: "unrelated", Law: "inputs", Corrupt: func(t g.Trace[digestRelation]) g.Trace[digestRelation] { t[0].Value.Changed = true; return t }},
		},
	}
	p.Run(t)
}

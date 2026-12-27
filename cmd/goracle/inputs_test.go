package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/internal/evidence"
)

func TestInputBoundary(t *testing.T) {
	pkg, dir := t.TempDir(), t.TempDir()
	log := filepath.Join(dir, "actions")
	r := runner{options: options{pkg: pkg, inputs: []string{filepath.Join(pkg, "assets")}}}
	for op, want := range map[string]bool{"open a.go": true, "open .git": false, "stat testdata/value": true, "open assets/plan": true, "open assets-old/state": false, "open ../other": false, "chdir ..": false, "stat ./sub/state": false, "getenv VAR": true,
		"stat " + filepath.Join(filepath.Dir(pkg), ".git"): true, "open " + filepath.Join(filepath.Dir(pkg), ".git"): false, "stat ../other/.git": false, "stat " + filepath.Join(filepath.Dir(pkg), "go.mod"): true, "stat ../other/go.mod": false, "open " + filepath.Join(dir, "record"): true} {
		if err := os.WriteFile(log, []byte("# test log\n"+op+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		asked, ok := r.tracked(log, dir)
		if ok != want {
			t.Errorf("wrong caching decision for %s", op)
		}
		if name, _ := strings.CutPrefix(op, "getenv "); name != op && !slices.Equal(asked, []string{name}) {
			t.Errorf("%s asked for %v", op, asked)
		}
	}
}

// Whatever can change a mutant's result changes the key, and what differs
// between two equal runs does not.
func TestBaseKey(t *testing.T) {
	type run struct {
		*runner
		baseline
		overlay map[string][]byte
		tests   []string
	}
	key := func(change func(*run)) string {
		r := run{runner: &runner{options: options{timeout: time.Second, hang: time.Second}}, overlay: map[string][]byte{"a.go": []byte("1")}, tests: []string{"B"}}
		r.baseline = baseline{
			rows:     records{"A": {Digest: "1"}, "Flaky": {Digest: "1"}},
			excluded: map[string]exclusion{"Flaky": nondeterministic},
			work:     map[string]uint64{"A": 1}, most: map[string]uint64{"a_test.go": 1},
		}
		change(&r)
		return r.baseKey(r.baseline, r.overlay, r.tests)
	}
	same := key(func(*run) {})
	for name, tc := range map[string]struct {
		counts bool
		change func(*run)
	}{
		"inputs":          {true, func(r *run) { r.reads.Digest = "2" }},
		"overlay":         {true, func(r *run) { r.overlay["a.go"] = []byte("2") }},
		"sources":         {true, func(r *run) { r.sources = []string{"a.go"} }},
		"seed":            {true, func(r *run) { r.seed = 2 }},
		"explicit seed":   {true, func(r *run) { r.explicitSeed = true }},
		"prefix":          {true, func(r *run) { r.prefix = "P" }},
		"timeout":         {true, func(r *run) { r.timeout++ }},
		"hang limit":      {true, func(r *run) { r.hang++ }},
		"ordinary tests":  {true, func(r *run) { r.tests = nil }},
		"record":          {true, func(r *run) { r.rows["A"] = evidence.Record{Digest: "2"} }},
		"left out test":   {true, func(r *run) { r.excluded["C"] = nondeterministic }},
		"work":            {true, func(r *run) { r.baseline.work["A"] = 2 }},
		"most work":       {true, func(r *run) { r.most["a_test.go"] = 2 }},
		"left out record": {false, func(r *run) { r.rows["Flaky"] = evidence.Record{Digest: "2"} }},
		"times":           {false, func(r *run) { r.seconds[0] = 2 }},
		"report folder":   {false, func(r *run) { r.out = "out" }},
	} {
		if got := key(tc.change) != same; got != tc.counts {
			t.Errorf("%s changes the key: %t, want %t", name, got, tc.counts)
		}
	}
}

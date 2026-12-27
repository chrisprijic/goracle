package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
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

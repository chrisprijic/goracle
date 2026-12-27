package main

import (
	"os"
	"path/filepath"
	"strings"
)

// A Go test action log can show reads outside the fingerprint. Refuse
// reuse for those runs, including reads of paths that did not exist.
// asked holds the environment variables that the run read by name.
func (r *runner) tracked(log, dir string) (asked []string, ok bool) {
	b, err := os.ReadFile(log)
	if err != nil || !strings.HasPrefix(string(b), "# test log\n") {
		return nil, false
	}
	for _, line := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")[1:] {
		op, name, _ := strings.Cut(line, " ")
		switch op {
		case "getenv":
			asked = append(asked, name)
		case "open", "stat":
			if !filepath.IsAbs(name) {
				name = filepath.Join(r.pkg, name)
			}
			name = filepath.Clean(name)
			if inside(dir, name) || inside(filepath.Join(r.pkg, "testdata"), name) {
				continue
			}
			// The runner names the test file from the nearest .git entry
			// or go.mod above the package. The name is in the baseline
			// records, which the reuse key covers.
			if base := filepath.Base(name); op == "stat" && (base == ".git" || base == "go.mod") && inside(filepath.Dir(name), r.pkg) {
				continue
			}
			if filepath.Dir(name) == r.pkg && filepath.Base(name) != ".git" {
				if info, err := os.Stat(name); os.IsNotExist(err) || err == nil && !info.IsDir() {
					continue
				}
			}
			declared := false
			for _, root := range r.inputs {
				if inside(root, name) {
					declared = true
					break
				}
			}
			if !declared {
				return nil, false
			}
		default:
			return nil, false
		}
	}
	return asked, true
}

// untracked reports whether a mutant's run read what the store key does not
// hold: a file outside the inputs, or a variable that no unmodified run read
// and no test names.
func (r *runner) untracked(run execution) bool {
	return run.Untracked || !r.reads.Covers(run.Asked)
}

func inside(root, name string) bool {
	rel, err := filepath.Rel(root, name)
	return err == nil && filepath.IsLocal(rel)
}

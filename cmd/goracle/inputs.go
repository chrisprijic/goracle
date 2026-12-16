package main

import (
	"os"
	"path/filepath"
	"strings"
)

// A Go test action log can show reads outside the fingerprint. Refuse
// reuse for those runs, including reads of paths that did not exist.
func (r *runner) tracked(log, dir string) bool {
	b, err := os.ReadFile(log)
	if err != nil || !strings.HasPrefix(string(b), "# test log\n") {
		return false
	}
	for _, line := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")[1:] {
		op, name, _ := strings.Cut(line, " ")
		switch op {
		case "getenv":
			continue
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
			if filepath.Dir(name) == r.pkg {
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
				return false
			}
		default:
			return false
		}
	}
	return true
}

func inside(root, name string) bool {
	rel, err := filepath.Rel(root, name)
	return err == nil && filepath.IsLocal(rel)
}

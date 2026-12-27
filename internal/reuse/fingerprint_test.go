package reuse

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fixture is a module with a package under test, a local dependency, an
// unrelated package, and a file outside the module that the tests declare.
type fixture struct {
	root, pkg, outside string
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	root := t.TempDir()
	f := fixture{root: filepath.Join(root, "mod"), outside: filepath.Join(root, "outside")}
	f.pkg = filepath.Join(f.root, "pkg")
	for name, text := range map[string]string{
		"go.mod":          "module example.com/fp\n\ngo 1.23\n",
		"pkg/a.go":        "package pkg\n\nimport \"example.com/fp/dep\"\n\nfunc A() int { return dep.B() }\n",
		"pkg/a_test.go":   "package pkg\n\nimport \"testing\"\n\nvar input = \"GORACLE_REUSE_TEST_INPUT\"\n\nfunc TestA(t *testing.T) {}\n",
		"pkg/notes.txt":   "read by a test\n",
		"pkg/testdata/in": "fixture\n",
		"dep/b.go":        "package dep\n\nfunc B() int { return 1 }\n",
		"dep/README.md":   "docs\n",
		"other/c.go":      "package other\n",
	} {
		mustWrite(t, filepath.Join(f.root, name), text)
	}
	mustWrite(t, filepath.Join(f.outside, "data.txt"), "external\n")
	return f
}

func (f fixture) inputs(t *testing.T) Inputs {
	t.Helper()
	in, err := ReadInputs(t.Context(), f.pkg, []string{filepath.Join(f.outside, "data.txt"), "../../outside/absent"})
	if err != nil {
		t.Fatal(err)
	}
	return in
}

func (f fixture) fingerprint(t *testing.T) string {
	t.Helper()
	in := f.inputs(t)
	return in.Digest + in.Variables()
}

func TestFingerprintSeesEveryInput(t *testing.T) {
	f := newFixture(t)
	base := f.fingerprint(t)
	if again := f.fingerprint(t); again != base {
		t.Fatal("fingerprint is not stable")
	}
	edit := func(name, text string) func(*testing.T) {
		return func(t *testing.T) { mustWrite(t, filepath.Join(f.root, name), text) }
	}
	for name, change := range map[string]func(*testing.T){
		"package source":      edit("pkg/a.go", "package pkg\n\nimport \"example.com/fp/dep\"\n\nfunc A() int { return dep.B() + 1 }\n"),
		"test source":         edit("pkg/a_test.go", "package pkg\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) { t.Log() }\n"),
		"new file in package": edit("pkg/b.go", "package pkg\n"),
		"package data file":   edit("pkg/notes.txt", "read by a test, changed\n"),
		"package data file mode": func(t *testing.T) {
			if err := os.Chmod(filepath.Join(f.pkg, "notes.txt"), 0o444); err != nil {
				t.Fatal(err)
			}
		},
		"testdata file":         edit("pkg/testdata/in", "fixture changed\n"),
		"new testdata file":     edit("pkg/testdata/deep/new", "x"),
		"dependency source":     edit("dep/b.go", "package dep\n\nfunc B() int { return 2 }\n"),
		"new dependency source": edit("dep/b_extra.go", "package dep\n"),
		"go.mod":                edit("go.mod", "module example.com/fp\n\ngo 1.23\n\n// changed module input\n"),
		"new go.sum":            edit("go.sum", ""),
		"declared file":         edit("../outside/data.txt", "external changed\n"),
		"declared file appears": edit("../outside/absent", "now here\n"),
		"environment variable":  func(t *testing.T) { t.Setenv("GORACLE_REUSE_TEST_INPUT", "set") },
		"go setting":            func(t *testing.T) { t.Setenv("GOFLAGS", "-tags=extra") },
		"cgo setting":           func(t *testing.T) { t.Setenv("CGO_ENABLED", "0") },
		"testdata becomes a link": func(t *testing.T) {
			dir := filepath.Join(f.root, "pkg/testdata")
			os.RemoveAll(dir)
			if err := os.Symlink(filepath.Join(f.root, "other"), dir); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			saved := t.TempDir()
			if err := os.CopyFS(saved, os.DirFS(filepath.Dir(f.root))); err != nil {
				t.Fatal(err)
			}
			defer restore(t, saved, filepath.Dir(f.root))
			change(t)
			if f.fingerprint(t) == base {
				t.Fatalf("fingerprint missed a change to the %s", name)
			}
		})
		if f.fingerprint(t) != base {
			t.Fatalf("restoring the %s did not restore the fingerprint", name)
		}
	}
}

func TestFingerprintIgnoresWhatTheTestsCannotReach(t *testing.T) {
	f := newFixture(t)
	base := f.fingerprint(t)
	for name, change := range map[string]func(*testing.T){
		"unrelated package":      func(t *testing.T) { mustWrite(t, filepath.Join(f.root, "other/c.go"), "package other\n\nvar X int\n") },
		"dependency docs":        func(t *testing.T) { mustWrite(t, filepath.Join(f.root, "dep/README.md"), "more docs\n") },
		"shell bookkeeping":      func(t *testing.T) { t.Setenv("OLDPWD", "/elsewhere"); t.Setenv("SHLVL", "9") },
		"file times":             func(t *testing.T) { touchAll(t, f.root) },
		"rewrite with same text": func(t *testing.T) { mustWrite(t, filepath.Join(f.pkg, "notes.txt"), "read by a test\n") },
	} {
		t.Run(name, func(t *testing.T) {
			change(t)
			if f.fingerprint(t) != base {
				t.Fatalf("fingerprint changed for the %s", name)
			}
		})
	}
}

// A package under the module cache directory is still the package under test.
func TestFingerprintSeesTargetInsideModuleCache(t *testing.T) {
	f := newFixture(t)
	t.Setenv("GOMODCACHE", filepath.Dir(f.root))
	base := f.fingerprint(t)
	mustWrite(t, filepath.Join(f.pkg, "a.go"), "package pkg\n\nimport \"example.com/fp/dep\"\n\nfunc A() int { return -dep.B() }\n")
	if f.fingerprint(t) == base {
		t.Fatal("fingerprint missed a change to the package under test")
	}
}

func TestFingerprintRefusesWhatItCannotRead(t *testing.T) {
	f := newFixture(t)
	if _, err := ReadInputs(t.Context(), "relative/pkg", nil); err == nil {
		t.Fatal("accepted a relative package directory")
	}
	mustWrite(t, filepath.Join(f.pkg, "a.go"), "not go\n")
	if _, err := ReadInputs(t.Context(), f.pkg, nil); err == nil {
		t.Fatal("fingerprinted a package go list rejects")
	}
}

func touchAll(t *testing.T, root string) {
	t.Helper()
	later := time.Now().Add(time.Hour)
	err := filepath.Walk(root, func(path string, _ os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		return os.Chtimes(path, later, later)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// restore makes dst hold exactly what saved holds.
func restore(t *testing.T, saved, dst string) {
	t.Helper()
	entries, err := os.ReadDir(dst)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(dst, e.Name())); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.CopyFS(dst, os.DirFS(saved)); err != nil {
		t.Fatal(err)
	}
}

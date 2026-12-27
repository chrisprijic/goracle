package reuse

import (
	"path/filepath"
	"slices"
	"testing"
)

// A variable counts when the tests can read it, however they do, and a
// session's own variables do not.
func TestVariablesThatCount(t *testing.T) {
	const name = "GORACLE_REUSE_TEST_INPUT"
	for _, tc := range []struct {
		reads, file, code string
		counts, all       bool
	}{
		{"nothing", "a_test.go", "", false, false},
		{"it in a comment", "a_test.go", "// " + name, false, false},
		{"it before the tests start", "a_test.go", "import \"os\"\nvar _ = os.Getenv(\"" + name + "\")", true, false},
		{"it through syscall", "a_test.go", "import \"syscall\"\nfunc init() { syscall.Getenv(`" + name + "`) }", true, false},
		{"it in a dependency", "../dep/c.go", "import \"os\"\nconst name = \"" + name + "\"\nvar _ = os.Getenv(name)", true, false},
		{"the whole environment", "../dep/c.go", "import \"os\"\nvar _ = os.Environ()", true, true},
		{"it by an escaped name", "a_test.go", "import \"os\"\nvar _ = os.Getenv(\"GORACLE_REUSE_TEST_\\x49NPUT\")", true, false},
		{"the whole environment, by a dot import", "a_test.go", "import . \"os\"\nvar _ = Environ()", true, true},
		{"it in a program it starts", "a_test.go", "import \"os/exec\"\nvar _ = exec.Command", true, true},
		{"it in a program that Go starts", "a_test.go", "import \"go/build\"\nvar _ = build.Default", true, true},
		{"it in a process it starts", "a_test.go", "import \"os\"\nvar _ = os.StartProcess", true, true},
		{"it in C", "../dep/c.go", "// #include <stdlib.h>\nimport \"C\"\nvar _ = C.getenv", true, true},
	} {
		t.Run(tc.reads, func(t *testing.T) {
			t.Setenv("CGO_ENABLED", "1")
			f := newFixture(t)
			mustWrite(t, filepath.Join(f.pkg, "a_test.go"), "package pkg\n")
			pkg := "pkg"
			if tc.file != "a_test.go" {
				pkg = "dep"
			}
			mustWrite(t, filepath.Join(f.pkg, tc.file), "package "+pkg+"\n\n"+tc.code+"\n")
			in := f.inputs(t)
			if got := in.counts(name); got != tc.counts {
				t.Errorf("counts %t, want %t", got, tc.counts)
			}
			if got := in.All != ""; got != tc.all {
				t.Errorf("every variable counts: %q, want %t", in.All, tc.all)
			}
			if in.counts("SHLVL") || in.counts("PWD") {
				t.Error("shell bookkeeping counts")
			}
			before := in.Variables()
			t.Setenv(name, "set")
			if changed := in.Variables() != before; changed != tc.counts {
				t.Errorf("setting it changes the digest: %t, want %t", changed, tc.counts)
			}
		})
	}
}

// Go reads some variables without a line in its test log, and the log names
// what the tests' code does not.
func TestVariablesBeyondTheCode(t *testing.T) {
	in := newFixture(t).inputs(t)
	for _, name := range slices.Concat(silent, folders) {
		if !in.counts(name) {
			t.Errorf("%s does not count", name)
		}
	}
	if in.counts("BUILT_AT_RUN_TIME") || in.Covers([]string{"TZ", "BUILT_AT_RUN_TIME"}) {
		t.Fatal("a variable counts before a test reads it")
	}
	if !in.Covers([]string{"TZ", "PWD"}) {
		t.Fatal("a run that reads only what counts, or never does, is not covered")
	}
	in.Ask([]string{"BUILT_AT_RUN_TIME"})
	if !in.counts("BUILT_AT_RUN_TIME") {
		t.Fatal("a variable that a test read does not count")
	}
}

// A changed file can read what the package does not.
func TestVariablesOfAChange(t *testing.T) {
	in := newFixture(t).inputs(t)
	const name = "READ_BY_A_CHANGE"
	reads := in.With([]byte("package pkg\n\nvar flag = os.Getenv(\"" + name + "\")\n"))
	copies := in.With([]byte("package pkg\n\nvar all = os.Environ()\n"))
	same := in.With([]byte("package pkg\n"))
	if !reads.counts(name) || !copies.counts(name) || same.counts(name) || in.counts(name) {
		t.Errorf("the variable counts %t for a file that reads it, %t for one that copies all, %t for one that reads none, and %t without a change",
			reads.counts(name), copies.counts(name), same.counts(name), in.counts(name))
	}
}

// A check without a store reads no inputs, and its empty ones are usable.
func TestNoInputs(t *testing.T) {
	t.Setenv("TZ", "UTC")
	t.Setenv("GOROOT", "/go")
	var in Inputs
	in.Variables()
	if got := in.Local(in.Portable("/w/a.go")); got != "/w/a.go" {
		t.Errorf("text comes back as %q", got)
	}
}

// Two checkouts of a repository have the same inputs, and a difference in a
// file shows.
func TestCheckoutsHaveTheSameInputs(t *testing.T) {
	f := newFixture(t)
	real, err := filepath.EvalSymlinks(f.root)
	if err != nil {
		t.Fatal(err)
	}
	f.root, f.pkg = real, filepath.Join(real, "pkg")
	gitAt(t, f.root, "init", "--quiet")
	gitAt(t, f.root, "add", ".")
	gitAt(t, f.root, "commit", "--quiet", "--message=x")
	second := f
	second.root = filepath.Join(filepath.Dir(f.root), "second")
	second.pkg = filepath.Join(second.root, "pkg")
	gitAt(t, f.root, "worktree", "add", "--quiet", second.root)
	t.Setenv("GORACLE_REUSE_TEST_INPUT", filepath.Join(f.root, "data"))
	fp := f.fingerprint(t)
	t.Setenv("GORACLE_REUSE_TEST_INPUT", filepath.Join(second.root, "data"))
	if second.fingerprint(t) != fp {
		t.Error("two checkouts have different inputs")
	}
	mustWrite(t, filepath.Join(second.root, "dep/b.go"), "package dep\n\nfunc B() int { return 2 }\n")
	if second.fingerprint(t) == fp {
		t.Error("a changed file in one checkout is missed")
	}
}

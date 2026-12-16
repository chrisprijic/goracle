package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A run claims its directory with run.pid, and a claim refuses another run
// (index.mjs lines 229 to 320).
func TestClaim(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out")
	pidfile := filepath.Join(out, "run.pid")
	if err := os.MkdirAll(out, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "error.log"), []byte("an earlier run's"), 0o600); err != nil {
		t.Fatal(err)
	}
	release, err := claim(out)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(pidfile); string(b) != fmt.Sprintf("%d\n", os.Getpid()) {
		t.Fatalf("run.pid holds %q", b)
	}
	if _, err := os.Stat(filepath.Join(out, "error.log")); !os.IsNotExist(err) {
		t.Fatal("the claim kept an earlier run's error.log")
	}
	if _, err := claim(out); err == nil || err.Error() != fmt.Sprintf("another run (pid %d) is using %s", os.Getpid(), out) {
		t.Fatal(err)
	}
	release()
	if _, err := os.Stat(pidfile); !os.IsNotExist(err) {
		t.Fatal("release left run.pid")
	}
	for text, want := range map[string]string{
		"2147483646\n": "run.pid names pid 2147483646, which is not running",
		"nobody\n":     "run.pid in " + out + " does not name a pid",
	} {
		if err := os.WriteFile(pidfile, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := claim(out); err == nil || err.Error() != want {
			t.Errorf("%q: %v", text, err)
		}
	}
}

// --out may name a directory that exists, as upstream's may.
func TestExistingOut(t *testing.T) {
	out := t.TempDir()
	var output bytes.Buffer
	code := runGaps([]string{"--no-store", "--package", "../../testdata/meter", "--source", "meter.go", "--diff-base", "no-such-revision", "--out", out}, &output, &output)
	if code != 2 || !strings.Contains(output.String(), "\nrefused: --diff-base \"no-such-revision\" names no commit") {
		t.Fatalf("exit %d\n%s", code, output.String())
	}
	if _, err := os.Stat(filepath.Join(out, "results.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "run.pid")); !os.IsNotExist(err) {
		t.Fatal("the run left its claim")
	}
}

// A refusal is written to the run's --out, also a refusal of the
// arguments, unless another run holds the directory (args.mjs lines 126
// to 135).
func TestRefusalReport(t *testing.T) {
	held := t.TempDir()
	if err := os.WriteFile(filepath.Join(held, "run.pid"), []byte(fmt.Sprintf("%d\n", os.Getpid())), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		out, flag, value string
		report           bool
	}{
		{t.TempDir(), "--sample", "0", true},
		{held, "--sample", "0", false},
		{t.TempDir(), "--mutants", filepath.Join(held, "none"), true},
	} {
		var output bytes.Buffer
		code := runGaps([]string{"--no-store", "--package", "../../testdata/meter", "--source", "meter.go", tc.flag, tc.value, "--out", tc.out}, &output, &output)
		_, err := os.Stat(filepath.Join(tc.out, "summary.md"))
		if code != 2 || (err == nil) != tc.report {
			t.Errorf("%s %s: exit %d, report %t\n%s", tc.flag, tc.value, code, err == nil, output.String())
		}
	}
}

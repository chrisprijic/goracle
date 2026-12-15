package main

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The binary passes Main's exit code to the process and its streams through.
func TestExitCodes(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "goracle")
	if out, err := exec.Command("go", "build", "-o", dir, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	for _, c := range []struct {
		args   []string
		code   int
		stdout string
		stderr string
	}{
		{nil, 2, "", "Usage: goracle"},
		{[]string{"--help"}, 0, "goracle <command>", ""},
		{[]string{"nope"}, 2, "", `unknown command "nope"`},
		{[]string{"help", "gaps"}, 0, "Usage: goracle gaps", ""},
		{[]string{"lint", "-h"}, 0, "", "usage: goracle lint"},
		{[]string{"replay", "-h"}, 0, "", "Usage of goracle replay"},
		{[]string{"init", "-h"}, 0, "", "Usage of goracle init"},
		{[]string{"bug-search"}, 2, "usage: goracle bug-search", ""},
		{[]string{"bug-search", "verify", "--help"}, 0, "usage: goracle bug-search", ""},
		{[]string{"bug-search", "verify", "--force", "x"}, 1, "", "bug-search: unknown option --force for verify"},
	} {
		cmd := exec.Command(bin, c.args...)
		cmd.Env = []string{"HOME=" + t.TempDir()}
		var stdout, stderr strings.Builder
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		code := 0
		if err := cmd.Run(); err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				t.Fatal(err)
			}
			code = exit.ExitCode()
		}
		if code != c.code || !strings.Contains(stdout.String(), c.stdout) || !strings.Contains(stderr.String(), c.stderr) ||
			(c.stdout == "" && stdout.Len() > 0) {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", c.args, code, stdout.String(), stderr.String())
		}
	}
}

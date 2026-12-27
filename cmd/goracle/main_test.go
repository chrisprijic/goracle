package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// commandPath is where the tests build the goracle command, in a
// directory that TestMain removes.
var commandPath string

func TestMain(m *testing.M) {
	code := m.Run()
	if commandPath != "" {
		os.RemoveAll(filepath.Dir(commandPath))
	}
	os.Exit(code)
}

// buildFlags build the command as go test built the tests, so under -race
// the command looks for races too.
var buildFlags = []string{"build"}

var build = sync.OnceValue(func() error {
	dir, err := os.MkdirTemp("", "goracle-test-")
	if err != nil {
		return err
	}
	commandPath = filepath.Join(dir, "goracle")
	if out, err := exec.Command("go", append(buildFlags, "-o", filepath.Dir(commandPath), ".")...).CombinedOutput(); err != nil {
		return fmt.Errorf("build: %v\n%s", err, out)
	}
	return nil
})

// command builds the goracle command once for all tests and returns its
// path.
func command(t *testing.T) string {
	t.Helper()
	if err := build(); err != nil {
		t.Fatal(err)
	}
	return commandPath
}

// cli runs the goracle command with env added to the test's environment,
// and returns its exit code and output. A test that passes the
// environment this way can run in parallel, where t.Setenv cannot.
func cli(t *testing.T, env []string, args ...string) (int, string) {
	t.Helper()
	cmd := exec.Command(command(t), args...)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if exit, ok := err.(*exec.ExitError); ok {
		return exit.ExitCode(), string(out)
	}
	if err != nil {
		t.Fatal(err)
	}
	return 0, string(out)
}

// The binary passes Main's exit code to the process and its streams through.
func TestExitCodes(t *testing.T) {
	bin := command(t)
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

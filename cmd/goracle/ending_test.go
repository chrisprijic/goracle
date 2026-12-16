package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestEndings(t *testing.T) {
	for _, tc := range []struct {
		err   error
		code  int
		lines []string
		state string
		log   bool
	}{
		{refuse("Fix it.", "bad input"), 2, []string{"refused: bad input", "fix: Fix it.", "goracle gaps: done refused, report "}, "refused", false},
		{errors.New("disk full"), 3, []string{"goracle gaps: error disk full: a bug in goracle gaps", "goracle gaps: done error, log "}, "internal-error", true},
	} {
		// A line break in a path prints as its escape, on the line it is
		// in. Windows names have none.
		dir := t.TempDir()
		if runtime.GOOS != "windows" {
			dir = filepath.Join(dir, "a\nb")
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		var out strings.Builder
		if code := end(&out, &out, dir, tc.err); code != tc.code {
			t.Errorf("%v: exit %d, want %d", tc.err, code, tc.code)
		}
		lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
		for _, line := range lines {
			if !strings.HasPrefix(line, "goracle gaps: ") && !strings.HasPrefix(line, "refused: ") && !strings.HasPrefix(line, "fix: ") {
				t.Errorf("%v: a line is split:\n%s", tc.err, out.String())
			}
		}
		for i, want := range tc.lines {
			if i >= len(lines) || !strings.HasPrefix(lines[i], want) {
				t.Errorf("%v: line %d is not %q:\n%s", tc.err, i, want, out.String())
			}
		}
		var results map[string]string
		b, err := os.ReadFile(filepath.Join(dir, "results.json"))
		if err == nil {
			err = json.Unmarshal(b, &results)
		}
		if err != nil || results["status"] != tc.state {
			t.Errorf("%v: results.json %s %v", tc.err, b, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "error.log")); (err == nil) != tc.log {
			t.Errorf("%v: error.log present %t, want %t", tc.err, err == nil, tc.log)
		}
	}
}

package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "error.log"), []byte("an earlier run's"), 0o600); err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		if code := end(&out, &out, dir, tc.err); code != tc.code {
			t.Errorf("%v: exit %d, want %d", tc.err, code, tc.code)
		}
		lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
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

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// gapsIn runs the compiled command with env and reads the report it wrote.
func gapsIn(t *testing.T, dir string, env []string, args ...string) (int, string, report, string) {
	t.Helper()
	code, output := cli(t, env, append([]string{"gaps", "--no-store", "--out", dir}, args...)...)
	var r report
	if b, err := os.ReadFile(filepath.Join(dir, "results.json")); err != nil {
		t.Fatalf("%v: exit %d: %s", err, code, output)
	} else if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	summary, err := os.ReadFile(filepath.Join(dir, "summary.md"))
	if err != nil {
		t.Fatal(err)
	}
	return code, output, r, string(summary)
}

// A property is obliged to catch the mutants of the code it lists. A kill
// in a helper that it only reaches counts, and a survivor there is
// uncovered, a warning and not a gap, until an entry lists the helper.
func TestListedOwnership(t *testing.T) {
	t.Parallel()
	temp := t.TempDir()
	for _, tc := range []struct {
		fixture, outcome, detected string
		code                       int
	}{
		{"strong", "killed", "", 0},
		{"weak", "uncovered", "not-infected", 0},
		{"listed", "survived", "", 1},
		{"broken", "uncovered", "indeterminate", 1},
	} {
		t.Run(tc.fixture, func(t *testing.T) {
			t.Parallel()
			code, output, r, summary := gapsIn(t, filepath.Join(temp, tc.fixture), []string{"LISTED_FIXTURE=" + tc.fixture}, "--package", "../../testdata/listed", "--source", "listed.go", "--fail-on-gaps")
			var helper *result
			for i, v := range r.Results {
				if v.ID == "listed.go:5:36" {
					helper = &r.Results[i]
				}
			}
			if code != tc.code || helper == nil || helper.Outcome != tc.outcome || helper.Detected != tc.detected {
				t.Fatalf("exit %d, helper %+v: %s", code, helper, output)
			}
			switch tc.fixture {
			case "weak":
				for _, line := range []string{" 0 gaps, 1 uncovered (warnings). ", "\ngoracle gaps: note uncovered fn helper (listed.go): 1 mutant\n"} {
					if !strings.Contains(output, line) {
						t.Errorf("no %q in %s", line, output)
					}
				}
				for _, line := range []string{"\n## uncovered at ` listed.go:5:36 `", "This is uncovered design, not an enforcement gap.", "\nReached outcome (not a kill): not-infected.\n"} {
					if !strings.Contains(summary, line) {
						t.Errorf("no %q in %s", line, summary)
					}
				}
			case "broken":
				if len(helper.FailedBy) == 0 || len(helper.BlockedBy) > 0 || !strings.Contains(summary, "\nReached by failing laws (not kills): ` TestCheck/check/0 `") {
					t.Errorf("failing laws of an uncovered mutant: %+v\n%s", helper, summary)
				}
			}
		})
	}
}

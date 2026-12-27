package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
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
		fixture           string
		outcome, detected outcome
		code              int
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

// A check of some files runs the owners of their code alone, so a failing
// oracle of another file neither runs nor makes the report provisional.
// With no --source the check judges every file an Owns entry names, and
// runs every test that declares one.
func TestScopeOfTheBaseline(t *testing.T) {
	t.Parallel()
	temp, env := t.TempDir(), []string{"LISTED_OTHER=fail"}
	code, output, r, _ := gapsIn(t, filepath.Join(temp, "source"), env, "--package", "../../testdata/listed", "--source", "listed.go", "--fail-on-gaps")
	if code != 0 || r.Provisional || len(r.Findings) != 0 || strings.Contains(output, "other_test.go") || !strings.Contains(r.Run.Inputs, "1 source files, 2 oracle files, 0 ordinary test files") {
		t.Errorf("a failing oracle of another file: exit %d: %s", code, output)
	}
	code, output, r, _ = gapsIn(t, filepath.Join(temp, "all"), env, "--package", "../../testdata/listed")
	judged := map[string]bool{}
	for _, v := range r.Results {
		judged[v.File] = true
	}
	if code != 0 || !slices.Equal(r.Options.Sources, []string{"listed.go", "other.go"}) || !judged["listed.go"] || !judged["other.go"] || !r.Provisional || !strings.Contains(output, "\ngoracle gaps: baseline fail testdata/listed/other_test.go: ") {
		t.Errorf("no --source: exit %d, sources %v: %s", code, r.Options.Sources, output)
	}
	plain := module(t, map[string]string{"plain.go": "package plain\n\nfunc F() int { return 1 }\n", "plain_test.go": "package plain\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) { _ = F() }\n"})
	if code, output := cli(t, nil, "gaps", "--no-store", "--package", plain, "--out", filepath.Join(temp, "plain")); code != 2 || !strings.Contains(output, "\nrefused: no test declares an Owns entry, so the check judges no file\n") {
		t.Errorf("no --source and no Owns: exit %d: %s", code, output)
	}
}

// --no-mutants runs the oracles once and judges no mutant, whatever selects
// mutants, and says so. It still reports the unchanged code's findings, and
// --fail-on-gaps fails its provisional report. --gaps-of refuses its report.
func TestNoMutants(t *testing.T) {
	t.Parallel()
	temp := t.TempDir()
	dir := filepath.Join(temp, "once")
	code, output, r, summary := gapsIn(t, dir, []string{"LISTED_OTHER=fail"}, "--package", "../../testdata/listed", "--no-mutants", "--only", "listed.go:5:36", "--fail-on-gaps")
	note := "--no-mutants: the oracles run once, and no mutant tests their coverage"
	if code != 1 || len(r.Results) != 0 || !r.Options.NoMutants || !r.Provisional || len(r.Findings) == 0 || !strings.HasPrefix(r.Findings[0].Test, "TestOther/") || !strings.Contains(output, "\ngoracle gaps: note "+note+"\n") || !strings.Contains(summary, "\n"+note+".\n") {
		t.Errorf("exit %d, %d results, findings %v: %s\n%s", code, len(r.Results), r.Findings, output, summary)
	}
	log, err := os.ReadFile(filepath.Join(dir, "test-output.log"))
	if runs := strings.Count(string(log), "\n===  ^(TestCheck|TestOther)$\n"); err != nil || runs != 1 || !strings.HasPrefix(string(log), "===  ^(TestCheck|TestOther)$\n") {
		t.Errorf("want a plain run and one instrumented run of both oracles: %v\n%s", err, log)
	}
	if code, output := cli(t, nil, "gaps", "--no-store", "--package", "../../testdata/listed", "--gaps-of", dir, "--out", filepath.Join(temp, "again")); code != 2 || !strings.Contains(output, "is a check with --no-mutants, which judged no mutant") {
		t.Errorf("--gaps-of a check with --no-mutants: exit %d: %s", code, output)
	}
}

// An audit compares the class an uncovered mutant keeps, not the outcome
// that every uncovered mutant shares. The time of stamp, which no
// fingerprint covers, decides whether the wrong answer is observed.
func TestAuditComparesUncoveredClasses(t *testing.T) {
	t.Parallel()
	dir := module(t, map[string]string{"stamp": "", "p.go": "package p\n\nfunc Check(n int) bool { return helper(n) }\n\nfunc helper(n int) bool { return n > 0 }\n", "p_test.go": `package p

import (
	"context"
	"os"
	"testing"

	"github.com/chrisprijic/goracle"
)

func TestCheck(t *testing.T) {
	goracle.Run(t, goracle.Property[int, goracle.Trace]{
		ID:        "check",
		Law:       goracle.Law{Statement: "Check returns.", Authority: "test", Limits: "Any answer."},
		Owns:      []string{"p.go#Check"},
		Histories: goracle.Enumerated[int]{Cases: []int{0}},
		Model:     func(int, goracle.Trace) goracle.Trace { return nil },
		Driver: func(_ context.Context, n int, observe goracle.Observe) error {
			st, err := os.Stat("stamp")
			observe("check", Check(n) && st.ModTime().Unix()%2 == 1)
			return err
		},
		Check: func(int, goracle.Trace, goracle.Trace) *goracle.Violation { return nil },
	})
}
`})
	env := []string{"GORACLE_GAPS_CACHE=" + filepath.Join(t.TempDir(), "cache")}
	check := func(odd int64) report {
		if err := os.Chtimes(filepath.Join(dir, "stamp"), time.Time{}, time.Unix(1_800_000_000+odd, 0)); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(t.TempDir(), "out")
		code, output := cli(t, env, "gaps", "--package", dir, "--only", "p.go:5:36", "--audit-reuse", "1", "--out", out)
		var r report
		if b, err := os.ReadFile(filepath.Join(out, "results.json")); err != nil {
			t.Fatalf("%v: exit %d: %s", err, code, output)
		} else if err := json.Unmarshal(b, &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	check(0)
	if r := check(1); !slices.Equal(r.Evidence.Audit.Differed, []differed{{"p.go:5:36", "not-observed", "not-judged"}}) || r.Results[0].Outcome != "uncovered" {
		t.Errorf("audit %+v of %+v", r.Evidence.Audit, r.Results)
	}
}

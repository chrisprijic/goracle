package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDeterministicWork(t *testing.T) {
	for _, bound := range []string{"", "1"} {
		t.Setenv("METER_BOUND", bound)
		dir := filepath.Join(t.TempDir(), "out")
		var output strings.Builder
		if code := runGaps([]string{"--no-store", "--package", "../../testdata/meter", "--source", "meter.go", "--out", dir}, &output, &output); code != 0 {
			t.Fatalf("%d: %s", code, output.String())
		}
		b, err := os.ReadFile(filepath.Join(dir, "results.json"))
		if err != nil {
			t.Fatal(err)
		}
		var r report
		if err := json.Unmarshal(b, &r); err != nil {
			t.Fatal(err)
		}
		var shortcut, spin, branch bool
		for _, v := range r.Results {
			switch {
			case v.Original == "==":
				shortcut = v.Class == "extra-work" && v.Work != nil && v.Work.After > v.Work.Before
				if bound != "" {
					shortcut = v.Outcome == "killed" && v.Law == "work bound"
				}
			case v.Original == "--":
				spin = v.Outcome == "killed" && v.Law == "bounded work"
			case v.Operator == "if-true":
				branch = v.Class == "branch-never-taken" && v.Wanted == "false"
			}
		}
		if !shortcut || !spin || !branch {
			t.Fatalf("bound=%q shortcut=%v spin=%v branch=%v\n%s", bound, shortcut, spin, branch, output.String())
		}
	}
}

// A test that fails outside its units judges nothing, so the work of its
// spin is charged to no budget, and the mutant that spins in it waits for
// it (classify.mjs lines 346 to 371 and 628 to 641).
func TestLeftOutWork(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "out")
	if code, output := cli(t, nil, "gaps", "--no-store", "--package", "../../testdata/cut", "--source", "cut.go", "--out", dir); code != 0 {
		t.Fatalf("%d: %s", code, output)
	}
	b, err := os.ReadFile(filepath.Join(dir, "results.json"))
	if err != nil {
		t.Fatal(err)
	}
	var r report
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	for _, v := range r.Results {
		if v.Replacement == ">=" && (v.Outcome != "blocked" || !slices.Contains(v.BlockedBy, "TestOutside/outside/case")) {
			t.Errorf("%+v", v)
		}
	}
}

// A test whose observations vary from run to run is left out as
// nondeterministic, and the tests beside it still judge. A difference that
// instrumentation makes on every run still refuses the check.
func TestFlakyBaseline(t *testing.T) {
	t.Parallel()
	cache := "GORACLE_GAPS_CACHE=" + filepath.Join(t.TempDir(), "cache")
	var output string
	check := func(env ...string) report {
		t.Helper()
		dir := filepath.Join(t.TempDir(), "out")
		var code int
		if code, output = cli(t, append(env, cache), "gaps", "--package", "../../testdata/flaky", "--source", "flaky.go", "--out", dir, "--fail-on-gaps"); code != 0 {
			t.Fatalf("%d: %s", code, output)
		}
		b, err := os.ReadFile(filepath.Join(dir, "results.json"))
		if err != nil {
			t.Fatal(err)
		}
		var r report
		if err := json.Unmarshal(b, &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := check()
	// It is named, but blocks nothing and keeps the store on.
	if r.Excluded["TestFlaky/flaky/0"] != "nondeterministic" || r.Excluded["TestAllowed/allowed/0"] != "" || r.Provisional {
		t.Errorf("excluded %v, provisional %t", r.Excluded, r.Provisional)
	}
	if again := check(); again.Evidence.Reused == 0 {
		t.Errorf("nothing reused: %s", output)
	}
	// Its work still sets the work limit and the budget of its file.
	if more := check("SHLVL=1000"); more.Evidence.Reused != 0 {
		t.Errorf("reused with a larger work limit: %s", output)
	}
	killed := 0
	for _, v := range r.Results {
		if v.Outcome == "killed" && !strings.HasPrefix(v.Test, "TestAllowed/") {
			t.Errorf("%s killed by %s", v.ID, v.Test)
		}
		if v.Outcome == "killed" {
			killed++
		}
	}
	if killed == 0 {
		t.Errorf("TestAllowed killed nothing: %s", output)
	}
	// A test that fails is listed as failing under its file, whatever it
	// observed, even when it registered no unit and when only the plain run,
	// which comes first, failed.
	for fail, want := range map[string]string{"before": "1 of 4", "law": "2 of 6", "outside": "3 of 6", "first": "2 of 6"} {
		code, output := cli(t, []string{"FLAKY_FAIL=" + fail, "FLAKY_FIRST=" + filepath.Join(t.TempDir(), "first")}, "gaps", "--no-store", "--package", "../../testdata/flaky", "--source", "flaky.go", "--out", filepath.Join(t.TempDir(), "out"), "--fail-on-gaps")
		if code != 1 || !strings.Contains(output, "baseline fail testdata/flaky/flaky_test.go: "+want+" tests failed") {
			t.Errorf("%s: %d: %s", fail, code, output)
		}
	}
	for _, fail := range []string{"teardown", "panic"} {
		if code, output := cli(t, []string{"FLAKY_FAIL=" + fail, "FLAKY_FIRST=" + filepath.Join(t.TempDir(), "first")}, "gaps", "--no-store", "--package", "../../testdata/flaky", "--source", "flaky.go", "--out", filepath.Join(t.TempDir(), "out"), "--fail-on-gaps"); code != 2 || !strings.Contains(output, "incomplete baseline (crashed)") {
			t.Errorf("%s: %d: %s", fail, code, output)
		}
	}
	if code, output := cli(t, []string{"FLAKY_LINE=1"}, "gaps", "--no-store", "--package", "../../testdata/flaky", "--source", "flaky.go", "--out", filepath.Join(t.TempDir(), "out")); code != 2 || !strings.Contains(output, "instrumentation changed the baseline for TestFlaky/flaky/0") {
		t.Errorf("%d: %s", code, output)
	}
}

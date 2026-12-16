package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// selection runs selectMutations with args and returns the selected IDs and
// the stream it wrote.
func selection(t *testing.T, args []string, all []mutation) (string, string) {
	t.Helper()
	o, err := parse(args, os.Stderr)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	r := &runner{options: o, output: &out, ctx: t.Context()}
	ms, err := r.selectMutations(all)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range ms {
		ids = append(ids, m.ID)
	}
	return strings.Join(ids, " "), out.String()
}

func TestSelectByName(t *testing.T) {
	all := []mutation{{ID: "a"}, {ID: "b"}, {ID: "c", Key: "file#c,d"}, {ID: "d"}}
	got, _ := selection(t, []string{"--source", "mutate.go", "--only", "a,b", "--only", "file#c,d"}, all)
	if got != "a b c" {
		t.Fatal(got)
	}
	// A name that is no mutant of this run is noted, and the run goes on
	// (check.mjs:2979-2998).
	got, stream := selection(t, []string{"--source", "mutate.go", "--only", "a,gone,a,gone"}, all)
	if got != "a" || stream != "goracle gaps: note 1 of the selected names are no mutant of this run, so it does not judge them: gone\n" {
		t.Fatalf("%s\n%s", got, stream)
	}
}

// The sample keeps each source's operator mutants that upstream's fixed
// shuffle keeps (report.mjs:89-100), whatever --seed is, and every authored
// mutant.
func TestSample(t *testing.T) {
	var all []mutation
	for file, n := range map[string]int{"check.go": 10, "gaps.go": 4} {
		for i := range n {
			all = append(all, mutation{ID: fmt.Sprint(file, i), File: file, Line: i + 1})
		}
	}
	all = append(all, mutation{ID: "authored:x", File: "check.go", Operator: "authored"})
	for _, seed := range []string{"1", "2"} {
		got, _ := selection(t, []string{"--source", "check.go,gaps.go", "--sample", "3", "--seed", seed}, all)
		if got != "authored:x check.go0 check.go1 check.go5 gaps.go1 gaps.go2 gaps.go3" {
			t.Fatalf("seed %s: %s", seed, got)
		}
	}
}

// --diff-base keeps the mutants on lines the diff changes, every mutant of a
// file git does not track, and an authored mutant that does not apply
// (check.mjs:2934-3023, 3920-3960).
func TestDiffBase(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.org"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	// A near hunk joined across unchanged lines would select line 4.
	git("config", "diff.interHunkContext", "10")
	write("a.go", "package a\n1\n2\n3\n4\n5\n6\n")
	git("add", "a.go")
	git("commit", "-q", "-m", "a")
	write("a.go", "package a\n1\nchanged\n3\n4\n5\nchanged\n")
	write("b.go", "package a\n")
	all := []mutation{
		{ID: "a2", File: "a.go", Line: 2},
		{ID: "a3", File: "a.go", Line: 3},
		{ID: "a5", File: "a.go", Line: 5},
		{ID: "a6", File: "a.go", Line: 6, EndLine: 7},
		{ID: "b1", File: "b.go", Line: 1},
		{ID: "authored:stale", File: "a.go", Operator: "authored"},
	}
	got, stream := selection(t, []string{"--package", dir, "--source", "a.go,b.go", "--diff-base", "HEAD"}, all)
	if got != "authored:stale a3 a6 b1" || stream != "goracle gaps: note --diff-base HEAD: 3 of 6 mutants are on changed lines; the others are not judged in this run\n" {
		t.Fatalf("%s\n%s", got, stream)
	}
}

// A run that names its mutants runs only their owner tests in the baseline
// (check.mjs:3024-3045).
func TestOnlyNarrowsBaseline(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "out")
	var output bytes.Buffer
	if code := runGaps([]string{"--no-store", "--package", "../../testdata/meter", "--source", "meter.go", "--only", "meter.go:16:8", "--out", dir}, &output, &output); code != 0 {
		t.Fatalf("exit %d\n%s", code, output.String())
	}
	b, err := os.ReadFile(filepath.Join(dir, "results.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rep report
	if err := json.Unmarshal(b, &rep); err != nil {
		t.Fatal(err)
	}
	if len(rep.Results) != 1 || rep.Results[0].Outcome != "killed" || len(rep.Baseline) == 0 {
		t.Fatalf("%+v\n%s", rep.Results, output.String())
	}
	for _, rec := range rep.Baseline {
		if !strings.HasPrefix(rec.Test, "TestProgress/") {
			t.Fatalf("%s ran\n%s", rec.Test, output.String())
		}
	}
}

// Every declaration is checked before any mutant is selected, and so is
// every entry a test registers, and a run in which no test owns a
// declaration of a selected source is refused, as upstream's analysis
// refuses both (analysis.mjs lines 282 to 371).
func TestDeclarationsRefuse(t *testing.T) {
	property := func(owns string) string {
		return `package owners

import (
	"context"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

var _ = strings.Fields

func TestAllowed(t *testing.T) {
	goracle.Run(t, goracle.Property[int, goracle.Trace]{
		ID:        "allowed",
		Law:       goracle.Law{Statement: "Only a positive number is allowed.", Authority: "owners fixture", Limits: "Zero only."},
		Owns:      ` + owns + `,
		Histories: goracle.Enumerated[int]{Cases: []int{0}},
		Label:     func(int) string { return "zero" },
		Model:     func(n int, _ goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "allowed", Value: n > 0}} },
		Driver: func(_ context.Context, n int, observe goracle.Observe) error {
			observe("allowed", Allowed(n))
			return nil
		},
		Check: goracle.Exact[int],
	})
}
`
	}
	// TestBad declares an entry that names nothing, and owns no mutant
	// that --only names.
	bad := "package owners\n\nimport \"testing\"\n\nfunc TestBad(t *testing.T) { _ = struct{ Owns []string }{Owns: []string{\"owners.go#Bad\"}} }\n"
	// An entry changed before registration names nothing.
	changed := "package owners\n\nvar owns = []string{\"owners.go#Allowed\"}\n\nfunc init() { owns[0] = \"owners.go#Bad\" }\n"
	// A declared function with no site owns a source whose other function
	// has one, so the check runs.
	bare := "package owners\n\nfunc Allowed(n int) (ok bool) { return }\n"
	for _, tc := range []struct{ owns, bad, allowed, source, want string }{
		{`[]string{"owners.go#Allowed"}`, "", "", "other.go", "no test owns any selected source"},
		{`[]string{"owners.go#Allowed"}`, bad, "", "owners.go", `TestBad: owns entry "owners.go#Bad": owners.go declares no function`},
		{`strings.Fields("owners.go#Allowed")`, "", "", "owners.go", "calls a function outside the package's test files"},
		{"owns", changed, "", "owners.go", `TestAllowed/allowed/determinism: owns entry "owners.go#Bad": owners.go declares no function`},
		{`[]string{"owners.go#Allowed"}`, "", bare, "owners.go,other.go", ""},
	} {
		dir := module(t, map[string]string{
			"owners.go":      cmp.Or(tc.allowed, "package owners\n\nfunc Allowed(n int) bool { return n > 0 }\n"),
			"other.go":       "package owners\n\nfunc Other(n int) bool { return n > 0 }\n",
			"owners_test.go": property(tc.owns),
			"bad_test.go":    cmp.Or(tc.bad, "package owners\n"),
		})
		var output bytes.Buffer
		code := runGaps([]string{"--no-store", "--package", dir, "--source", tc.source, "--only", "owners.go:3:37", "--out", filepath.Join(dir, "out")}, &output, &output)
		want := 0
		if tc.want != "" {
			want = 2
		}
		if code != want || strings.Contains(output.String(), "\nrefused: ") != (want == 2) || !strings.Contains(output.String(), tc.want) {
			t.Errorf("%s: exit %d\n%s", tc.owns, code, output.String())
		}
	}
}

// A run whose named mutants no test owns runs no test, and a run of the
// gaps of a check that found none is a partial run that judges nothing.
func TestEmptySelectionRunsNothing(t *testing.T) {
	dir := module(t, map[string]string{
		"owners.go": "package owners\n\nfunc Allowed(n int) bool { return n > 0 }\n\nfunc Unowned(n int) bool { return n > 1 }\n",
		"owners_test.go": `package owners

import (
	"context"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

func TestAllowed(t *testing.T) {
	goracle.Run(t, goracle.Property[int, goracle.Trace]{
		ID:        "allowed",
		Law:       goracle.Law{Statement: "Only a positive number is allowed.", Authority: "owners fixture", Limits: "Zero only."},
		Owns:      []string{"owners.go#Allowed"},
		Histories: goracle.Enumerated[int]{Cases: []int{0}},
		Label:     func(int) string { return "zero" },
		Model:     func(n int, _ goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "allowed", Value: n > 0}} },
		Driver: func(_ context.Context, n int, observe goracle.Observe) error {
			observe("allowed", Allowed(n))
			return nil
		},
		Check: goracle.Exact[int],
	})
}

// TestHangs would refuse any baseline it ran in.
func TestHangs(t *testing.T) { time.Sleep(time.Hour) }
`,
	})
	gaps := func(name string, flags ...string) report {
		t.Helper()
		var output bytes.Buffer
		if code := runGaps(append([]string{"--no-store", "--package", dir, "--source", "owners.go", "--test-timeout", "5000", "--out", filepath.Join(dir, name)}, flags...), &output, &output); code != 0 {
			t.Fatalf("%s: exit %d\n%s", name, code, output.String())
		}
		b, err := os.ReadFile(filepath.Join(dir, name, "results.json"))
		if err != nil {
			t.Fatal(err)
		}
		var rep report
		if err := json.Unmarshal(b, &rep); err != nil {
			t.Fatal(err)
		}
		return rep
	}
	if rep := gaps("gone", "--only", "gone"); len(rep.Results) != 0 || len(rep.Baseline) != 0 {
		t.Errorf("an unknown name: %+v", rep)
	}
	if rep := gaps("unowned", "--only", "owners.go:5:37"); len(rep.Results) != 1 || rep.Results[0].Outcome != "unowned" || len(rep.Baseline) != 0 {
		t.Errorf("an unowned mutant: %+v", rep)
	}
	if rep := gaps("none", "--gaps-of", filepath.Join(dir, "gone")); len(rep.Results) != 0 || rep.Options.Only == nil || !strings.Contains(rep.Run.Inputs, "a partial run") {
		t.Errorf("the gaps of a check with none: %+v", rep)
	}
}

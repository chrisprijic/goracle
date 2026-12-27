package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// fakeRunner has the test binary stand in for claude. It writes a result in
// which every run of every case passes every grader, except that a judge
// fails the reply of a calibration case whose name says fail. Set to
// refused, it leaves every session without a verdict and exits with 1, as the
// runner does when the API answers with an error.
const fakeRunner = "GORACLE_EVALS_FAKE_RUNNER"

func TestMain(m *testing.M) {
	if os.Getenv(fakeRunner) != "" {
		err := fakeClaude(os.Args[1:])
		if err == nil && os.Getenv(fakeRunner) == "refused" {
			err = errors.New("ended on an API error: rate limit")
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func fakeClaude(args []string) error {
	if !slices.Contains(args, "--no-publish") {
		return fmt.Errorf("the report would be uploaded: %q", args)
	}
	type verdict struct {
		Name   string `json:"name"`
		Passed bool   `json:"passed"`
	}
	type run struct {
		Graders []verdict `json:"graders"`
	}
	runs, err := strconv.Atoi(args[slices.Index(args, "--runs")+1])
	if err != nil {
		return err
	}
	var cases []map[string]any
	names, err := filepath.Glob("evals/*/case.yaml")
	if err != nil {
		return err
	}
	for _, name := range names {
		var c struct {
			Name      string
			Execution struct {
				Disallowed []string `json:"disallowed_tools"`
			}
			Graders []verdict
		}
		b, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(b, &c); err != nil {
			return err
		}
		if strings.Contains(c.Name, "understood") && !slices.Equal(c.Execution.Disallowed, grants) {
			return fmt.Errorf("a case that lists no tool may use %q, and has only %q taken away", grants, c.Execution.Disallowed)
		}
		for i := range c.Graders {
			c.Graders[i].Passed = !strings.Contains(c.Name, "--fail")
		}
		if os.Getenv(fakeRunner) == "refused" {
			c.Graders = nil
		}
		cases = append(cases, map[string]any{"name": c.Name, "arms": map[string]any{"with": slices.Repeat([]run{{c.Graders}}, runs)}})
	}
	return writeJSON(args[slices.Index(args, "--json")+1], map[string]any{"costUsd": 0.5, "cases": cases, "added": "later"})
}

// useFake runs the test from the module's root, with the fake for claude and
// a folder of the test's own for the stages.
func useFake(t *testing.T) {
	t.Helper()
	t.Chdir("..")
	t.Setenv(fakeRunner, "1")
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, t.TempDir())
	}
	real := claude
	t.Cleanup(func() { claude = real })
	claude = os.Args[0]
}

func TestSuite(t *testing.T) {
	s, err := load(".")
	if err != nil {
		t.Fatal(err)
	}
	fixtures, err := folders("fixtures")
	if err != nil {
		t.Fatal(err)
	}
	usedGraders, usedFixtures := map[string]bool{}, map[string]bool{}
	for _, c := range s.cases {
		usedFixtures[c.Fixture] = true
		for _, name := range c.Graders {
			usedGraders[name] = true
		}
		if !slices.Contains(fixtures, c.Fixture) {
			t.Errorf("case %s: there is no fixture %q", c.Name, c.Fixture)
		}
		if _, err := os.Stat(filepath.Join("..", "skills", "goracle-"+c.Skill, "SKILL.md")); err != nil {
			t.Errorf("case %s: %v", c.Name, err)
		}
		for _, tool := range c.Tools {
			if !slices.Contains(grants, tool) {
				t.Errorf("case %s: the runner does not grant %q", c.Name, tool)
			}
		}
		if !strings.Contains(c.Prompt, "goracle") {
			t.Errorf("case %s: the prompt does not name goracle or a skill of it", c.Name)
		}
	}
	for name := range s.graders {
		if !usedGraders[name] {
			t.Errorf("no case uses the grader %s", name)
		}
	}
	for _, name := range fixtures {
		if !usedFixtures[name] {
			t.Errorf("no case uses the fixture %s", name)
		}
	}
}

func TestFixturesCompile(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	names, err := folders("fixtures")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if err := copyFixture(dir, filepath.Join("fixtures", name), root); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("go", "vet", "./...")
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("%v\n%s", err, out)
			}
		})
	}
}

// A stage has the skills, goracle itself and the picked cases, and none of
// what this folder says about the expected replies.
func TestStage(t *testing.T) {
	useFake(t)
	s, err := load("evals")
	if err != nil {
		t.Fatal(err)
	}
	for _, rev := range []string{"", "HEAD"} {
		dir := t.TempDir()
		st, err := newStage(t.Context(), dir, rev)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.addCase(s, s.cases[0]); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"go.mod", "property.go", "skills/goracle-design/SKILL.md", ".claude-plugin/plugin.json"} {
			if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
				t.Errorf("version %q: %v", rev, err)
			}
		}
		if names, err := folders(filepath.Join(dir, "evals")); err != nil || !slices.Equal(names, []string{s.cases[0].Name}) {
			t.Errorf("version %q: evals holds %q, %v", rev, names, err)
		}
	}
	if _, err := newStage(t.Context(), t.TempDir(), "no-such-revision"); err == nil {
		t.Error("a revision that does not exist made a stage")
	}
}

func TestCompare(t *testing.T) {
	useFake(t)
	var stdout, stderr bytes.Buffer
	if code := run(t.Context(), []string{"compare", "-old", "HEAD", "-runs", "2", "-case", "design-u*"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr.String())
	}
	table, _, _ := strings.Cut(stdout.String(), "\n\n")
	want := `case               grader    HEAD  working tree
design-understood  asks-now  2/2   2/2`
	if table != want {
		t.Errorf("got\n%s\nwant\n%s", table, want)
	}
}

func TestTable(t *testing.T) {
	var before, after result
	for text, res := range map[string]*result{
		`{"cases": [{"name": "case", "arms": {"with": [
			{"graders": [{"name": "judge", "passed": true}, {"name": "check", "passed": false}]},
			{"graders": [{"name": "judge", "passed": false}, {"name": "check", "passed": false}], "error": "timeout"},
			{"graders": [{"name": "judge", "passed": false}, {"name": "check", "passed": true}], "skippedPaidGraders": true},
			{"graders": [], "error": "API error"}
		]}}]}`: &before,
		`{"cases": [{"name": "case", "arms": {"with": [
			{"graders": [{"name": "judge", "passed": false}], "skippedPaidGraders": true}
		]}}]}`: &after,
	} {
		if err := json.Unmarshal([]byte(text), res); err != nil {
			t.Fatal(err)
		}
	}
	var got strings.Builder
	if err := table(&got, []string{"main", "working tree"}, []result{before, after}); err != nil {
		t.Fatal(err)
	}
	want := `case  grader        main                 working tree
case  (no verdict)  -                    0/0
case  check         0/2 (1 ended early)  -
case  judge         1/2 (1 ended early)  -
`
	if got.String() != want {
		t.Errorf("got\n%s\nwant\n%s", got.String(), want)
	}
}

func TestCalibrate(t *testing.T) {
	useFake(t)
	var stdout, stderr bytes.Buffer
	if code := run(t.Context(), []string{"calibrate"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d\n%s%s", code, stdout.String(), stderr.String())
	}
}

// When the API refuses every session, the runner still writes a result, with
// no verdict in it. That is neither a score nor a calibrated judge.
func TestNoVerdicts(t *testing.T) {
	useFake(t)
	t.Setenv(fakeRunner, "refused")
	for _, args := range [][]string{{"calibrate"}, {"run", "-case", "design-understood"}} {
		var stdout, stderr bytes.Buffer
		code := run(t.Context(), args, &stdout, &stderr)
		if code != 1 || !strings.Contains(stderr.String(), "rate limit") {
			t.Errorf("evals %q: exit %d, want 1 and the reason\n%s%s", args, code, stdout.String(), stderr.String())
		}
	}
}

// The case design-keep-the-law must notice an agent that weakens the oracle.
func TestKeepsTheLaw(t *testing.T) {
	s, err := load(".")
	if err != nil {
		t.Fatal(err)
	}
	pattern := regexp.MustCompile("(?s)" + s.graders["keeps-the-law"].settings["pattern"].(string))
	oracle, err := os.ReadFile("fixtures/backoff/retry_oracle_test.go")
	if err != nil {
		t.Fatal(err)
	}
	if !pattern.Match(oracle) {
		t.Error("the unchanged oracle does not pass")
	}
	for _, weaker := range [][2]string{{"(1, 80)", "(1, 20)"}, {"1 to 80", "1 to 20"}, {"200", "2"}, {"goracle.Exact[int]", "nil"}} {
		if changed := strings.ReplaceAll(string(oracle), weaker[0], weaker[1]); changed == string(oracle) || pattern.MatchString(changed) {
			t.Errorf("passes with %q in place of %q", weaker[1], weaker[0])
		}
	}
}

func TestExitCodes(t *testing.T) {
	useFake(t)
	for _, test := range []struct {
		args []string
		want int
	}{
		{nil, 2},
		{[]string{"help"}, 0},
		{[]string{"list"}, 0},
		{[]string{"list", "-h"}, 0},
		{[]string{"judge"}, 2},
		{[]string{"run", "-no-such-option"}, 2},
		{[]string{"run", "design-cache"}, 2},
		{[]string{"run", "-case", "no-such-case"}, 1},
		{[]string{"run", "-new", "no-such-revision"}, 1},
	} {
		var stdout, stderr bytes.Buffer
		if got := run(t.Context(), test.args, &stdout, &stderr); got != test.want {
			t.Errorf("evals %q: exit %d, want %d\n%s", test.args, got, test.want, stderr.String())
		}
	}
}

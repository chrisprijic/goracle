package oraclelint

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Each rule has a fixture directory under testdata/src named after it. Its
// want.txt lists, one per line, the reports of that rule under the strict
// config: file:line:col id, then the backticked arguments of the message. The
// directory also holds the forms the rule must accept, which want.txt
// leaves out. testdata/src/clean must draw no report from any rule.

var backticked = regexp.MustCompile("`[^`]*`")

func position(d Diagnostic) string {
	return fmt.Sprintf("%s:%d:%d", filepath.ToSlash(d.File), d.Line, d.Column)
}

// render formats a diagnostic the way want.txt lists it. A backticked span
// that the message template spells out itself is not an argument.
func render(d Diagnostic) string {
	template := ""
	for _, r := range rules {
		if "oracle/"+r.name == d.Rule {
			template = r.messages[d.ID]
		}
	}
	fields := []string{position(d), d.ID}
	for _, span := range backticked.FindAllString(d.Message, -1) {
		if !strings.Contains(template, span) {
			fields = append(fields, span)
		}
	}
	return strings.Join(fields, " ")
}

func lint(t *testing.T, opts Options, patterns ...string) []Diagnostic {
	t.Helper()
	got, err := Lint(opts, patterns...)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func readWant(t *testing.T, dir string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "want.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, line := range strings.Split(string(data), "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			lines = append(lines, line)
		}
	}
	return lines
}

func compare(t *testing.T, got, want []string) {
	t.Helper()
	for _, line := range got {
		if !slices.Contains(want, line) {
			t.Errorf("unexpected report: %s", line)
		}
	}
	for _, line := range want {
		if !slices.Contains(got, line) {
			t.Errorf("missing report: %s", line)
		}
	}
}

func TestRuleFixtures(t *testing.T) {
	for _, r := range rules {
		t.Run(r.name, func(t *testing.T) {
			dir := filepath.Join("testdata", "src", r.name)
			var got []string
			ids := map[string]bool{}
			for _, d := range lint(t, Options{Dir: dir}, ".") {
				if d.Rule == "oracle/"+r.name {
					got = append(got, render(d))
					ids[d.ID] = true
				}
			}
			compare(t, got, readWant(t, dir))
			for id := range r.messages {
				if !ids[id] {
					t.Errorf("no fixture reports message %q", id)
				}
			}
		})
	}
}

func TestCleanFixture(t *testing.T) {
	for _, d := range lint(t, Options{Dir: filepath.Join("testdata", "src", "clean")}) {
		t.Errorf("unexpected report: %s", d)
	}
}

// The configs differ in which file roles they read and which rules they
// run. The no-oracle-disable fixture silences checks in production code,
// in an oracle file, and in a plain test file.
func TestConfigs(t *testing.T) {
	dir := filepath.Join("testdata", "src", "no-oracle-disable")
	oracle := []string{"quota_oracle_test.go:6:1"}
	production := []string{"quota.go:7:10", "quota.go:9:10", "quota.go:10:10", "quota.go:11:10", "quota.go:12:10", "quota.go:15:2", "quota.go:19:2"}
	tests := map[string][]string{
		"recommended": oracle,
		"production":  production,
		"strict":      slices.Concat(production, []string{"plain_test.go:3:17"}, oracle),
	}
	for config, want := range tests {
		t.Run(config, func(t *testing.T) {
			var got []string
			for _, d := range lint(t, Options{Config: config, Dir: dir}, ".") {
				if d.Rule != "oracle/no-oracle-disable" {
					t.Errorf("%s runs %s: %s", config, d.Rule, d)
					continue
				}
				got = append(got, position(d))
			}
			compare(t, got, want)
		})
	}
}

func TestConfigRules(t *testing.T) {
	counts := map[string]int{"recommended": 8, "production": 2, "strict": len(rules)}
	for config, n := range counts {
		names, err := Rules(config)
		if err != nil || len(names) != n {
			t.Errorf("Rules(%q) = %v, %v; want %d rules", config, names, err, n)
		}
	}
	if _, err := Rules("all"); err == nil {
		t.Error("Rules(\"all\") succeeded")
	}
	if _, err := Lint(Options{Config: "all"}); err == nil {
		t.Error("Lint with config \"all\" succeeded")
	}
	if !slices.Equal(Configs(), []string{"production", "recommended", "strict"}) {
		t.Errorf("Configs() = %v", Configs())
	}
	for _, c := range configs {
		for _, name := range c.rules {
			if !slices.ContainsFunc(rules, func(r *rule) bool { return r.name == name }) {
				t.Errorf("config names unknown rule %q", name)
			}
		}
	}
}

// goracle.Configure can rename the replay variables. The prefix decides
// which names a test may read and which ones code must not set.
func TestEnvPrefix(t *testing.T) {
	ids := func(dir, prefix string) []string {
		var out []string
		for _, d := range lint(t, Options{Dir: filepath.Join("testdata", "src", dir), EnvPrefix: prefix}, ".") {
			if d.ID == "replayVariable" || d.ID == "sharedWrite" {
				out = append(out, render(d))
			}
		}
		return out
	}
	// QUOTA_UNIT becomes shared; GORACLE_SEED and GORACLE_PATH become private.
	compare(t, ids("no-disabled", "QUOTA"), []string{
		"quota_oracle_test.go:97:6 replayVariable `MY_SEED`",
		"quota_oracle_test.go:98:9 replayVariable `GORACLE_RUNS`",
		"quota_oracle_test.go:99:6 replayVariable `GORACLE_SEED`",
		"quota_oracle_test.go:100:6 replayVariable `GORACLE_PATH`",
	})
	// GORACLE_REPLAY keeps its name under any prefix.
	compare(t, ids("replayable-seed", "QUOTA"), []string{
		"quota_oracle_test.go:51:2 sharedWrite `os.Unsetenv`",
	})
}

// A file pattern limits reports to that file while its package is still
// read, so cross-file helpers keep resolving.
func TestFilePattern(t *testing.T) {
	dir := filepath.Join("testdata", "src", "no-disabled")
	all := lint(t, Options{Dir: dir}, ".")
	one := lint(t, Options{Dir: dir}, "quota_oracle_test.go")
	var want []Diagnostic
	for _, d := range all {
		if d.File == "quota_oracle_test.go" {
			want = append(want, d)
		}
	}
	if len(want) == 0 || !slices.Equal(one, want) {
		t.Errorf("file pattern: got %d reports, want %d", len(one), len(want))
	}
}

// ./... walks every package below Dir and reports paths relative to it.
func TestTree(t *testing.T) {
	src := filepath.Join("testdata", "src")
	tree := lint(t, Options{Dir: src}, "./...")
	var want []Diagnostic
	for _, r := range rules {
		want = append(want, lint(t, Options{Dir: src}, "./"+r.name)...)
	}
	for _, d := range tree {
		if !slices.Contains(want, d) {
			t.Errorf("tree reports outside the rule fixtures: %s", d)
		}
	}
	for _, d := range want {
		if !slices.Contains(tree, d) {
			t.Errorf("tree misses: %s", d)
		}
	}
}

func TestParseError(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bad.go"), []byte("package bad\nfunc {"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Lint(Options{Dir: dir}); err == nil {
		t.Error("Lint accepted a file that does not parse")
	}
}

// Until the runner in next replaces the root package, lint reads it as the
// framework: Run(t, p) registers p, and a test that registers nothing is
// still reported.
func TestNextRunner(t *testing.T) {
	dir := t.TempDir()
	src := `package q_test

import (
	"context"
	"testing"

	goracle "github.com/chrisprijic/goracle/next"
)

var p = goracle.Property[int, goracle.Trace]{
	ID:     "p",
	Model:  func(int, goracle.Trace) goracle.Trace { return nil },
	Driver: func(context.Context, int, goracle.Observe) error { return nil },
}

func TestP(t *testing.T) { goracle.Run(t, p) }

func TestUnit(t *testing.T) { t.Log("unit") }
`
	if err := os.WriteFile(filepath.Join(dir, "q_oracle_test.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range lint(t, Options{Dir: dir}) {
		if d.Rule == "oracle/no-unit-test" {
			got = append(got, render(d))
		}
	}
	if want := []string{"q_oracle_test.go:18:6 unitTest"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

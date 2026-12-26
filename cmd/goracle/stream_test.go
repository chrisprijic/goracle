package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

// The stream goes to stderr as the check runs, and the summary to stdout,
// each line in upstream's form (stream.mjs, report.mjs renderStdout).
func TestStreamAndSummary(t *testing.T) {
	t.Setenv("ORACLES_FIXTURE", "blind")
	out := filepath.Join(t.TempDir(), "out")
	var stdout, stderr bytes.Buffer
	if code := runGaps([]string{"--no-store", "--package", "../../testdata/threshold", "--source", "threshold.go", "--out", out}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d\n%s%s", code, stdout.String(), stderr.String())
	}
	gap := "goracle gaps: gap not-infected L3 threshold.go:3:39 ` > ` → ` >= `"
	done := "goracle gaps: done completed, 1 gap, report " + filepath.Join(out, "summary.md")
	for _, line := range []string{"goracle gaps: config none", "goracle gaps: baseline pass testdata/threshold/threshold_test.go: 2 tests", "goracle gaps: baseline all 1 oracle file pass", gap, done} {
		if !strings.Contains(stderr.String(), line+"\n") {
			t.Errorf("stderr lacks %q\n%s", line, stderr.String())
		}
	}
	var kinds []string
	for _, line := range strings.Split(strings.TrimSuffix(stdout.String(), "\n"), "\n") {
		kind, _, _ := strings.Cut(strings.TrimPrefix(line, "goracle gaps: "), " ")
		kinds = append(kinds, kind)
	}
	if got := strings.Join(kinds, " "); got != "note baseline baseline summary legend function gap note note done" || !strings.Contains(stdout.String(), "\n"+gap+"\n") || !strings.HasSuffix(stdout.String(), "\n"+done+"\n") {
		t.Errorf("stdout kinds %s\n%s", got, stdout.String())
	}
	if !strings.Contains(stdout.String(), "\ngoracle gaps: summary ") || !strings.Contains(stdout.String(), ": 4 mutants, 1 killed, 1 gaps, 2 uncovered (warnings). 1 source files, 1 oracle files, 1 ordinary test files, 0 authored mutants, seed 1 (drawn), pool threads.\n") {
		t.Errorf("summary line\n%s", stdout.String())
	}
}

// A gap line names its kind, line, id and change on one line, and the cut
// that ended a timeout (stream.mjs gapLine).
func TestGapLine(t *testing.T) {
	for _, c := range []struct {
		m    result
		want string
	}{
		{result{mutation: mutation{ID: "a.go:3:9", Line: 3, Original: "x\n+ y", Replacement: "x - y"}, Outcome: "survived", Class: "not-observed"}, "not-observed L3 a.go:3:9 ` x + y ` → ` x - y `"},
		{result{mutation: mutation{ID: "a.go:4:1:if-true", Line: 4, Original: "ok", Replacement: "true"}, Outcome: "timeout", Detail: "backstop"}, "timeout L4 a.go:4:1:if-true ` ok ` → ` true ` (cause: backstop)"},
		{result{mutation: mutation{ID: "authored:tie", Operator: "authored", Author: "team", Intent: strings.Repeat("accept zero ", 6)}, Outcome: "survived", Class: "not-judged"}, "not-judged L? authored:tie ` accept zero accept zero accept zero accept zero accept ze... ` (authored by team)"},
	} {
		if got := gapLine(c.m); got != "goracle gaps: gap "+c.want {
			t.Errorf("got  %s\nwant goracle gaps: gap %s", got, c.want)
		}
	}
}

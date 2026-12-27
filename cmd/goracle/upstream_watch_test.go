package main

import (
	"bytes"
	"encoding/json"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// watch finds the lines that upstream's finds in the same log and goes on
// from the same line, and watch and stop take and refuse the same options.
// Upstream also stops a run that --pid alone names, which here is refused.
func TestUpstreamWatch(t *testing.T) {
	node, dir := upstreamCheck(t)
	type scanCase struct {
		Text string `json:"text"`
		From int    `json:"from"`
	}
	type optionCase struct {
		Log  string `json:"log"`
		From int    `json:"from"`
	}
	var cases struct {
		Scans   []scanCase `json:"scans"`
		Cursors []string   `json:"cursors"`
		Args    [][]string `json:"args"`
	}

	const own, theirs = "goracle gaps: ", "oracle-gaps: "
	lines := []string{"", "gap", own, " " + own + "gap x", "note " + own + "done", "Goracle gaps: done"}
	for _, kind := range []string{
		"gap", "gap not-distinguished L3", "gaps", "gap\tx", "blocked", "blocked `T` fails", "blockedly", "done", "done completed, 0 gaps", "done\r", "doneness",
		"baseline", "baseline pass a_test.go: 1 test", "baseline all 2 oracle files pass", "baseline fail", "baseline fail a_test.go: 1 of 2 tests failed", "baseline failing",
		"baseline 1 of 1 oracle file failed (provisional)", "baseline 12 of 20 oracle files failed", "baseline 1 of 2 tests failed", "baseline  of 2 oracle files failed", "baseline 1 of 2 oracle files failedly",
		"progress 1 of 2", "busy", "config none", "note gap", "summary done", "error x",
	} {
		lines = append(lines, own+kind)
	}
	rng := rand.New(rand.NewPCG(1, 2))
	for range 3000 {
		var text strings.Builder
		for range rng.IntN(8) {
			text.WriteString(lines[rng.IntN(len(lines))] + []string{"\n", "\n", "\r\n"}[rng.IntN(3)])
		}
		if rng.IntN(2) == 0 {
			text.WriteString(lines[rng.IntN(len(lines))] + []string{"", "\r"}[rng.IntN(2)])
		}
		cases.Scans = append(cases.Scans, scanCase{text.String(), 1 + rng.IntN(10)})
	}
	numbers := []string{"1", "7", "9007199254740991", "9007199254740992", "99999999999999999999", "0", "-7", "+7", "07", "7.0", "7e0", "0x7", "7_0", " 7", "7 ", "", "x", "--log"}
	cases.Cursors = append([]string{"7\n", " 7\r\n", "7\n8\n", "\n"}, numbers...)
	cases.Args = [][]string{
		{}, {"x"}, {"--log"}, {"--log", "log", "x"}, {"--log", "log", "--pid"}, {"--log", "log", "--from-line"}, {"--log", "log", "--log", "a=b"}, {"--from-line", "7"},
		{"--log", "log", "--out", "x"}, {"--log", "log", "--pid=7", "--from-line=3"}, {"--from-line", "3", "--pid", "7", "--log", "log"},
	}
	for _, name := range []string{"log", "a=b", "-x", "", "--pid", "--x"} {
		cases.Args = append(cases.Args, []string{"--log", name}, []string{"--log=" + name})
	}
	for _, n := range numbers {
		cases.Args = append(cases.Args, []string{"--log", "log", "--from-line", n}, []string{"--log", "log", "--from-line=" + n})
		// The run's own process ID is 7, and another is refused later.
		if v, err := countable(n); err != nil || v == 7 {
			cases.Args = append(cases.Args, []string{"--log", "log", "--pid", n}, []string{"--log", "log", "--pid=" + n})
		}
	}

	script, err := filepath.Abs("testdata/upstream/watch.mjs")
	if err != nil {
		t.Fatal(err)
	}
	temp := t.TempDir()
	t.Chdir(temp)
	for _, name := range []string{"log", "a=b", "-x"} {
		if err := os.WriteFile(name+".pid", []byte("7\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	input, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, script, dir, temp)
	cmd.Stdin = bytes.NewReader(bytes.ReplaceAll(input, []byte(own), []byte(theirs)))
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var want struct {
		Scans []struct {
			Lines []struct {
				Line int
				Text string
			}
			Done bool
			Next int
		}
		Cursors     []int
		Watch, Stop []*optionCase
	}
	if err := json.Unmarshal(out, &want); err != nil {
		t.Fatal(err)
	}
	if len(want.Scans) != len(cases.Scans) || len(want.Cursors) != len(cases.Cursors) || len(want.Watch) != len(cases.Args) || len(want.Stop) != len(cases.Args) {
		t.Fatal("watch.mjs did not answer every case")
	}

	for i, c := range cases.Scans {
		found, next := scan([]byte(c.Text), c.From)
		var expected []logLine
		for _, l := range want.Scans[i].Lines {
			expected = append(expected, logLine{l.Line, strings.Replace(l.Text, theirs, own, 1)})
		}
		if !slices.Equal(found, expected) || next != want.Scans[i].Next || slices.ContainsFunc(found, logLine.done) != want.Scans[i].Done {
			t.Errorf("%q from %d:\n     got %v, next %d\nupstream %v, next %d", c.Text, c.From, found, next, expected, want.Scans[i].Next)
		}
	}
	for i, text := range cases.Cursors {
		if got := resume(text); got != want.Cursors[i] {
			t.Errorf("cursor %q resumes at %d, upstream's at %d", text, got, want.Cursors[i])
		}
	}
	for name, options := range map[string][]*optionCase{"watch": want.Watch, "stop": want.Stop} {
		for i, args := range cases.Args {
			expected := options[i]
			if expected != nil && expected.Log == "" {
				expected = nil // the difference above
			}
			bg, from, err := parseRun(name, args, io.Discard)
			switch {
			case (err != nil) != (expected == nil):
				t.Errorf("%s %q: %v, upstream %+v", name, args, err, expected)
			case err == nil && (filepath.Base(bg.log) != expected.Log || from != expected.From):
				t.Errorf("%s %q: log %s from %d, upstream %+v", name, args, bg.log, from, *expected)
			}
		}
	}
}

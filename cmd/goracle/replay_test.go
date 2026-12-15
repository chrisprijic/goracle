package main

import (
	"bytes"
	"strings"
	"testing"
)

// A file without replay variables reruns the tests that -run selects, as
// upstream's oracle-replay does (oracle-replay/index.mjs lines 318 to 363).
func TestReplayReruns(t *testing.T) {
	t.Setenv("ORACLES_FIXTURE", "")
	file := "../../testdata/threshold/threshold_test.go"
	for _, c := range []struct {
		pattern, last string
		code          int
	}{
		{"^TestOrdinary$", "goracle replay: passed: 1 test in " + file + "\n", 0},
		{"^TestNone$", "goracle replay: never ran: no test in " + file + " matched the pattern", 1},
	} {
		var stdout, stderr bytes.Buffer
		code := runReplay([]string{"-run", c.pattern, file}, &stdout, &stderr)
		if code != c.code || !strings.Contains(stdout.String(), c.last) {
			t.Errorf("%s: exit %d\n%s%s", c.pattern, code, stdout.String(), stderr.String())
		}
	}
}

// A replay that cannot start refuses with exit 2.
func TestReplayRefuses(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := runReplay(nil, &stdout, &stderr); code != 2 || !strings.HasPrefix(stderr.String(), "goracle replay: name an existing test file to replay\n") {
		t.Fatalf("exit %d\n%s", code, stderr.String())
	}
}

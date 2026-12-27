package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The per-test limit bounds each test, not the whole process. Six owner
// tests of 500 ms each pass a 2500 ms limit, though together they take
// 3 s, and the mutant that makes one wait 5 s is cut as a timeout, though
// the wait prints lines that look like test events. Each test has 2 s to
// spare, because a loaded machine has stretched a 500 ms test past
// 1200 ms. It runs beside no other test of the package for the same reason.
func TestPerTestLimit(t *testing.T) {
	dir := module(t, map[string]string{
		"slow.go": `package slow

import (
	"fmt"
	"time"
)

func Wait(n int) int {
	if n > 0 {
		return n
	}
	for range 50 {
		fmt.Println("=== RUN   TestWaiting")
		time.Sleep(100 * time.Millisecond)
	}
	return 0
}
`,
		"slow_test.go": `package slow

import (
	"context"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

func check(t *testing.T) {
	time.Sleep(500 * time.Millisecond)
	goracle.Run(t, goracle.Property[int, goracle.Trace]{
		ID:        t.Name(),
		Law:       goracle.Law{Statement: "Wait returns its argument.", Authority: "Wait documentation", Limits: "One only."},
		Owns:      []string{"slow.go#Wait"},
		Histories: goracle.Enumerated[int]{Cases: []int{1}},
		Label:     func(int) string { return "one" },
		Model:     func(n int, _ goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "wait", Value: n}} },
		Driver: func(_ context.Context, n int, observe goracle.Observe) error {
			observe("wait", Wait(n))
			return nil
		},
		Check: goracle.Exact[int],
	})
}

func TestA(t *testing.T) { check(t) }
func TestB(t *testing.T) { check(t) }
func TestC(t *testing.T) { check(t) }
func TestD(t *testing.T) { check(t) }
func TestE(t *testing.T) { check(t) }
func TestF(t *testing.T) { check(t) }
`,
	})
	out := filepath.Join(dir, "out")
	var output bytes.Buffer
	if code := runGaps([]string{"--package", dir, "--source", "slow.go", "--no-store", "--test-timeout", "2500", "--only", "slow.go:9:5:if-false", "--out", out}, &output, &output); code != 0 {
		t.Fatalf("exit %d\n%s", code, output.String())
	}
	b, err := os.ReadFile(filepath.Join(out, "results.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rep report
	if err := json.Unmarshal(b, &rep); err != nil {
		t.Fatal(err)
	}
	if len(rep.Results) != 1 || rep.Results[0].Outcome != "timeout" || rep.Results[0].Detail != "backstop" {
		t.Fatalf("%+v\n%s", rep.Results, output.String())
	}
	// A baseline test past the limit refuses the check, since the baseline has
	// no backstop and the tests after it never ran.
	output.Reset()
	if code := runGaps([]string{"--package", dir, "--source", "slow.go", "--no-store", "--test-timeout", "300", "--out", filepath.Join(dir, "short")}, &output, &output); code != 2 || !strings.Contains(output.String(), "\nrefused: incomplete baseline (timeout): a test ran past the per-test limit of 300ms, or the package's start past the hang limit of 1m0s, with no mutant active\n") {
		t.Fatalf("exit %d\n%s", code, output.String())
	}
}

func TestMutantLimit(t *testing.T) {
	for unmutated, want := range map[time.Duration]time.Duration{
		0:                10 * time.Second,
		2 * time.Second:  10 * time.Second,
		12 * time.Second: time.Minute,
	} {
		if got := mutantLimit(unmutated); got != want {
			t.Errorf("%s unmutated: %s, want %s", unmutated, got, want)
		}
	}
}

// A mutant that waits forever ends at the mutant limit, far inside the
// per-test limit, and the report names the test it hung in and how to time
// it. A law broken before the hang still kills. An operator mutant's runs
// share 10 seconds. The forced condition in Pause slows each of its two
// chunks, and either chunk alone ends within 10 seconds, so only the shared
// time cuts the second. The report says how far the chunks got.
func TestOutOfTime(t *testing.T) {
	t.Parallel()
	dir := module(t, map[string]string{
		"poll.go": `package poll

import "time"

func Wait(n int) int {
	for n < 1 {
		time.Sleep(time.Millisecond)
	}
	return n
}

func Pause(n int) int {
	if n > 9 {
		time.Sleep(4 * time.Second)
	}
	return n
}
`,
		"poll_test.go": `package poll

import (
	"context"
	"testing"

	"github.com/chrisprijic/goracle"
)

func TestWait(t *testing.T) {
	goracle.Run(t, goracle.Property[int, goracle.Trace]{
		ID:        "wait",
		Law:       goracle.Law{Statement: "Wait returns its argument.", Authority: "Wait documentation", Limits: "One and two."},
		Owns:      []string{"poll.go#Wait"},
		Histories: goracle.Enumerated[int]{Cases: []int{2, 1}},
		Label:     func(n int) string { return []string{"", "one", "two"}[n] },
		Model:     func(n int, _ goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "wait", Value: n}} },
		Driver: func(_ context.Context, n int, observe goracle.Observe) error {
			observe("wait", Wait(n))
			return nil
		},
		Check: goracle.Exact[int],
	})
}

func TestPause(t *testing.T) {
	goracle.Run(t, goracle.Property[int, goracle.Trace]{
		ID:        "pause",
		Law:       goracle.Law{Statement: "Pause returns its argument.", Authority: "Pause documentation", Limits: "One only."},
		Owns:      []string{"poll.go#Pause"},
		Histories: goracle.Enumerated[int]{Cases: []int{1}},
		Label:     func(int) string { return "one" },
		Model:     func(n int, _ goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "pause", Value: n}} },
		Driver: func(_ context.Context, n int, observe goracle.Observe) error {
			observe("pause", Pause(n))
			return nil
		},
		Check: goracle.Exact[int],
	})
}
`,
		"edits/edits.json": `[
 {"id":"hang","source":"poll.go","find":"n < 1","replace":"n < 2","author":"test","intent":"wait for two"},
 {"id":"late","source":"poll.go","find":"for n < 1 {","replace":"if n == 2 {\n\t\treturn 3\n\t}\n\tfor n < 2 {","author":"test","intent":"break the law, then hang"}
]`,
	})
	out := filepath.Join(dir, "out")
	var output bytes.Buffer
	if code := runGaps([]string{"--package", dir, "--source", "poll.go", "--no-store", "--mutants", filepath.Join(dir, "edits"), "--only", "authored:hang,authored:late,poll.go:13:5", "--out", out}, &output, &output); code != 0 {
		t.Fatalf("exit %d\n%s", code, output.String())
	}
	b, err := os.ReadFile(filepath.Join(out, "results.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rep report
	if err := json.Unmarshal(b, &rep); err != nil {
		t.Fatal(err)
	}
	got := map[string]result{}
	for _, m := range rep.Results {
		got[m.ID] = m
	}
	if hang := got["authored:hang"]; hang.Outcome != "timeout" || hang.Detail != "out of time" || !strings.HasSuffix(hang.Test, "one") || hang.Cut != nil {
		t.Errorf("hang: %+v", hang)
	}
	if pause := got["poll.go:13:5"]; pause.Outcome != "timeout" || pause.Detail != "out of time" || pause.Test != "TestPause/pause/determinism" || pause.Cut == nil || *pause.Cut != (cut{Ran: 1, Of: 2}) {
		t.Errorf("pause: %+v", pause)
	}
	if late := got["authored:late"]; late.Outcome != "killed" {
		t.Errorf("late: %+v", late)
	}
	summary, err := os.ReadFile(filepath.Join(out, "summary.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(summary), "Time that test with no mutant.") || !strings.Contains(string(summary), "goracle replay -run") || !strings.Contains(string(summary), "` TestPause/pause/determinism ` after 1 of 2 reaching tests.") {
		t.Errorf("summary names no test to time:\n%s", summary)
	}
}

// module writes files into a new module that requires this one, and
// returns its directory.
func module(t *testing.T, files map[string]string) string {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	files["go.mod"] = "module example.org/fixture\n\ngo 1.26.0\nrequire github.com/chrisprijic/goracle v0.0.0\nreplace github.com/chrisprijic/goracle => " + strconv.Quote(root) + "\n"
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// The per-test limit starts with the first test, so a package that takes
// longer to start than the limit still runs. The hang limit ends a package
// initializer that never returns. It runs beside no other test of the
// package, since a loaded machine has stretched its test past 2 s.
func TestLaunchLimit(t *testing.T) {
	gaps := func(start string, flags ...string) (int, string) {
		return cli(t, []string{"LAUNCH_START=" + start}, append([]string{"gaps", "--no-store", "--package", "../../testdata/launch", "--source", "launch.go", "--only", "launch.go:3:37", "--out", filepath.Join(t.TempDir(), "out")}, flags...)...)
	}
	if code, out := gaps("1500ms", "--test-timeout", "1000"); code != 0 {
		t.Errorf("a slow start: exit %d\n%s", code, out)
	}
	// The listing of the ordinary tests starts the package too.
	for _, flags := range [][]string{{"--hang-limit", "500"}, {"--hang-limit", "500", "--ordinary"}} {
		if code, out := gaps("1h", flags...); code != 2 || !strings.Contains(out, "the package's start past the hang limit of 500ms") {
			t.Errorf("a start that hangs, %v: exit %d\n%s", flags, code, out)
		}
	}
}

// A busy line names the test that started last, which a test's own
// output cannot forge.
func TestWatchNamesTheTest(t *testing.T) {
	w := &watch{limit: time.NewTimer(time.Hour), every: time.Hour}
	fmt.Fprint(w, "\x16=== RUN   TestA\n\x16--- PASS: TestA (0.00s)\n=== RUN   TestForged\n\x16=== RUN   TestB/sub\n\x16--- PASS: TestB/sub (0.00s)\n")
	if w.test != "test TestB/sub" {
		t.Fatalf("watch names %q", w.test)
	}
}

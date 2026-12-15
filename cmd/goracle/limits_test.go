package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The per-test limit bounds each test, not the whole process. Six owner
// tests of 500 ms each pass a 2500 ms limit, though together they take
// 3 s, and the mutant that makes one sleep 5 s is cut as a timeout. Each
// test has 2 s to spare, because a loaded machine has stretched a 500 ms
// test past 1200 ms.
func TestPerTestLimit(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, body := range map[string]string{
		"go.mod": "module example.org/slow\n\ngo 1.26.0\nrequire github.com/chrisprijic/goracle v0.0.0\nreplace github.com/chrisprijic/goracle => " + strconv.Quote(root) + "\n",
		"slow.go": `package slow

import "time"

func Wait(n int) int {
	if n > 0 {
		return n
	}
	time.Sleep(5 * time.Second)
	return 0
}
`,
		"slow_test.go": `package slow

import (
	"context"
	"testing"
	"time"

	goracle "github.com/chrisprijic/goracle/next"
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
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GOWORK", "off")
	if out, err := exec.Command("go", "-C", dir, "mod", "tidy").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	out := filepath.Join(dir, "out")
	var output bytes.Buffer
	if code := runGaps([]string{"--package", dir, "--source", "slow.go", "--no-store", "--test-timeout", "2500", "--only", "slow.go:6:5:if-false", "--out", out}, &output, &output); code != 0 {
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
	if code := runGaps([]string{"--package", dir, "--source", "slow.go", "--no-store", "--test-timeout", "300", "--out", filepath.Join(dir, "short")}, &output, &output); code != 2 || !strings.Contains(output.String(), "\nrefused: incomplete baseline (timeout): a test ran past the per-test limit of 300ms with no mutant active\n") {
		t.Fatalf("exit %d\n%s", code, output.String())
	}
}

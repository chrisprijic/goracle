//go:build unix

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A test that leaves a process running, which holds its output open, does
// not end the check, and the process does not outlive the run that started
// it (index.mjs lines 120 to 125: no process outlives the CLI).
func TestLeftoverProcess(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, body := range map[string]string{
		"go.mod":  "module example.org/left\n\ngo 1.26.0\nrequire github.com/chrisprijic/goracle v0.0.0\nreplace github.com/chrisprijic/goracle => " + strconv.Quote(root) + "\n",
		"left.go": "package left\n\nfunc Double(n int) int { return n + n }\n",
		"left_test.go": `package left

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"testing"

	goracle "github.com/chrisprijic/goracle/next"
)

func TestDouble(t *testing.T) {
	cmd := exec.Command("sleep", "60")
	cmd.Stdout = os.Stdout
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(os.Getenv("LEFTOVER_PIDS"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(strconv.Itoa(cmd.Process.Pid) + "\n")
	f.Close()
	goracle.Run(t, goracle.Property[int, goracle.Trace]{
		ID:        "double",
		Law:       goracle.Law{Statement: "Double doubles.", Authority: "Double documentation", Limits: "One and two."},
		Owns:      []string{"left.go#Double"},
		Histories: goracle.Enumerated[int]{Cases: []int{1, 2}},
		Label:     func(n int) string { return strconv.Itoa(n) },
		Model:     func(n int, _ goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "double", Value: 2 * n}} },
		Driver: func(_ context.Context, n int, observe goracle.Observe) error {
			observe("double", Double(n))
			return nil
		},
		Check: goracle.Exact[int],
	})
}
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
	pids := filepath.Join(dir, "pids")
	t.Setenv("LEFTOVER_PIDS", pids)
	var output bytes.Buffer
	if code := runGaps([]string{"--no-store", "--package", dir, "--source", "left.go", "--out", filepath.Join(dir, "out")}, &output, &output); code != 0 || !strings.Contains(output.String(), "goracle gaps: done completed, 0 gaps") {
		t.Fatalf("exit %d\n%s", code, output.String())
	}
	b, err := os.ReadFile(pids)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range strings.Fields(string(b)) {
		pid, _ := strconv.Atoi(field)
		deadline := time.Now().Add(10 * time.Second)
		for alive(pid) {
			if time.Now().After(deadline) {
				syscall.Kill(pid, syscall.SIGKILL)
				t.Fatalf("pid %d outlived its run", pid)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
}

//go:build unix

package main

import (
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
	t.Parallel()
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

	"github.com/chrisprijic/goracle"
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
	pids := filepath.Join(dir, "pids")
	env := []string{"GOWORK=off", "LEFTOVER_PIDS=" + pids}
	tidy := exec.Command("go", "-C", dir, "mod", "tidy")
	tidy.Env = append(os.Environ(), env...)
	if out, err := tidy.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if code, output := cli(t, env, "gaps", "--no-store", "--package", dir, "--source", "left.go", "--out", filepath.Join(dir, "out")); code != 0 || !strings.Contains(output, "goracle gaps: done completed, 0 gaps") {
		t.Fatalf("exit %d\n%s", code, output)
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

// A stop while a go command runs ends the check within the wait a test
// run has, though a child of the command holds its output open.
func TestStopDuringGo(t *testing.T) {
	t.Parallel()
	real, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := "#!/bin/sh\ncase \"$*\" in *\"$HANG\"*) : > \"$MARKER\"; sleep 30 & wait;; esac\nexec " + strconv.Quote(real) + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, args := range []string{"env -json", "list -deps -test -json", "list -e", "list -json .", "test -c"} {
		t.Run(args, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			marker := filepath.Join(dir, "marker")
			cmd := exec.Command(command(t), "gaps", "--package", "../../testdata/threshold", "--source", "threshold.go", "--out", filepath.Join(dir, "out"))
			cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "HANG="+args, "MARKER="+marker, "GORACLE_GAPS_CACHE="+filepath.Join(dir, "cache"))
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			for deadline := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
				if _, err := os.Stat(marker); err == nil {
					break
				}
				select {
				case err := <-done:
					t.Fatalf("the check ended before go %s ran: %v", args, err)
				default:
				}
				if time.Now().After(deadline) {
					cmd.Process.Kill()
					t.Fatalf("go %s never ran", args)
				}
			}
			start := time.Now()
			cmd.Process.Signal(os.Interrupt)
			<-done
			if took := time.Since(start); took > 10*time.Second {
				t.Errorf("a stop during go %s took %s", args, took)
			}
		})
	}
}

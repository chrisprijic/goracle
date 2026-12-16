//go:build unix

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A check through the daemon stops on a signal with its stop line, and the
// daemon drops the check.
func TestDaemonCheckStops(t *testing.T) {
	t.Parallel()
	temp := t.TempDir()
	env := []string{"GORACLE_GAPS_CACHE=" + filepath.Join(temp, "cache")}
	pkg := "../../testdata/meter"
	t.Cleanup(func() {
		if code, out := cli(t, env, "gaps", "--package", pkg, "--stop-daemon"); code != 0 {
			t.Errorf("stop: exit %d: %s", code, out)
		}
	})
	out := filepath.Join(temp, "out")
	cmd := exec.Command(command(t), "gaps", "--daemon", "--package", pkg, "--source", "meter.go", "--out", out)
	cmd.Env = append(os.Environ(), env...)
	var stream strings.Builder
	cmd.Stdout, cmd.Stderr = &stream, &stream
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(out, "stream.log")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the check did not start")
		}
	}
	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	cmd.Wait()
	if code := cmd.ProcessState.ExitCode(); code != 130 || !strings.HasSuffix(stream.String(), "goracle gaps: done stopped (SIGINT)\n") {
		t.Fatalf("exit %d\n%s", code, stream.String())
	}
	if _, err := os.Stat(filepath.Join(out, "run.pid")); !os.IsNotExist(err) {
		t.Fatal("the stopped run left its claim")
	}
}

// A stop that comes after a check began its ending does not end it again,
// so each stream gets one done line. A summary.md that is a FIFO holds the
// check in its ending until the test reads it.
func TestOneEnding(t *testing.T) {
	t.Parallel()
	temp := t.TempDir()
	out := filepath.Join(temp, "out")
	if err := os.Mkdir(out, 0o700); err != nil {
		t.Fatal(err)
	}
	summary := filepath.Join(out, "summary.md")
	if err := syscall.Mkfifo(summary, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(command(t), "gaps", "--no-store", "--package", "../../testdata/threshold", "--source", "threshold.go", "--only", "threshold.go:3:39", "--out", out)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if b, _ := os.ReadFile(filepath.Join(out, "results.jsonl")); len(b) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the check judged nothing")
		}
	}
	time.Sleep(time.Second)
	if err := cmd.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	// The check opens the summary once a reader opens it, so it went on
	// with its ending after the stop. A machine too busy to reach the
	// ending in time ends stopped instead.
	go os.ReadFile(summary)
	cmd.Wait()
	code := cmd.ProcessState.ExitCode()
	ending := map[int]string{0: "done completed", 130: "done stopped (SIGINT)"}[code]
	for _, s := range []string{stdout.String(), stderr.String()} {
		if ending == "" || strings.Count(s, "goracle gaps: done ") != 1 || !strings.Contains(s, ending) {
			t.Fatalf("exit %d\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
		}
	}
}

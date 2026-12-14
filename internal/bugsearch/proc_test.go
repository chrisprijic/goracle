package bugsearch

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// waitGone waits for the pid written in file to name no process. A killed
// process lingers until its new parent reaps it, so this waits for that.
func waitGone(t *testing.T, file string) {
	t.Helper()
	data, _ := os.ReadFile(file)
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatalf("no pid in %s: %q", file, data)
	}
	for deadline := time.Now().Add(10 * time.Second); alive(pid); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("pid %d outlived its group", pid)
		}
	}
}

// waitPid waits for a command to write its pid in file.
func waitPid(t *testing.T, file string) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		data, _ := os.ReadFile(file)
		if _, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no pid in %s", file)
		}
	}
}

// A command that exits while a process it started still holds its output is
// not done: the run waits for the pipes to close, as upstream waits for
// 'close' (proc.ts:171), and its limit kills that process too.
func TestRunCaptureWaitsForThePipes(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	// The limit is longer than any grace period a runner might give open
	// pipes, so only a run that waits for them reaches it.
	r, err := runCapture(t.Context(), "sh", []string{"-c", "sleep 30 & echo $! > " + pidFile}, RunOptions{Timeout: 3 * time.Second})
	if err != nil || !r.TimedOut || r.Code != -9 {
		t.Fatalf("%+v %v", r, err)
	}
	waitGone(t, pidFile)
}

// Ending the context stops the command and every process it started, and
// the run returns the context's cause. A run asked for afterwards never starts.
func TestRunCaptureStopsWithItsContext(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	stopped := errors.New("stopped")
	ctx, cancel := context.WithCancelCause(t.Context())
	_, err := runCapture(ctx, "sh", []string{"-c", "sleep 30 & echo $! > " + pidFile + "; echo started; wait"},
		RunOptions{Progress: func(string) bool { cancel(stopped); return true }})
	if !errors.Is(err, stopped) {
		t.Fatalf("got %v, want the context's cause", err)
	}
	waitGone(t, pidFile)
	marker := filepath.Join(t.TempDir(), "ran")
	if _, err := runCapture(ctx, "touch", []string{marker}, RunOptions{}); !errors.Is(err, stopped) || exists(marker) {
		t.Fatalf("a run started after its context ended: %v", err)
	}
}

// The first error ends the context of every item still running.
func TestMapPoolStopsAtTheFirstError(t *testing.T) {
	boom := errors.New("boom")
	_, err := mapPool(t.Context(), []int{0, 1}, 2, func(ctx context.Context, i int) (int, error) {
		if i == 0 {
			return 0, boom
		}
		<-ctx.Done()
		return 0, context.Cause(ctx)
	})
	if !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
}

// A Go repro that cannot be built leaves no work folder behind.
func TestReproRunnerRemovesItsWorkFolder(t *testing.T) {
	tmp := t.TempDir()
	run, err := NewReproRunner(time.Minute, "node", tmp)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := run(t.Context(), &Repo{}, filepath.Join(t.TempDir(), "B1.go"), filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("a repro ran against a missing tree")
	}
	if left, _ := filepath.Glob(filepath.Join(tmp, "go-repro-*")); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

// SIGINT stops a snapshot run: its setup command dies, its lock goes, and
// the runner exits 130 as upstream does (proc.ts:88).
func TestInterruptStopsTheRunAndCleansUp(t *testing.T) {
	f := newFixture(t)
	f.libraryHistory()
	pidFile := filepath.Join(t.TempDir(), "pid")
	f.manifest("lib", map[string]any{"cutoff": f.shas["cutoff"], "setup": []string{"echo $$ > " + pidFile + "; exec sleep 30"}})
	cmd := exec.Command(os.Args[0], "snapshot", "lib", "--bench", f.bench, "--cache", f.cache, "--keys", f.keys)
	cmd.Env = append(os.Environ(), "BUGSEARCH_MAIN=1")
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitPid(t, pidFile)
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	if code := cmd.ProcessState.ExitCode(); code != 130 || out.Len() != 0 {
		t.Fatalf("exit %d, output %q", code, out.String())
	}
	waitGone(t, pidFile)
	if lock := filepath.Join(f.cache, "locks", "lib.snapshot.lock"); exists(lock) {
		t.Fatal("the interrupted run left its lock")
	}
}

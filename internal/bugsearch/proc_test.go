package bugsearch

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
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
	proc, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(10 * time.Second); proc.Signal(syscall.Signal(0)) == nil; time.Sleep(20 * time.Millisecond) {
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

// A command is reaped when it exits, before its pipes close: a process it
// started may wait for it to be gone before it lets go of them. Upstream
// sees this command end with 'finished' (proc.ts:171).
func TestRunCaptureReapsBeforeThePipesClose(t *testing.T) {
	r, err := runCapture(t.Context(), "sh", []string{"-c", `(while kill -0 $$ 2>/dev/null; do sleep 0.05; done; echo finished) & exit 0`},
		RunOptions{Timeout: 10 * time.Second})
	if err != nil || r.TimedOut || r.Code != 0 || r.Stdout != "finished\n" {
		t.Fatalf("%+v %v", r, err)
	}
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

// The first error ends the context of every item still running, with that
// error as its cause. The items meet first, so the running one is there to
// see it, and the fake clock ends a wait that no stop ends.
func TestMapPoolStopsAtTheFirstError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		boom := errors.New("boom")
		started := make(chan struct{})
		var seen error
		_, err := mapPool(t.Context(), []int{0, 1}, 2, func(ctx context.Context, i int) (int, error) {
			if i == 0 {
				<-started
				return 0, boom
			}
			close(started)
			select {
			case <-ctx.Done():
				seen = context.Cause(ctx)
			case <-time.After(time.Hour):
			}
			return 0, nil
		})
		if !errors.Is(err, boom) || !errors.Is(seen, boom) {
			t.Fatalf("the pool returned %v and its running item saw %v, want boom for both", err, seen)
		}
	})
}

// A pool whose context has already ended starts nothing and returns its cause.
func TestMapPoolStartsNothingOnceStopped(t *testing.T) {
	stopped := errors.New("stopped")
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(stopped)
	ran := 0
	_, err := mapPool(ctx, []int{1, 2, 3}, 1, func(context.Context, int) (int, error) {
		ran++
		return 0, nil
	})
	if ran != 0 || !errors.Is(err, stopped) {
		t.Fatalf("ran %d items and returned %v", ran, err)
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

// SIGINT stops a snapshot run: its setup command dies, its lock is free,
// and the runner exits 130 as upstream does (proc.ts:88).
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
	if err := lockFree(t, f.cache); err != nil {
		t.Fatalf("the interrupted run kept its lock: %v", err)
	}
}

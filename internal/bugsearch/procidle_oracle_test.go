// This oracle owns what runCapture does around a command's activity and its
// end: the idle limit, what it signals once it has a result, and what it
// stops when the runner itself is interrupted. It owns proc.go#runCapture
// and proc.go#guardExit.
//
//	runCapture("sh", {"-c", "twelve lines 0.05 s apart"}, {Idle: 0.4 s})      // → code 0: writing keeps it alive
//	runCapture("sh", {"-c", "echo A; sleep 30"}, {Idle: 0.4 s})          // → timed out once silent, its group stopped
//	runCapture("sh", {"-c", "lines on stdout"}, {Idle: 0.4 s, Progress}) // → timed out: only accepted lines are activity
//	runCapture("sh", {"-c", "sleep 3 & exit 0"}, {Timeout: 0.2 s})       // → its group is never signalled after the result
//	SIGINT while runCapture runs "sleep 30 & wait"                      // → the group is stopped, the runner exits 130
//
// The laws. For every command run with an idle limit, runCapture kills its
// whole process group and reports a timeout once the command has written
// nothing for that long, and never while it keeps writing, on stdout or
// stderr, or with a Progress function, only lines it accepts count (idle).
// For every command, once runCapture has its result, it never signals the
// command's process group again (after end). When the runner is interrupted
// with SIGINT or SIGTERM, runCapture stops every process group it still
// runs (exit).
//
// The drivers run real sh commands on the real clock with wide margins: a
// line every 0.05 s under a 0.4 s idle limit. A background child records its
// pid, and the driver checks whether it is still alive. For exit, the driver
// runs this test binary again as the runner, waits for its child's pid, sends
// the signal, and reads the runner's exit code.
//
// Limits: real clock. Upstream also stops the groups on the runner's own
// normal exit. Go stops them only on SIGINT and SIGTERM (proc.go guardExit),
// so exit is judged for the two signals. After end is judged on a command
// that ends at once, with a background child left in its group.
package bugsearch

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

var idleChannels = []string{"stdout", "stderr", "progress", "stdout with progress", "silent after one"}

type idleSeen struct {
	Code     int
	TimedOut bool
	Left     bool
}

const idleLimit = 400 * time.Millisecond

func idleModel(ch int) goracle.Trace[idleSeen] {
	s := idleSeen{}
	if ch >= 3 {
		s = idleSeen{Code: -9, TimedOut: true}
	}
	return goracle.Trace[idleSeen]{{Checkpoint: "result", Value: s}}
}

func idleDriver(ch int, r *goracle.Recorder[idleSeen]) error {
	if ch >= 3 {
		r.Reach("a command with no activity")
	} else {
		r.Reach("a command that keeps writing past the limit")
	}
	dir, err := os.MkdirTemp("", "idle-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	pidFile := filepath.Join(dir, "pid")
	write := map[int]string{0: `echo line`, 1: `echo line >&2`, 2: `echo "P line"`, 3: `echo line`}[ch]
	script := `for i in 1 2 3 4 5 6 7 8 9 10 11 12; do ` + write + `; sleep 0.05; done`
	o := RunOptions{Idle: idleLimit}
	if ch >= 3 {
		script = `sleep 30 & echo $! > "$1"; ` + script + `; wait`
	}
	if ch == 4 {
		script = `sleep 30 & echo $! > "$1"; echo once; wait`
	}
	if ch == 2 || ch == 3 {
		o.Progress = func(line string) bool { return strings.HasPrefix(line, "P ") }
	}
	res := runCapture("sh", []string{"-c", script, "sh", pidFile}, o)
	r.Observe("result", idleSeen{Code: res.Code, TimedOut: res.TimedOut, Left: !procGone(pidFile)})
	return nil
}

var procIdle = goracle.Property[int, idleSeen]{
	ID: "bug-search.proc.idle",
	Law: goracle.Law{Name: "idle",
		Statement: "For every command run with an idle limit, runCapture kills its whole process group and reports a timeout once the command has written nothing for that long, and never while it keeps writing, on stdout or stderr, or, for a command given a Progress function, only lines it accepts, so output alone does not keep it alive.",
		Authority: "proc.go RunOptions doc (Idle bounds the time without activity; only a line Progress accepts is activity). Upstream decision (Kyle Mathews, 2026-11-24), bug-search.proc.idle.",
		Limits:    "Five commands on the real clock under a 0.4 s idle limit: four that write twelve lines 0.05 s apart (0.6 s in all), on stdout, on stderr, accepted by Progress, and on stdout with a Progress that accepts none, and one that writes once and falls silent."},
	Owns: []string{"proc.go#runCapture", "proc.go#activityWriter.Write"},
	Cases: []goracle.Case[int]{
		{Name: "stdout", History: 0, Enters: []string{"a command that keeps writing past the limit"}},
		{Name: "stderr", History: 1, Enters: []string{"a command that keeps writing past the limit"}},
		{Name: "progress", History: 2, Enters: []string{"a command that keeps writing past the limit"}},
		{Name: "stdout with progress", History: 3, Enters: []string{"a command with no activity"}},
		{Name: "silent after one", History: 4, Enters: []string{"a command with no activity"}},
	},
	Label: func(ch int) string { return idleChannels[ch] },
	Model: idleModel, Driver: idleDriver,
	States: []string{"a command that keeps writing past the limit", "a command with no activity"},
	Calibrations: []goracle.Calibration[int, idleSeen]{
		{Name: "an idle limit that acts as a total limit", Case: "stdout", Law: "idle", Corrupt: func(tr goracle.Trace[idleSeen]) goracle.Trace[idleSeen] {
			tr[0].Value = idleSeen{Code: -9, TimedOut: true}
			return tr
		}},
		{Name: "a silent command left running", Case: "silent after one", Law: "idle", Corrupt: func(tr goracle.Trace[idleSeen]) goracle.Trace[idleSeen] {
			tr[0].Value.Left = true
			return tr
		}},
	},
}

type endSeen struct {
	Code     int
	TimedOut bool
	Alive    bool // the group's background child, two limits after the result
}

func endDriver(_ int, r *goracle.Recorder[endSeen]) error {
	r.Reach("a command that ends at once under a limit")
	dir, err := os.MkdirTemp("", "after-end-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	pidFile := filepath.Join(dir, "pid")
	res := runCapture("sh", []string{"-c", `sleep 3 >/dev/null 2>&1 & echo $! > "$1"; exit 0`, "sh", pidFile}, RunOptions{Timeout: 200 * time.Millisecond, Idle: 100 * time.Millisecond})
	time.Sleep(400 * time.Millisecond)
	data, _ := os.ReadFile(pidFile)
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	alive := pid > 0 && syscall.Kill(pid, 0) == nil
	if pid > 0 {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
	r.Observe("result", endSeen{Code: res.Code, TimedOut: res.TimedOut, Alive: alive})
	return nil
}

var procAfterEnd = goracle.Property[int, endSeen]{
	ID: "bug-search.proc.after-end",
	Law: goracle.Law{Name: "after end",
		Statement: "For every command, once runCapture has its result (the command ended, or a limit stopped it), it never signals the command's process group again.",
		Authority: "proc.go header (a limit stops the child by the group of the pid recorded). Upstream decision (Kyle Mathews, 2026-11-24), bug-search.proc.after-end.",
		Limits:    "One command that ends at once with a background child in its group, under a 200 ms time limit and a 100 ms idle limit. The check waits two limits after the result. A command stopped at its limit leaves no group to watch, so it is not judged here."},
	Owns:   []string{"proc.go#runCapture"},
	Cases:  []goracle.Case[int]{{Name: "ends at once", History: 0, Enters: []string{"a command that ends at once under a limit"}}},
	States: []string{"a command that ends at once under a limit"},
	Model: func(int) goracle.Trace[endSeen] {
		return goracle.Trace[endSeen]{{Checkpoint: "result", Value: endSeen{Alive: true}}}
	},
	Driver: endDriver,
	Calibrations: []goracle.Calibration[int, endSeen]{{Name: "a timer that signals a finished command", Case: "ends at once", Law: "after end", Corrupt: func(tr goracle.Trace[endSeen]) goracle.Trace[endSeen] {
		tr[0].Value.Alive = false
		return tr
	}}},
}

// procExitRunner names the pid file a re-run of this binary writes its child's pid to.
const procExitRunner = "GORACLE_BUGSEARCH_EXIT_RUNNER"

type exitSeen struct {
	Code int
	Left bool
}

var exitSignals = []syscall.Signal{syscall.SIGINT, syscall.SIGTERM}

func exitDriver(sig int, r *goracle.Recorder[exitSeen]) error {
	if pidFile := os.Getenv(procExitRunner); pidFile != "" {
		// The runner: run a command that never ends, until the signal stops this process.
		runCapture("sh", []string{"-c", hangScript, "sh", pidFile}, RunOptions{})
		return errors.New("runCapture returned in the runner")
	}
	r.Reach(map[int]string{0: "an interrupted runner", 1: "a terminated runner"}[sig])
	dir, err := os.MkdirTemp("", "proc-exit-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	pidFile := filepath.Join(dir, "pid")
	cmd := exec.Command(os.Args[0], "-test.run=^TestProcExit$", "-test.count=1")
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "ORACLE_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, procExitRunner+"="+pidFile)
	if err := cmd.Start(); err != nil {
		return err
	}
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if data, _ := os.ReadFile(pidFile); strings.TrimSpace(string(data)) != "" {
			break
		}
		if time.Now().After(end) {
			_ = cmd.Process.Kill()
			return errors.New("the runner never started its command")
		}
	}
	_ = cmd.Process.Signal(exitSignals[sig])
	_ = cmd.Wait()
	r.Observe("runner", exitSeen{Code: cmd.ProcessState.ExitCode(), Left: !procGone(pidFile)})
	return nil
}

var procExit = goracle.Property[int, exitSeen]{
	ID: "bug-search.proc.exit",
	Law: goracle.Law{Name: "exit",
		Statement: "When the runner is interrupted (SIGINT or SIGTERM), runCapture stops every process group it still runs.",
		Authority: "proc.go guardExit doc (stops every live group when the runner is interrupted). Upstream decision (Kyle Mathews, 2026-11-24), bug-search.proc.exit.",
		Limits:    "One command per run of the runner, which is this test binary run again. The runner's own normal exit is not judged: Go stops groups on the two signals only."},
	Owns: []string{"proc.go#guardExit", "proc.go#runCapture"},
	Cases: []goracle.Case[int]{
		{Name: "SIGINT", History: 0, Enters: []string{"an interrupted runner"}},
		{Name: "SIGTERM", History: 1, Enters: []string{"a terminated runner"}},
	},
	States: []string{"an interrupted runner", "a terminated runner"},
	Model: func(sig int) goracle.Trace[exitSeen] {
		return goracle.Trace[exitSeen]{{Checkpoint: "runner", Value: exitSeen{Code: 128 + int(exitSignals[sig])}}}
	},
	Driver: exitDriver,
	Calibrations: []goracle.Calibration[int, exitSeen]{{Name: "an interrupted runner that leaves its command", Case: "SIGINT", Law: "exit", Corrupt: func(tr goracle.Trace[exitSeen]) goracle.Trace[exitSeen] {
		tr[0].Value.Left = true
		return tr
	}}},
}

func TestProcIdle(t *testing.T)     { procIdle.Run(t) }
func TestProcAfterEnd(t *testing.T) { procAfterEnd.Run(t) }
func TestProcExit(t *testing.T)     { procExit.Run(t) }

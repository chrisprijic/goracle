package bugsearch

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

// A child runs in its own process group, so a limit stops the child and
// everything it started, by the group of the pid recorded here. Nothing is
// ever stopped by name.

// RunResult is a finished command: its code (minus the signal number when
// signalled), its decoded output, and whether a limit stopped it.
type RunResult struct {
	Code           int
	Stdout, Stderr string
	TimedOut       bool
}

// RunOptions bounds and feeds one command.
type RunOptions struct {
	Dir string
	// Env replaces the environment when non-nil.
	Env []string
	// Timeout bounds the whole run; Idle bounds the time without activity.
	Timeout, Idle time.Duration
	// Progress, when set, reads stdout line by line; only a line it accepts
	// is activity, so output alone keeps no stalled command alive.
	Progress func(line string) bool
	// Watch is called every second with the time; a true result stops the run as timed out.
	Watch func(now time.Time) bool
}

var groups = struct {
	sync.Mutex
	live    map[int]bool
	guarded bool
}{live: map[int]bool{}}

func killGroup(pid int) { _ = syscall.Kill(-pid, syscall.SIGKILL) }

// guardExit stops every live group when the runner is interrupted.
func guardExit() {
	if groups.guarded {
		return
	}
	groups.guarded = true
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		sig := <-ch
		groups.Lock()
		for pid := range groups.live {
			killGroup(pid)
		}
		groups.Unlock()
		if sig == syscall.SIGINT {
			os.Exit(130)
		}
		os.Exit(143)
	}()
}

type activityWriter struct {
	mu    *sync.Mutex
	buf   bytes.Buffer
	touch func()
}

func (w *activityWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.buf.Write(p)
	w.mu.Unlock()
	if w.touch != nil {
		w.touch()
	}
	return len(p), nil
}

func (w *activityWriter) text() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return universalNewlines(decodeLossy(w.buf.Bytes()))
}

// runCapture runs a command to its end or its limit and captures its output.
func runCapture(name string, args []string, o RunOptions) RunResult {
	if o.Timeout < 0 {
		return RunResult{Code: 127, Stderr: "negative timeout: " + o.Timeout.String()}
	}
	if o.Idle < 0 {
		return RunResult{Code: 127, Stderr: "negative idle: " + o.Idle.String()}
	}
	cmd := exec.Command(name, args...)
	cmd.Dir, cmd.Env = o.Dir, o.Env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 2 * time.Second
	active := make(chan struct{}, 1)
	touch := func() {
		select {
		case active <- struct{}{}:
		default:
		}
	}
	var mu sync.Mutex
	stdout := &activityWriter{mu: &mu, touch: touch}
	stderr := &activityWriter{mu: &mu, touch: touch}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	var lines sync.WaitGroup
	if o.Progress != nil {
		stdout.touch, stderr.touch = nil, nil
		pr, pw := io.Pipe()
		cmd.Stdout = io.MultiWriter(stdout, pw)
		lines.Add(1)
		go func() {
			defer lines.Done()
			sc := bufio.NewScanner(pr)
			sc.Buffer(make([]byte, 64*1024), 64*1024*1024)
			for sc.Scan() {
				if o.Progress(sc.Text()) {
					touch()
				}
			}
			_, _ = io.Copy(io.Discard, pr)
		}()
		defer func() { _ = pw.Close(); lines.Wait() }()
	}
	groups.Lock()
	guardExit()
	err := cmd.Start()
	if err != nil {
		groups.Unlock()
		return RunResult{Code: 127, Stderr: err.Error()}
	}
	pid := cmd.Process.Pid
	groups.live[pid] = true
	groups.Unlock()
	defer func() { groups.Lock(); delete(groups.live, pid); groups.Unlock() }()

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var deadline, idle <-chan time.Time
	if o.Timeout > 0 {
		t := time.NewTimer(o.Timeout)
		defer t.Stop()
		deadline = t.C
	}
	idleTimer := time.NewTimer(o.Idle)
	defer idleTimer.Stop()
	if o.Idle > 0 {
		idle = idleTimer.C
	}
	var tick <-chan time.Time
	if o.Watch != nil {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		tick = t.C
	}
	stop := func() RunResult {
		killGroup(pid)
		<-done
		return RunResult{Code: -9, Stdout: stdout.text(), Stderr: stderr.text(), TimedOut: true}
	}
	for {
		select {
		case err := <-done:
			return RunResult{Code: exitCode(cmd, err), Stdout: stdout.text(), Stderr: stderr.text()}
		case <-deadline:
			return stop()
		case <-idle:
			return stop()
		case now := <-tick:
			if o.Watch(now) {
				return stop()
			}
		case <-active:
			if o.Idle > 0 {
				idleTimer.Reset(o.Idle)
			}
		}
	}
}

func exitCode(cmd *exec.Cmd, err error) int {
	if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return -int(ws.Signal())
	}
	if code := cmd.ProcessState.ExitCode(); code >= 0 {
		return code
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return 1
	}
	return 0
}

// environ is the environment without the variables drop rejects, plus set.
func environ(drop func(name string) bool, set ...string) []string {
	var out []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if drop != nil && drop(name) {
			continue
		}
		if !hasName(set, name) {
			out = append(out, kv)
		}
	}
	return append(out, set...)
}

func hasName(kvs []string, name string) bool {
	for _, kv := range kvs {
		if strings.HasPrefix(kv, name+"=") {
			return true
		}
	}
	return false
}

// mapPool maps items with at most limit at once, results in input order. It
// stops taking items after the first error and returns that error.
func mapPool[T, R any](items []T, limit int, fn func(T) (R, error)) ([]R, error) {
	out := make([]R, len(items))
	lanes := max(1, min(limit, len(items)))
	var (
		mu    sync.Mutex
		next  int
		first error
		wg    sync.WaitGroup
	)
	for range lanes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				i := next
				next++
				stop := first != nil || i >= len(items)
				mu.Unlock()
				if stop {
					return
				}
				r, err := fn(items[i])
				mu.Lock()
				out[i] = r
				if err != nil && first == nil {
					first = err
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return out, first
}

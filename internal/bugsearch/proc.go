package bugsearch

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// A child runs in its own process group, so a limit or an interrupt stops
// the child and everything it started, by the group of the pid recorded
// here. Nothing is ever stopped by name.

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

// capture keeps one output stream and reports its activity to touch, when
// set: every write, or with progress, each line progress accepts.
type capture struct {
	mu       sync.Mutex
	buf      bytes.Buffer
	partial  []byte
	progress func(line string) bool
	touch    func()
}

func (c *capture) Write(p []byte) (int, error) {
	c.mu.Lock()
	c.buf.Write(p)
	c.mu.Unlock()
	if c.progress == nil {
		if c.touch != nil {
			c.touch()
		}
		return len(p), nil
	}
	c.partial = append(c.partial, p...)
	for {
		line, rest, ok := bytes.Cut(c.partial, []byte("\n"))
		if !ok {
			return len(p), nil
		}
		if c.progress(string(line)) {
			c.touch()
		}
		c.partial = rest
	}
}

func (c *capture) text() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return universalNewlines(decodeLossy(c.buf.Bytes()))
}

// runCapture runs a command until it exits and both of its output pipes
// close, which a process it started may hold open after it exits. A limit
// kills its process group and marks the result timed out. When ctx ends
// first, the group is killed too and the error is ctx's cause. A command
// that cannot start is a result with code 127.
func runCapture(ctx context.Context, name string, args []string, o RunOptions) (RunResult, error) {
	if ctx.Err() != nil {
		return RunResult{}, context.Cause(ctx)
	}
	cmd := exec.Command(name, args...)
	cmd.Dir, cmd.Env = o.Dir, o.Env
	ownGroup(cmd)
	active := make(chan struct{}, 1)
	touch := func() {
		select {
		case active <- struct{}{}:
		default:
		}
	}
	stdout := &capture{touch: touch, progress: o.Progress}
	stderr := &capture{touch: touch}
	if o.Progress != nil {
		stderr.touch = nil
	}
	// The pipes are this process's own, so a limit can close their read ends
	// even when a process outside the group still holds the write ends.
	outR, outW, err := os.Pipe()
	if err != nil {
		return RunResult{}, err
	}
	defer outR.Close()
	errR, errW, err := os.Pipe()
	if err != nil {
		_ = outW.Close()
		return RunResult{}, err
	}
	defer errR.Close()
	cmd.Stdout, cmd.Stderr = outW, errW
	err = cmd.Start()
	_ = outW.Close()
	_ = errW.Close()
	if err != nil {
		return RunResult{Code: 127, Stderr: err.Error()}, nil
	}
	var copying sync.WaitGroup
	copying.Go(func() { _, _ = io.Copy(stdout, outR) })
	copying.Go(func() { _, _ = io.Copy(stderr, errR) })
	ended := make(chan error, 1)
	go func() {
		copying.Wait()
		ended <- cmd.Wait()
	}()
	stop := func() {
		killGroup(cmd.Process.Pid)
		_ = outR.Close()
		_ = errR.Close()
		<-ended
	}
	timedOut := func() (RunResult, error) {
		stop()
		return RunResult{Code: -9, Stdout: stdout.text(), Stderr: stderr.text(), TimedOut: true}, nil
	}
	var deadline, idle, tick <-chan time.Time
	if o.Timeout > 0 {
		t := time.NewTimer(o.Timeout)
		defer t.Stop()
		deadline = t.C
	}
	var idleTimer *time.Timer
	if o.Idle > 0 {
		idleTimer = time.NewTimer(o.Idle)
		defer idleTimer.Stop()
		idle = idleTimer.C
	}
	if o.Watch != nil {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		tick = t.C
	}
	for {
		select {
		case err := <-ended:
			if cmd.ProcessState == nil {
				return RunResult{}, err
			}
			return RunResult{Code: exitCode(cmd.ProcessState), Stdout: stdout.text(), Stderr: stderr.text()}, nil
		case <-ctx.Done():
			stop()
			return RunResult{}, context.Cause(ctx)
		case <-deadline:
			return timedOut()
		case <-idle:
			return timedOut()
		case now := <-tick:
			if o.Watch(now) {
				return timedOut()
			}
		case <-active:
			if idleTimer != nil {
				idleTimer.Reset(o.Idle)
			}
		}
	}
}

// exitCode is a process's exit code, or minus the number of the signal that ended it.
func exitCode(ps *os.ProcessState) int {
	if sig, ok := signalOf(ps); ok {
		return -sig
	}
	return ps.ExitCode()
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

// mapPool maps items with at most limit at once, results in input order.
// The first error stops it: no item starts after it, and the context of
// every fn still running ends, which stops their commands. It returns that
// error.
func mapPool[T, R any](ctx context.Context, items []T, limit int, fn func(context.Context, T) (R, error)) ([]R, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	out := make([]R, len(items))
	lanes := max(1, min(limit, len(items)))
	var (
		mu    sync.Mutex
		next  int
		first error
		wg    sync.WaitGroup
	)
	for range lanes {
		wg.Go(func() {
			for {
				mu.Lock()
				i := next
				next++
				stop := first != nil || i >= len(items)
				mu.Unlock()
				if stop {
					return
				}
				r, err := fn(ctx, items[i])
				mu.Lock()
				out[i] = r
				if err != nil && first == nil {
					first = err
					cancel(err)
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return out, first
}

package bugsearch

import (
	"bytes"
	"context"
	"io"
	"math"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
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

// limitOf is a limit of sec seconds, rounded up to whole milliseconds as
// upstream's timers wait (proc.ts:58-69). A positive limit never becomes
// zero, which RunOptions reads as no limit, and a huge one saturates
// instead of overflowing.
func limitOf(sec float64) time.Duration {
	ms := math.Ceil(sec * 1000)
	if ms >= math.MaxInt64/float64(time.Millisecond) {
		return math.MaxInt64
	}
	return time.Duration(ms) * time.Millisecond
}

// capture keeps one output stream and reports its activity to touch, when
// set: every write, or with progress, each line progress accepts. One copy
// goroutine writes it, and its text is read only after that copy ends.
type capture struct {
	buf      bytes.Buffer
	partial  []byte
	progress func(line string) bool
	touch    func()
}

func (c *capture) Write(p []byte) (int, error) {
	c.buf.Write(p)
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
	// The command is reaped as soon as it exits: a process it started may
	// wait for it to be gone before it lets go of the pipes.
	ended := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		copying.Wait()
		ended <- err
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
			code := cmd.ProcessState.ExitCode()
			if sig, ok := signalOf(cmd.ProcessState); ok {
				code = -sig
			}
			return RunResult{Code: code, Stdout: stdout.text(), Stderr: stderr.text()}, nil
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

// environ is the environment without the variables drop rejects, plus set.
func environ(drop func(name string) bool, set ...string) []string {
	var out []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if drop != nil && drop(name) {
			continue
		}
		if !slices.ContainsFunc(set, func(s string) bool { return strings.HasPrefix(s, name+"=") }) {
			out = append(out, kv)
		}
	}
	return append(out, set...)
}

// mapPool maps items with at most limit at once, results in input order.
// It stops when ctx ends or an fn fails: no item starts after that, and the
// context of every fn still running ends, which stops their commands. It
// returns the cause, ctx's or the first error.
func mapPool[T, R any](ctx context.Context, items []T, limit int, fn func(context.Context, T) (R, error)) ([]R, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	out := make([]R, len(items))
	var next atomic.Int64
	var wg sync.WaitGroup
	for range max(1, min(limit, len(items))) {
		wg.Go(func() {
			for ctx.Err() == nil {
				i := int(next.Add(1) - 1)
				if i >= len(items) {
					return
				}
				r, err := fn(ctx, items[i])
				if err != nil {
					cancel(err)
				}
				out[i] = r
			}
		})
	}
	wg.Wait()
	return out, context.Cause(ctx)
}

package goracle

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/internal/data"
	"github.com/chrisprijic/goracle/internal/probehook"
)

// window is one driver run's recording. One lock orders observations,
// probe reports, the latched recording error and close, so a driver may
// observe from any goroutine it starts.
type window struct {
	unit *unitState
	// bound are the property's probe-bound states. Only their probes are
	// recorded.
	bound  []boundState
	mu     sync.Mutex
	trace  Trace
	probes map[string]bool // each bound probe reported, and whether it was entered
	err    error           // the first *DataError or encoding-limit error
	closed bool

	// scoped says a UseClock scope runs, cut is where a scope first passed
	// its budget, and spins are the *ClockError results scopes returned.
	scoped bool
	cut    *cut
	spins  []*ClockError
}

// windowKey is the context key of the window, which UseClock reads.
type windowKey struct{}

// cut is where a controlled clock first passed its budget in a recording.
type cut struct {
	// at counts the observations recorded before the budget passed.
	at int
	// budget is the MaxTime of the scope that passed it.
	budget time.Duration
}

// recording is a closed window and what the driver returned.
type recording struct {
	trace  Trace
	probes map[string]bool
	// err is a latched recording error, which decides before anything is
	// judged, whatever the driver recovered.
	err       error
	driverErr error
	// cut is where a controlled clock first passed its budget, if one did.
	cut *cut
	// cutBy says what cut trace short, when something other than driverErr
	// did, and later is the driver's error after that. A model error has both.
	cutBy string
	later error
}

// record runs driver on plan on its own goroutine and waits for it to
// return, also past the unit's deadline: Go cannot stop a goroutine, and a
// result that arrives late is discarded by the unit. Past the deadline it
// starts no driver. history describes the history for the deadline's
// notice. A driver that ends through runtime.Goexit leaves a partial
// trace, so that counts as a driver error, never as a return. When forced
// is set, closing the window reports its probe with its answer, whatever
// the driver reported, as upstream's close does. The driver's own reports
// see nothing of it. A unit that keeps evidence adds the trace to its
// digest, as upstream's gap report hashes every observation of a test. A
// driver that returns, as is, the *ClockError one of its scopes returned
// has returned that error's Later.
func (p *property[H, P, E]) record(u *unitState, driver Driver[P], plan P, forced *forcedProbe, history func() string) recording {
	if !u.begin(history) {
		return recording{err: context.DeadlineExceeded}
	}
	defer u.end()
	w := &window{unit: u, bound: p.probes, probes: make(map[string]bool)}
	ctx := context.WithValue(probehook.With(u.ctx, w.report), windowKey{}, w)
	driverErr := apart("driver", errDriverExit, func() error { return driver(ctx, plan, w.observe) })
	w.mu.Lock()
	w.closed = true
	if forced != nil {
		w.probes[forced.probe] = forced.entered
	}
	if e, ok := driverErr.(*ClockError); ok && slices.Contains(w.spins, e) {
		driverErr = e.Later
	}
	w.mu.Unlock()
	if u.digest != nil {
		// observe cloned each value, which encodes it, so its frame encodes.
		_ = u.digest.history(w.trace)
	}
	return recording{trace: w.trace, probes: w.probes, err: w.err, driverErr: driverErr, cut: w.cut}
}

// errDriverExit and errRunnerExit are what apart returns for a driver
// and for a CustomUnit.Run that ended through runtime.Goexit.
var (
	errDriverExit = errors.New("the driver's goroutine ended through runtime.Goexit, as t.FailNow, t.Fatal and require helpers end it, so its trace stops short. A driver reports a failure by returning an error")
	errRunnerExit = errors.New("the runner's goroutine ended through runtime.Goexit, as t.FailNow, t.Fatal and require helpers end it, so its campaign stops short. A runner reports a failure by returning it from CustomUnit.Run")
)

// apart runs f on a goroutine of its own and waits for it, recovering a
// panic as guard does for phase. A t.FailNow, even on an enclosing test,
// ends only that goroutine, and apart returns exited, so the caller still
// finishes its work.
func apart(phase string, exited error, f func() error) (err error) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		err = exited // kept only when runtime.Goexit ends f
		ret, panicked := guard(phase, f)
		err = cmp.Or(panicked, ret)
	}()
	<-done
	return err
}

func (w *window) observe(checkpoint string, value any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.late("observe") || w.err != nil {
		return
	}
	v, err := data.Clone(value)
	if err != nil {
		w.err = dataError(fmt.Sprintf("observation %d (%q)", len(w.trace), checkpoint), err)
		return
	}
	w.trace = append(w.trace, Observation{Checkpoint: checkpoint, Value: v})
}

// report records a call of a bound probe and ignores any other, which no
// law of the property reads. A bound call after the driver returned is
// ignored when the unit timed out, as late ignores it. Otherwise it fails
// the unit's first owner that still runs, and production goes on.
func (w *window) report(probe string, entered bool) {
	if !slices.ContainsFunc(w.bound, func(b boundState) bool { return b.probe == probe }) {
		return
	}
	w.mu.Lock()
	if !w.closed {
		w.probes[probe] = w.probes[probe] || entered
	}
	late := w.closed && !w.unit.expired()
	w.mu.Unlock()
	if !late {
		return
	}
	text := fmt.Sprintf("goracle: probe %s was called after its history's driver returned. A driver must join every goroutine it starts, so every probe call belongs to one history.\nThe late call:\n%s", probe, debug.Stack())
	reported := make(chan struct{})
	go func() {
		// Once every owner has ended, no test is to blame, so the call ends
		// the process. On a goroutine of its own, production's recover cannot
		// hide it, and production stays blocked, so it cannot exit first.
		if !slices.ContainsFunc(w.unit.owners, func(t *testing.T) bool { return fails(t, text) }) {
			panic(text)
		}
		close(reported)
	}()
	<-reported
}

// fails fails t with text, or reports that t has ended. Fail panics then, and
// comes first, since Log would give text to a parent that still runs.
func fails(t *testing.T, text string) (failed bool) {
	defer func() { failed = recover() == nil }()
	t.Fail()
	t.Log(text)
	return
}

// late reports whether call came after the driver returned. Such a call
// is ignored when the unit timed out, since a driver that outlived the
// deadline may still have goroutines running. Otherwise it panics at the
// call site, because a driver joins every goroutine it starts.
func (w *window) late(call string) bool {
	if !w.closed {
		return false
	}
	if w.unit.expired() {
		return true
	}
	panic("goracle: " + call + " was called after the driver returned; a driver must join every goroutine it starts")
}

// dataError places a codec error at where: a value outside the data domain
// becomes a *DataError, and a limit stays a limit error.
func dataError(where string, err error) error {
	var e *data.Error
	if !errors.As(err, &e) {
		return fmt.Errorf("%s: %w", where, err)
	}
	path := where
	switch {
	case e.Path == "":
	case e.Path[0] == '[':
		path += e.Path
	default:
		path += "." + e.Path
	}
	return &DataError{Path: path, Reason: e.Reason}
}

package goracle

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// ClockOptions configure UseClock and ClockTest.
type ClockOptions struct {
	// MaxTime is the virtual time one scope may pass, inclusive: work at
	// exactly MaxTime is in budget and the first later instant is a spin.
	// Zero means one hour. A negative value is a setup error.
	MaxTime time.Duration
}

// defaultMaxTime is the budget when ClockOptions.MaxTime is zero.
const defaultMaxTime = time.Hour

// errClockBudget is the cause of the bubble context's cancellation at a
// spin. Callers match the spin with errors.As and *ClockError.
var errClockBudget = errors.New("goracle: the controlled clock passed its budget")

// ClockError is a scope's own result after a spin, when its clock passed
// MaxTime. It is not a driver error: the runner judges the trace up to the
// spin and reads Later as the driver error. Only the pointer the scope
// returned counts. A driver that wraps it returns a driver error of its
// own.
type ClockError struct {
	// MaxTime is the budget this scope passed.
	MaxTime time.Duration
	// Later is the error f returned after the spin, or nil when every
	// leaf of that error, through Unwrap() error and Unwrap() []error, was
	// the bubble's own cancellation (context.Canceled or its cause).
	Later error
}

// Error names the budget, in upstream's words: work that never goes quiet.
// It then quotes Later, when set.
func (e *ClockError) Error() string {
	s := fmt.Sprintf("bounded clock: the controlled clock passed %v of virtual time: work that never goes quiet (raise MaxTime if a legal test needs more)", e.MaxTime)
	if e.Later != nil {
		s += "\nAfter the spin the callback returned: " + e.Later.Error()
	}
	return s
}

// Unwrap returns Later.
func (e *ClockError) Unwrap() error { return e.Later }

// ClockDeadlockError is a bubble in which every goroutine blocked durably
// with no timer left to fire. It is a driver error.
type ClockDeadlockError struct {
	// Value is what testing/synctest panicked with.
	Value any
	// unit is the unit whose driver called UseClock, or nil for ClockTest.
	unit *unitState
}

// Error quotes the runtime's message.
func (e *ClockDeadlockError) Error() string {
	return fmt.Sprintf("the controlled clock cannot advance: %v. The callback must join every goroutine it starts", e.Value)
}

// UseClock runs f on a controlled clock, the Go form of upstream's
// useOracleClock inside a history. f runs in a testing/synctest bubble
// started from the calling goroutine, so time.Now, time.Sleep, timers and
// tickers that f and its goroutines use are virtual and advance only when
// every goroutine in the bubble is durably blocked. Production keeps
// calling package time and imports nothing from goracle.
//
// f receives a context made inside the bubble. It carries ctx's values but
// none of its cancellation or deadline, because a cancellation from outside
// a bubble cannot close a channel inside it. So the bubble cannot promise
// prompt wall-clock cancellation. The unit waits for its driver, and only go
// test -timeout, or the goracle command's supervisor in instrumented runs,
// ends a driver that never returns.
//
// Only code inside the bubble reads virtual time or cancels: a watchdog
// goroutine and f's return path. At start+MaxTime the watchdog waits for the
// bubble to settle, marks the trace length, and, if f has not returned, lets
// virtual time pass the budget. It then latches the mark as the history's
// cut, under the observation lock, and cancels f's context. The history
// fails under law "bounded clock" at checkpoint "clock" unless a violation
// at a checkpoint recorded before the cut decides. Observe and probe.Report
// never read the clock or cancel, so a goroutine outside the bubble, such as
// a worker the driver started before UseClock, may keep observing. Its
// observations are ordered by the observation lock, not by virtual time.
//
// One scope runs per history at a time: a call while another scope of the
// same history is running returns an error before any bubble starts.
// Sequential scopes each have their own budget and their own result. The
// history keeps its first cut and that scope's budget. UseClock returns a
// *ClockError only when its own scope spun.
//
// The budget counts virtual time, not work or timer firings. A loop that
// never blocks, or a goroutine blocked outside the bubble, never lets the
// watchdog run. A panic in f is recovered inside the bubble and returned as
// a *PanicError with f's stack. A panic in a goroutine f started crashes the
// test binary, as any goroutine panic does. A call in f to t.Fatal or a
// require helper of an enclosing test ends f and then the goroutine that
// called UseClock, as synctest.Test does, so a driver fails as if it had
// called t.Fatal itself. A durable deadlock returns a *ClockDeadlockError,
// also when f itself is blocked and the clock reached its budget first with
// nothing observed after it.
// f must join every goroutine it starts. Timers,
// channels and goroutines created inside f must not outlive it. Returned
// errors and recorded observations may.
//
// ctx must be the driver's context or derived from it. Outside a driver,
// UseClock returns an error. ClockTest is the entry for a plain test, and
// for a custom unit, whose campaign has no driver.
func UseClock(ctx context.Context, opts ClockOptions, f func(ctx context.Context) error) error {
	w, ok := ctx.Value(windowKey{}).(*window)
	if !ok {
		return errors.New("goracle: UseClock needs the context a driver received. A plain test, or a custom unit's Run, calls ClockTest with the test's t")
	}
	return w.useClock(w.unit.t, ctx, opts, f)
}

// ClockTest runs f on a controlled clock from a plain test, outside any
// property, as upstream's useOracleClock does outside a history. It is the
// same scope as UseClock on a private recording: on a spin it cancels
// f's context and returns the scope's *ClockError, which the caller reports
// itself, such as with t.Fatal. It writes no evidence. Call it from the
// test's goroutine or from a custom unit's Run, never inside a bubble.
func ClockTest(t *testing.T, opts ClockOptions, f func(ctx context.Context) error) error {
	return new(window).useClock(t, context.Background(), opts, f)
}

// scopeKey is the context key of the running scope, which Settled and
// ScheduleFrom read.
type scopeKey struct{}

// scope is one running UseClock or ClockTest call.
type scope struct {
	w    *window
	max  time.Duration
	stop context.CancelCauseFunc
	// lock is held around every synctest.Wait in the bubble, which Go
	// forbids two goroutines to call at once. It is made inside the bubble,
	// so a goroutine blocked on it is durably blocked and the holder's Wait
	// still returns. waiting counts the goroutines that hold it or queue
	// for it.
	lock    chan struct{}
	waiting atomic.Int32
	cut     *cut // what the watchdog made when the clock passed max
}

// useClock runs f in a new bubble as one scope of w, with t as the bubble's
// test.
func (w *window) useClock(t *testing.T, ctx context.Context, opts ClockOptions, f func(context.Context) error) (err error) {
	if opts.MaxTime < 0 {
		return fmt.Errorf("goracle: ClockOptions.MaxTime is %v. A budget is positive, or zero for one hour", opts.MaxTime)
	}
	w.mu.Lock()
	busy := w.scoped
	w.scoped = true
	w.mu.Unlock()
	if busy {
		return errors.New("goracle: UseClock was called while another controlled clock of the same history runs. A history runs its scopes one after another")
	}
	w.unit.clock(true)
	s := &scope{w: w, max: cmp.Or(opts.MaxTime, defaultMaxTime)}
	defer func() {
		w.mu.Lock()
		w.scoped = false
		w.mu.Unlock()
		w.unit.clock(false)
		// synctest.Test panics on this goroutine with an error when the
		// bubble deadlocks, and with a string when it is misused.
		if r := recover(); r != nil {
			if _, ok := r.(error); !ok {
				panic(r)
			}
			err = &ClockDeadlockError{Value: r, unit: w.unit}
			// With nothing left to fire but the watchdog's timer, the clock
			// went straight to the budget. That is the deadlock, not a spin,
			// unless something was observed past the budget.
			w.mu.Lock()
			if s.cut != nil && w.cut == s.cut && len(w.trace) == s.cut.at {
				w.cut = nil
			}
			w.mu.Unlock()
		}
	}()
	synctest.Test(t, func(*testing.T) {
		ctx, stop := context.WithCancelCause(context.WithoutCancel(ctx))
		defer stop(nil)
		s.stop, s.lock = stop, make(chan struct{}, 1)
		done, spun := make(chan struct{}), make(chan bool, 1)
		go func() { spun <- s.watch(done) }()
		ret, panicked := guard("clock", func() error {
			defer close(done)
			return f(context.WithValue(ctx, scopeKey{}, s))
		})
		err = cmp.Or(panicked, ret)
		if <-spun {
			later := err
			if canceled(err) {
				later = nil
			}
			e := &ClockError{MaxTime: s.max, Later: later}
			w.mu.Lock()
			w.spins = append(w.spins, e)
			w.mu.Unlock()
			err = e
		}
	})
	return err
}

// watch is the scope's watchdog, the only reader of virtual time. At the
// budget it waits for the bubble to settle, again and again while another
// goroutine queues for the wait lock, since a queued goroutine still has
// work at this instant. If f has not returned by then, nothing in the
// bubble can run at this instant, so it marks the trace and lets one
// nanosecond pass. It then latches the mark as the window's first cut and
// cancels f's context. It reports whether the scope spun.
func (s *scope) watch(done <-chan struct{}) bool {
	timer := time.NewTimer(s.max)
	defer timer.Stop()
	select {
	case <-done:
		return false
	case <-timer.C:
	}
	s.settle()
	for s.waiting.Load() > 0 {
		s.settle()
	}
	select {
	case <-done:
		return false
	default:
	}
	w := s.w
	w.mu.Lock()
	mark := len(w.trace)
	w.mu.Unlock()
	time.Sleep(time.Nanosecond)
	w.mu.Lock()
	s.cut = &cut{at: mark, budget: s.max}
	if w.cut == nil {
		w.cut = s.cut
	}
	w.mu.Unlock()
	s.stop(errClockBudget)
	return true
}

// canceled reports whether every leaf of err is the bubble's own
// cancellation. A leaf is reached through Unwrap() error and
// Unwrap() []error.
func canceled(err error) bool {
	switch e := err.(type) {
	case nil:
		return false
	case interface{ Unwrap() []error }:
		errs := e.Unwrap()
		for _, x := range errs {
			if !canceled(x) {
				return false
			}
		}
		return len(errs) > 0
	}
	if err == context.Canceled || err == errClockBudget {
		return true
	}
	return canceled(errors.Unwrap(err))
}

// Settled reports whether done is closed once everything in the bubble that
// can run without time passing has run: it waits until every other goroutine
// on the clock is durably blocked, then reads done without blocking. It is
// the Go form of upstream's withinTurns. A slow but legal settlement on a
// loaded machine still settles. One that needs a timer to fire does not.
//
// Settled, Scheduler.WaitOne, Scheduler.WaitIdle and the watchdog share one
// wait lock per scope, so any number of goroutines in the bubble may call
// them. Only goroutines in the bubble may. The Go runtime ends the test
// binary when a goroutine outside the bubble calls one of them. Settled
// panics with a message that names the context to pass when ctx is the
// driver's while UseClock runs, or is on no controlled clock, as a plain
// test's own context is inside ClockTest. The caller guarantees,
// unchecked: the scope of ctx still runs, done is only ever closed (a
// value sent on it would be consumed), and no goroutine in the bubble
// waits on a channel made outside it, a mutex or I/O. Such a goroutine is
// not durably blocked, so Settled waits for it.
func Settled(ctx context.Context, done <-chan struct{}) bool {
	s := scopeOf(ctx, "Settled")
	if s == nil {
		panic("goracle: Settled was given a context on which no controlled clock runs. Pass the context UseClock or ClockTest passed to f")
	}
	s.settle()
	select {
	case <-done:
		return true
	default:
		return false
	}
}

// scopeOf returns the scope ctx belongs to, or nil when ctx is on no
// controlled clock. It panics for the driver's context while UseClock
// runs, since only the context f receives reaches the bubble. A context
// from outside any driver carries no window, so it cannot be told from
// one on no clock.
func scopeOf(ctx context.Context, call string) *scope {
	if s, ok := ctx.Value(scopeKey{}).(*scope); ok {
		return s
	}
	if w, ok := ctx.Value(windowKey{}).(*window); ok {
		w.mu.Lock()
		scoped := w.scoped
		w.mu.Unlock()
		if scoped {
			panic("goracle: " + call + " was given the driver's context while UseClock runs, and that context reaches no controlled clock. Pass the context UseClock passed to f")
		}
	}
	return nil
}

// settle waits under the wait lock until every other goroutine in the
// bubble is durably blocked.
func (s *scope) settle() {
	s.waiting.Add(1)
	s.lock <- struct{}{}
	defer func() { s.waiting.Add(-1); <-s.lock }()
	synctest.Wait()
}

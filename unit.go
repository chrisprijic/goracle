package goracle

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/route"
)

// defaultTimeout is a unit's wall-clock limit when ResolvedProperty.Timeout
// is zero, as upstream's default test timeout.
const defaultTimeout = 120 * time.Second

// unitState is one running unit: its wall clock, which is one absolute
// deadline taken when it starts and the context its drivers receive,
// cancelled at that deadline, and the facts its evidence derives from.
type unitState struct {
	// t is the test the unit runs as, which UseClock's bubbles belong to.
	t *testing.T
	// owners are the tests that a probe call can fail when it comes after its
	// history's driver returned, and the first that still runs fails: the
	// property's and the one that called Run, or the one that RunOne was
	// given.
	owners []*testing.T
	// out is where the unit prints its seed, and how often its histories
	// entered each state.
	out            io.Writer
	property, name string
	timeout        time.Duration // zero for the default, negative for none
	deadline       time.Time     // zero when there is none
	ctx            context.Context

	// route is the route the unit's records name: its own, or for a custom
	// unit the route its campaign registered last.
	route route.Route
	// seed is the seed of the stream the unit draws from or replays, and
	// path the history it replays, if it replays one.
	seed *uint64
	path string
	// histories counts the histories the unit judged.
	histories int
	// replay is what the Replay line of the failure the unit reports
	// selects, once it reports one.
	replay *evidence.Replay
	// verdict is the violation the unit accepted as its failure, if its
	// failure is a broken law.
	verdict *ViolationError
	// deadlock says the failure the unit accepted, if it is no broken law,
	// is its driver's and holds a deadlock of the unit's own clock.
	deadlock bool
	// early, in a unit that keeps evidence, writes a verdict the unit
	// accepts in time on route on, before the shrink begins. reroute names
	// a custom unit's route in the unit's active record: the running
	// history's, or between histories the one registered last.
	early   func(v *Violation, on route.Route)
	reroute func(route.Route)
	// digest hashes every recording of a unit that keeps evidence. It is
	// nil otherwise.
	digest *digest
	// timedOut says the unit failed with its timeout.
	timedOut bool

	// limit guards timer, which fires at the deadline, and past, which
	// says it did. timer is nil without a deadline, and once it fired or
	// the unit ended, since a unit that ran on a controlled clock leaves a
	// timer that nothing outside that clock may touch.
	limit sync.Mutex
	timer *time.Timer
	past  bool

	mu sync.Mutex
	// running describes the history whose driver runs, if one does, and
	// late the one whose driver ran at the deadline, if one did.
	running, late func() string
	// clocked says a controlled clock of the driver runs, or ran past the
	// deadline.
	clocked bool
	// found is the report of the failure a shrink or a custom campaign
	// holds, once it holds one. It is rendered before it is published under
	// mu, so the notice calls no method of an error while it holds mu.
	found string
}

// run runs body as the unit under one deadline taken now. Past the
// deadline the body's result is discarded, whatever it was, and the unit
// fails with the timeout, which names the history whose driver ran at the
// deadline.
func (u *unitState) run(body func(*unitState) error) error {
	u.timeout, u.ctx = cmp.Or(u.timeout, defaultTimeout), context.Background()
	if u.timeout > 0 {
		// Started before the context's, so a driver that the deadline
		// cancelled never finds the unit still in time.
		u.limit.Lock()
		u.timer = time.NewTimer(u.timeout)
		u.limit.Unlock()
		u.deadline = time.Now().Add(u.timeout)
		ctx, cancel := context.WithDeadline(u.ctx, u.deadline)
		defer cancel()
		// Stopped before cancel runs, so only the deadline fires it.
		stop := context.AfterFunc(ctx, u.expire)
		defer stop()
		u.ctx = ctx
	}
	if err := body(u); !u.expired() {
		u.limit.Lock()
		u.timer = nil
		u.limit.Unlock()
		return err
	}
	u.timedOut = true
	return fmt.Errorf("%s: %s did not finish within its Timeout of %v, so its result is discarded: %w%s", u.property, u.name, u.timeout, context.DeadlineExceeded, u.held(u.late))
}

// held is what the unit held at its deadline, as both the notice and the
// timeout print it: a controlled clock, if one ran then, the history whose
// driver ran then, if one did, and the failure a shrink had found, if one
// had. When there is a failure, that history is a shrink attempt, not the
// failure.
func (u *unitState) held(history func() string) string {
	label, s := "History", ""
	if u.found != "" {
		label, s = "Shrink attempt", "\nThe unit found this failure before its Timeout:\n"+u.found
	}
	if history != nil {
		s = "\n" + label + ": " + history() + s
	}
	if u.clocked {
		s = "\nA controlled clock was running at the deadline, and its virtual time stands still while a goroutine on it waits on the driver's context or anything else from outside it, or loops on timers of zero delay." + s
	}
	return s
}

// clock marks whether a controlled clock of the running driver runs. Past
// the deadline the mark stays as it was then.
// A ClockTest belongs to no unit, and for it u is nil.
func (u *unitState) clock(on bool) {
	if u == nil {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.expired() {
		u.clocked = on
	}
}

// accept takes err, which failed with kind k, as the unit's failure. A
// law's failure is the *ViolationError that decide made, and the record
// takes its law from that, never from an error a driver returned, which
// may wrap another property's violation.
func (u *unitState) accept(k kind, err error) {
	if !strings.HasPrefix(string(k), "law:") {
		u.deadlock = k == kindDeadlock
		return
	}
	v := err.(*ViolationError)
	if u.verdict == nil && u.early != nil && !u.expired() {
		u.early(&v.Violation, u.route)
	}
	u.verdict = v
}

// driverKind is the kind of a driver's own failure. A deadlock counts only
// on this unit's clock: a property the driver ran with RunOne deadlocked on
// a unit of its own.
func (u *unitState) driverKind(err error) kind {
	if e, ok := errors.AsType[*ClockDeadlockError](err); ok && e.unit == u {
		return kindDeadlock
	}
	return kindSetup
}

// find publishes the report of the failure a shrink or a campaign holds.
func (u *unitState) find(report string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.found = report
}

// expired reports whether the deadline passed before the unit ended, at
// once and on any goroutine. A controlled clock makes time.Now virtual,
// and the context's cancellation can come late on a busy machine. A
// receive from a timer compares it with the clock it was started on, so
// neither matters here.
func (u *unitState) expired() bool {
	u.limit.Lock()
	defer u.limit.Unlock()
	if u.timer != nil {
		select {
		case <-u.timer.C:
			u.past, u.timer = true, nil
		default:
		}
	}
	return u.past
}

// expire gives notice of a driver still running at the deadline. It runs
// once, so the notice prints at most once. The notice goes to standard
// error directly, because go test -timeout ends the process before it
// prints what a test logged.
func (u *unitState) expire() {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.running != nil {
		fmt.Fprintf(os.Stderr, "goracle: %s: %s passed its Timeout of %v while its driver runs. The unit waits for the driver to return, and go test -timeout ends a driver that never does.%s\n",
			u.property, u.name, u.timeout, u.held(u.running))
	}
}

// begin marks a driver as running history, or reports false past the
// deadline, when no driver starts. It reads the clock under the lock that
// expire takes, so a driver that starts in time is running when expire
// looks.
func (u *unitState) begin(history func() string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.expired() {
		return false
	}
	u.running = history
	return true
}

// end marks the driver as returned. A driver that returns past the
// deadline started before it, so it ran at the deadline, whether or not
// expire has run yet.
func (u *unitState) end() {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.expired() {
		u.late = u.running
	}
	u.running = nil
}

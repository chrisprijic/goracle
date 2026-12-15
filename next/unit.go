package goracle

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"sync"
	"time"
)

// defaultTimeout is a unit's wall-clock limit when ResolvedProperty.Timeout
// is zero, as upstream's default test timeout (oracle-property.ts line 951).
const defaultTimeout = 120 * time.Second

// unitState is one running unit's wall clock: one absolute deadline taken
// at entry, and the context its drivers receive, cancelled at that deadline.
type unitState struct {
	property, name string
	timeout        time.Duration // positive, or negative for none
	deadline       time.Time     // zero when there is none
	ctx            context.Context

	mu sync.Mutex
	// running describes the history whose driver runs, if one does, and
	// late the one whose driver ran at the deadline, if one did.
	running, late func() string
}

// runUnit runs body as the unit name of property under one deadline taken
// now. Past the deadline the body's result is discarded, whatever it was,
// and the unit fails with the timeout, which names the history whose
// driver ran at the deadline.
func runUnit(property, name string, timeout time.Duration, body func(*unitState) error) error {
	u := &unitState{property: property, name: name, timeout: cmp.Or(timeout, defaultTimeout), ctx: context.Background()}
	if u.timeout > 0 {
		u.deadline = time.Now().Add(u.timeout)
		ctx, cancel := context.WithDeadline(u.ctx, u.deadline)
		defer cancel()
		// Stopped before cancel runs, so only the deadline fires it.
		stop := context.AfterFunc(ctx, u.expire)
		defer stop()
		u.ctx = ctx
	}
	err := body(u)
	if !u.expired() {
		return err
	}
	err = fmt.Errorf("%s: %s did not finish within its Timeout of %v, so its result is discarded: %w", property, name, u.timeout, context.DeadlineExceeded)
	if u.late != nil {
		err = fmt.Errorf("%w\nHistory: %s", err, u.late())
	}
	return err
}

// expired reads the wall clock itself, so a check before new work or a
// commit sees the deadline even before the context's timer has fired.
func (u *unitState) expired() bool {
	return !u.deadline.IsZero() && !time.Now().Before(u.deadline)
}

// expire gives notice of a driver still running at the deadline. It runs
// once, so the notice prints at most once.
func (u *unitState) expire() {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.running != nil {
		u.notice(u.running())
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

// notice goes to standard error directly, because go test -timeout ends the
// process before it prints what a test logged.
func (u *unitState) notice(history string) {
	fmt.Fprintf(os.Stderr, "goracle: %s: %s passed its Timeout of %v while its driver runs. The unit waits for the driver to return, and go test -timeout ends a driver that never does.\nHistory: %s\n",
		u.property, u.name, u.timeout, history)
}

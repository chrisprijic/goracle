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

	mu      sync.Mutex
	late    bool          // the deadline's timer has fired
	running func() string // describes the history whose driver runs, if one does
}

// runUnit runs body as the unit name of property under one deadline taken
// now. Past the deadline the body's result is discarded, whatever it was,
// and the unit fails with the timeout.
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
	if u.expired() {
		return fmt.Errorf("%s: %s did not finish within its Timeout of %v, so its result is discarded: %w", property, name, u.timeout, context.DeadlineExceeded)
	}
	return err
}

// expired reads the wall clock itself, so a check before new work or a
// commit sees the deadline even before the context's timer has fired.
func (u *unitState) expired() bool {
	return !u.deadline.IsZero() && !time.Now().Before(u.deadline)
}

// expire latches the deadline and gives notice of a driver still running.
func (u *unitState) expire() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.late = true
	if u.running != nil {
		u.notice(u.running())
	}
}

// begin marks a driver as running history. One that starts after the
// deadline's timer fired gets its notice at once.
func (u *unitState) begin(history func() string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.running = history
	if u.late {
		u.notice(history())
	}
}

// end marks the driver as returned.
func (u *unitState) end() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.running = nil
}

// notice goes to standard error directly, because go test -timeout ends the
// process before it prints what a test logged.
func (u *unitState) notice(history string) {
	fmt.Fprintf(os.Stderr, "goracle: %s: %s passed its Timeout of %v while its driver runs. The unit waits for the driver to return, and go test -timeout ends a driver that never does.\nHistory: %s\n",
		u.property, u.name, u.timeout, history)
}

// Package deadline holds units that pass their Timeout, for the runner's
// own tests to run in a child go test.
package deadline

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
)

func property() goracle.Property[int, goracle.Trace] {
	return goracle.Property[int, goracle.Trace]{
		ID:        "deadline",
		Histories: goracle.Enumerated[int]{Cases: []int{0}},
		Model:     func(int, goracle.Trace) goracle.Trace { return nil },
		Driver:    func(context.Context, int, goracle.Observe) error { return nil },
		Check:     goracle.Exact[int],
		Timeout:   50 * time.Millisecond,
	}
}

// A check that returns its violation after the Timeout fails the unit with
// the timeout, not the violation.
func TestCheckPastTimeout(t *testing.T) {
	p := property()
	p.Check = func(int, goracle.Trace, goracle.Trace) *goracle.Violation {
		time.Sleep(100 * time.Millisecond)
		return &goracle.Violation{Checkpoint: "late"}
	}
	if err := p.RunOne(t, 0); err != nil {
		t.Fatal(err)
	}
}

// A driver that ignores its context returns well after the deadline. The
// unit waits for it, and an observation after that is ignored.
func TestDriverReturnsAfterTimeout(t *testing.T) {
	p := property()
	var observe goracle.Observe
	returned := make(chan struct{})
	p.Driver = func(_ context.Context, _ int, o goracle.Observe) error {
		defer close(returned)
		observe = o
		time.Sleep(150 * time.Millisecond)
		return nil
	}
	err := p.RunOne(t, 0)
	select {
	case <-returned:
	default:
		t.Error("RunOne returned before its driver did")
	}
	observe("late", 1)
	if err != nil {
		t.Fatal(err)
	}
}

// tooBig is keep's failure. Its text needs the lock that a waiting shrink
// attempt holds, so a notice that rendered it then would wait as well.
type tooBig struct{ mu *sync.Mutex }

func (e tooBig) Error() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return "too big"
}

// keep fails from 900 on. Once a shrink has accepted a smaller failure,
// its driver holds that lock and calls wait on each history that passes,
// so the unit passes its Timeout on the next shrink attempt below 900.
// Its driver prints a line on each call, which the replays count.
func keep(wait func(context.Context)) goracle.Property[int, goracle.Trace] {
	var mu sync.Mutex
	fails := 0
	return goracle.Property[int, goracle.Trace]{
		ID: "keep", Law: goracle.Law{Statement: "s", Authority: "a", Limits: "x"}, Owns: []string{"x.go"},
		Histories: goracle.Generated[int]{Arbitrary: gen.Integer(0, 1000), Runs: 100, FixedSeeds: []uint64{1}},
		Model:     func(int, goracle.Trace) goracle.Trace { return nil },
		Driver: func(ctx context.Context, h int, _ goracle.Observe) error {
			fmt.Println("driver called")
			if fails > 1 && h < 900 {
				mu.Lock()
				defer mu.Unlock()
				wait(ctx)
			}
			if h >= 900 {
				fails++
				return tooBig{&mu}
			}
			return nil
		},
		Check:   goracle.Exact[int],
		Timeout: time.Second,
	}
}

// A shrink attempt waits for its context, so it returns at the deadline.
// The unit fails as a timeout and still prints the failure it found.
func TestShrinkPastTimeout(t *testing.T) {
	goracle.Run(t, keep(func(ctx context.Context) { <-ctx.Done() }))
}

// The same, with a broken law in place of the driver error: from 900 on
// the driver records an observation that Exact owes none of. The attempt
// returns a while after the deadline, because a driver that returns right
// at it may get no notice, and the output here is the notice's.
func TestLawPastTimeout(t *testing.T) {
	p := keep(func(ctx context.Context) {
		<-ctx.Done()
		time.Sleep(200 * time.Millisecond)
	})
	driver := p.Driver
	p.Driver = func(ctx context.Context, h int, observe goracle.Observe) error {
		if driver(ctx, h, observe) != nil {
			observe("big", h)
		}
		return nil
	}
	goracle.Run(t, p)
}

// A shrink attempt blocks for good, so only go test -timeout ends it. The
// notice at the deadline is then the only report of the failure found.
func TestShrinkHangs(t *testing.T) {
	goracle.Run(t, keep(func(context.Context) { <-make(chan struct{}) }))
}

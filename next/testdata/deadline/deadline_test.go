// Package deadline holds units that pass their Timeout, for the runner's
// own tests to run in a child go test.
package deadline

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/gen"
	goracle "github.com/chrisprijic/goracle/next"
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

// keep fails the law from 900 on. Once it has failed, its driver calls
// wait on each history from 1 to 699, which only a shrink attempt then
// reaches, so the unit passes its Timeout while it shrinks. Its driver
// prints a line on each call, which the replays count.
func keep(wait func(context.Context)) goracle.Property[int, goracle.Trace] {
	failed := false
	return goracle.Property[int, goracle.Trace]{
		ID: "keep", Law: goracle.Law{Statement: "s", Authority: "a", Limits: "x"}, Owns: []string{"x.go"},
		Histories: goracle.Generated[int]{Arbitrary: gen.Integer(0, 1000), Runs: 100, FixedSeeds: []uint64{1}},
		Model:     func(int, goracle.Trace) goracle.Trace { return nil },
		Driver: func(ctx context.Context, h int, observe goracle.Observe) error {
			fmt.Println("driver called")
			if failed && h > 0 && h < 700 {
				wait(ctx)
			}
			if h >= 900 {
				failed = true
				observe("big", h)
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

// A shrink attempt blocks for good, so only go test -timeout ends it. The
// notice at the deadline is then the only report of the failure found.
func TestShrinkHangs(t *testing.T) {
	goracle.Run(t, keep(func(context.Context) { <-make(chan struct{}) }))
}

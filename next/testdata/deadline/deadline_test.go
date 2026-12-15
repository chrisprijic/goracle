// Package deadline holds units that pass their Timeout, for the runner's
// own tests to run in a child go test.
package deadline

import (
	"context"
	"testing"
	"time"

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

// A driver that a slow Resolve starts after the deadline still gets its
// notice.
func TestDriverStartsAfterTimeout(t *testing.T) {
	p := property()
	p.Resolve = func(h int) int {
		time.Sleep(80 * time.Millisecond)
		return h
	}
	p.Driver = func(context.Context, int, goracle.Observe) error {
		time.Sleep(100 * time.Millisecond)
		return nil
	}
	if err := p.RunOne(t, 0); err != nil {
		t.Fatal(err)
	}
}

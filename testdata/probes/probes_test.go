// Package probes holds properties whose production reports a probe they
// bind and one they do not, for the runner's own tests to run in a child go
// test.
package probes

import (
	"context"
	"fmt"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
)

func big(driver goracle.Driver[int]) goracle.Property[int, goracle.Trace] {
	return goracle.Property[int, goracle.Trace]{
		ID:   "big",
		Law:  goracle.Law{Statement: "Size returns its input.", Authority: "a", Limits: "x"},
		Owns: []string{"probes.go#Size"},
		Histories: goracle.Generated[int]{
			Arbitrary: gen.Integer(0, 9), Runs: 5, FixedSeeds: []uint64{1},
			States:      []goracle.State{{Name: "big", Probe: "probes#big", Histories: goracle.ProbeHistories{NotEntered: goracle.Fixed("small")}}},
			Constructed: []goracle.ConstructedHistory[int]{{Name: "big", Enters: []string{"big"}, Build: func(int) int { return 9 }}},
			Fixed:       []goracle.FixedHistory[int]{{Name: "small", History: 1}},
		},
		Model:   func(x int, _ goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "size", Value: x}} },
		Driver:  driver,
		Check:   goracle.Exact[int],
		Predict: func(x int) map[string]bool { return map[string]bool{"big": x > 5} },
	}
}

func TestShared(t *testing.T) {
	goracle.Run(t, big(func(ctx context.Context, x int, observe goracle.Observe) error {
		observe("size", Size(ctx, x))
		return nil
	}))
}

// late runs a property whose driver leaves work behind, and returns that
// work: two calls of production.
func late(t *testing.T) (work func()) {
	p := big(func(ctx context.Context, x int, observe goracle.Observe) error {
		work = func() {
			Guarded(ctx, x)
			Guarded(ctx, x)
		}
		observe("size", Size(ctx, x))
		return nil
	})
	if err := p.RunOne(t, 9); err != nil {
		t.Fatal(err)
	}
	return work
}

func TestLate(t *testing.T) {
	late(t)()
	fmt.Println("production went on")
}

// TestLateInRun's second history finishes the work that the first left
// behind, while the first one's unit still runs.
func TestLateInRun(t *testing.T) {
	var leftBehind context.Context
	drivers := 0
	goracle.Run(t, big(func(ctx context.Context, x int, observe goracle.Observe) error {
		switch drivers++; drivers {
		case 1:
			leftBehind = ctx
		case 2:
			Guarded(leftBehind, x)
		}
		observe("size", Size(ctx, x))
		return nil
	}))
}

// TestLateAfterTheTest's work ends after the test it belongs to.
func TestLateAfterTheTest(t *testing.T) {
	var work func()
	t.Run("ended", func(t *testing.T) { work = late(t) })
	work()
	fmt.Println("production went on")
}

// TestLateAfterTheProperty finishes the work that a property left behind once
// that property has ended.
func TestLateAfterTheProperty(t *testing.T) {
	var leftBehind context.Context
	goracle.Run(t, big(func(ctx context.Context, x int, observe goracle.Observe) error {
		leftBehind = ctx
		observe("size", Size(ctx, x))
		return nil
	}))
	Guarded(leftBehind, 9)
	fmt.Println("production went on")
}

// TestNext runs after a late call that did not end the process.
func TestNext(t *testing.T) {}

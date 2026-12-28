// Package shrink holds failing generated properties whose shrinks the
// runner's own tests check in a child go test.
package shrink

import (
	"context"
	"fmt"
	"iter"
	"math/rand/v2"
	"sync"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
)

var law = goracle.Law{Statement: "s", Authority: "a", Limits: "x"}

// below owes true and observes whether the history is below limit. Each
// driver here prints a line on each call for the replays to count.
func below(id string, limit int, g goracle.Generated[int]) goracle.Property[int, bool] {
	return goracle.Property[int, bool]{
		ID: id, Law: law, Owns: []string{"x.go"}, Histories: g,
		Model: func(int, goracle.Trace) bool { return true },
		Driver: func(_ context.Context, h int, observe goracle.Observe) error {
			fmt.Println("driver called")
			observe("a", h < limit)
			return nil
		},
		Check: func(_ int, tr goracle.Trace, expected bool) *goracle.Violation {
			return goracle.Differs("a", "l", tr[len(tr)-1].Value, any(expected))
		},
	}
}

// held is a driver error whose text needs the lock that TestHeld's shrink
// holds while it yields a child.
type held struct{ mu *sync.Mutex }

func (e held) Error() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return "held"
}

// TestHeld's smaller history fails the same way, and the shrink renders
// that failure once the iterator has returned, so the unit does not hang.
func TestHeld(t *testing.T) {
	var mu sync.Mutex
	p := below("held", 1, goracle.Generated[int]{
		Arbitrary: gen.Custom(
			func(*rand.Rand) int { return 10 },
			func(v int) iter.Seq[int] {
				return func(yield func(int) bool) {
					mu.Lock()
					defer mu.Unlock()
					if v == 10 {
						yield(5)
					}
				}
			},
			func(int) bool { return true }),
		Runs: 1, FixedSeeds: []uint64{1},
	})
	p.Driver = func(context.Context, int, goracle.Observe) error {
		fmt.Println("driver called")
		return held{&mu}
	}
	goracle.Run(t, p)
}

func TestBroken(t *testing.T) {
	goracle.Run(t, below("broken", 1, goracle.Generated[int]{
		Arbitrary: gen.Custom(
			func(*rand.Rand) int { return 10 },
			func(v int) iter.Seq[int] {
				return func(yield func(int) bool) {
					if v == 5 {
						panic("no shrink below 5")
					}
					yield(5)
				}
			},
			func(int) bool { return true }),
		Runs: 1, FixedSeeds: []uint64{1},
	}))
}

func TestRejected(t *testing.T) {
	p := below("rejected", 0, goracle.Generated[int]{
		Arbitrary: gen.Custom(
			func(*rand.Rand) int { return 10 },
			func(v int) iter.Seq[int] {
				return func(yield func(int) bool) {
					if v == 10 {
						_ = yield(1) && yield(2) && yield(3) && yield(4) && yield(5)
					}
				}
			},
			func(int) bool { return true }),
		Runs: 1, FixedSeeds: []uint64{1},
	})
	p.Driver = func(_ context.Context, h int, observe goracle.Observe) error {
		fmt.Println("driver called")
		switch h {
		case 1, 5:
			return fmt.Errorf("driver cannot take %d", h)
		case 3:
			observe("a", func() {})
		default:
			observe("a", h)
		}
		return nil
	}
	p.Check = func(h int, _ goracle.Trace, _ bool) *goracle.Violation {
		if h == 4 {
			return goracle.Differs("a", "m", h, 0)
		}
		return goracle.Differs("a", "l", h >= 4, false)
	}
	goracle.Run(t, p)
}

// TestFirst fails every history above 0, and each shrinks by one.
func TestFirst(t *testing.T) {
	goracle.Run(t, below("first", 1, goracle.Generated[int]{
		Arbitrary: gen.Custom(
			func(*rand.Rand) int { return 10 },
			func(v int) iter.Seq[int] { return func(yield func(int) bool) { yield(v - 1) } },
			func(int) bool { return true }),
		Runs: 1, FixedSeeds: []uint64{1},
	}))
}

// Package clock holds controlled clocks whose callbacks call t.Fatal, for
// the runner's own tests to run in a child go test.
package clock

import (
	"context"
	"testing"

	"github.com/chrisprijic/goracle"
)

// stop runs one history whose driver calls t.Fatal inside UseClock, after
// the scope's budget when late is set.
func stop(t *testing.T, late bool) error {
	p := goracle.Property[int, goracle.Trace]{
		ID:        "stop",
		Histories: goracle.Enumerated[int]{Cases: []int{0}},
		Model:     func(int, goracle.Trace) goracle.Trace { return nil },
		Driver: func(ctx context.Context, _ int, _ goracle.Observe) error {
			return goracle.UseClock(ctx, goracle.ClockOptions{}, func(ctx context.Context) error {
				if late {
					<-ctx.Done()
				}
				t.Fatal("stopped inside the clock")
				return nil
			})
		},
		Check: goracle.Exact[int],
	}
	return p.RunOne(t, 0)
}

func TestStopBeforeBudget(t *testing.T) { t.Log(stop(t, false)) }

func TestStopAfterBudget(t *testing.T) { t.Log(stop(t, true)) }

func TestStopInClockTest(t *testing.T) {
	err := goracle.ClockTest(t, goracle.ClockOptions{}, func(context.Context) error {
		t.Fatal("stopped inside the clock")
		return nil
	})
	t.Log("ClockTest returned", err)
}

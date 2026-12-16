package goracle_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/probe"
)

func TestObserveAndReportFromManyGoroutines(t *testing.T) {
	p := prop()
	p.Driver = func(ctx context.Context, _ int, observe goracle.Observe) error {
		var wg sync.WaitGroup
		for g := range 8 {
			wg.Go(func() {
				for i := range 100 {
					observe(fmt.Sprint(g), i)
					probe.Report(ctx, "p#q", i == 99)
				}
			})
		}
		wg.Wait()
		return nil
	}
	p.Check = func(_ int, tr goracle.Trace, _ goracle.Trace) *goracle.Violation {
		if len(tr) != 800 {
			return &goracle.Violation{Checkpoint: "count", Difference: fmt.Sprint(len(tr))}
		}
		return nil
	}
	if err := p.RunOne(t, 0); err != nil {
		t.Fatal(err)
	}
}

func TestObserveRecordsACopyOfADataHistory(t *testing.T) {
	p := goracle.Property[[]int, goracle.Trace]{
		ID:        "slice",
		Histories: goracle.Enumerated[[]int]{Cases: [][]int{{1}}},
		Model: func([]int, goracle.Trace) goracle.Trace {
			return goracle.Trace{{Checkpoint: "before", Value: []int{1}}}
		},
		Driver: func(_ context.Context, h []int, observe goracle.Observe) error {
			observe("before", h)
			h[0] = 5
			return nil
		},
		Check: goracle.Exact[[]int],
	}
	input := []int{1}
	if err := p.RunOne(t, input); err != nil || input[0] != 1 {
		t.Fatalf("input %v: %v", input, err)
	}
}

// The unit ends inside a controlled clock and the calls come after that
// clock has ended.
func TestObserveAfterTheDriverReturnedPanics(t *testing.T) {
	p := prop()
	var observe goracle.Observe
	var ctx context.Context
	p.Driver = func(c context.Context, _ int, o goracle.Observe) error {
		ctx, observe = c, o
		return nil
	}
	synctest.Test(t, func(t *testing.T) {
		if err := p.RunOne(t, 0); err != nil {
			t.Fatal(err)
		}
	})
	for name, late := range map[string]func(){
		"observe":      func() { observe("x", 1) },
		"probe.Report": func() { probe.Report(ctx, "p#q", true) },
	} {
		func() {
			defer func() {
				if r := recover(); !strings.Contains(fmt.Sprint(r), name+" was called after the driver returned") {
					t.Errorf("a late %s: got %v, want a panic", name, r)
				}
			}()
			late()
		}()
	}
}

// A driver that returns as soon as its context is cancelled may return
// before the deadline's notice prints, so the timeout itself names the
// history. Calls after the timeout are ignored, also once the controlled
// clock that the unit ran on has ended.
func TestRunOneCancelsTheDriverAtTheTimeoutAndDiscardsItsResult(t *testing.T) {
	var observe goracle.Observe
	var ctx context.Context
	synctest.Test(t, func(t *testing.T) {
		p := prop()
		p.Timeout = time.Second
		p.Driver = func(c context.Context, _ int, o goracle.Observe) error {
			ctx, observe = c, o
			<-c.Done()
			o("after the deadline", 1)
			return nil
		}
		p.Check = func(int, goracle.Trace, goracle.Trace) *goracle.Violation {
			return &goracle.Violation{Checkpoint: "any"}
		}
		err := p.RunOne(t, 0)
		if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(ctx.Err(), context.DeadlineExceeded) || !strings.HasSuffix(err.Error(), "\nHistory: 0") {
			t.Fatalf("got %v with the driver's context at %v, want the timeout naming history 0", err, ctx.Err())
		}
	})
	observe("late", 1)
	probe.Report(ctx, "p#q", true)
}

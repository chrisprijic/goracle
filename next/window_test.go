package goracle_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	goracle "github.com/chrisprijic/goracle/next"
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

func TestObserveAfterTheDriverReturnedPanics(t *testing.T) {
	p := prop()
	var observe goracle.Observe
	var ctx context.Context
	p.Driver = func(c context.Context, _ int, o goracle.Observe) error {
		ctx, observe = c, o
		return nil
	}
	if err := p.RunOne(t, 0); err != nil {
		t.Fatal(err)
	}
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

func TestRunOneCancelsTheDriverAtTheTimeoutAndDiscardsItsResult(t *testing.T) {
	p := prop()
	p.Timeout = 20 * time.Millisecond
	var observe goracle.Observe
	var ctx context.Context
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
	if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("got %v with the driver's context at %v, want the timeout", err, ctx.Err())
	}
	observe("late", 1)
	probe.Report(ctx, "p#q", true)
}

package goracle_test

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

// second is the budget of most scopes below.
var second = goracle.ClockOptions{MaxTime: time.Second}

// spin waits on a ticker until its context ends, as work that never goes
// quiet does.
func spin(ctx context.Context) error {
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

// passing is a check that accepts every trace.
func passing(int, goracle.Trace, goracle.Trace) *goracle.Violation { return nil }

// boundedClock reports whether err is the clock's own violation, naming
// budget.
func boundedClock(err error, budget string) bool {
	var v *goracle.ViolationError
	return errors.As(err, &v) && v.Violation.Checkpoint == "clock" && v.Violation.Law == "bounded clock" &&
		strings.Contains(v.Violation.Difference, "passed "+budget+" of virtual time in one history")
}

func TestClockCutKeepsAViolationRecordedBeforeIt(t *testing.T) {
	p := prop()
	p.Driver = func(ctx context.Context, _ int, observe goracle.Observe) error {
		return goracle.UseClock(ctx, second, func(ctx context.Context) error {
			observe("a", 1)
			time.Sleep(2 * time.Second)
			return ctx.Err()
		})
	}
	p.Check = func(_ int, tr goracle.Trace, _ goracle.Trace) *goracle.Violation {
		if len(tr) > 0 {
			return &goracle.Violation{Checkpoint: "a", Law: "no a", Difference: "a was recorded"}
		}
		return nil
	}
	var v *goracle.ViolationError
	if err := p.RunOne(t, 0); !errors.As(err, &v) || v.Violation.Law != "no a" || v.Violation.Cause != nil {
		t.Fatalf("got %v, want the violation at a with no cause", err)
	}
}

func TestClockCutFailsAQuietPrefixWithItsReach(t *testing.T) {
	p := prop()
	p.Histories = goracle.Enumerated[int]{Cases: []int{0}, States: []string{"early"}}
	p.Driver = func(ctx context.Context, _ int, observe goracle.Observe) error {
		return goracle.UseClock(ctx, second, func(ctx context.Context) error {
			observe("reach", "early")
			err := spin(ctx)
			observe("reach", "late")
			return err
		})
	}
	p.Check = passing
	if err := p.RunOne(t, 0); !boundedClock(err, "1s") {
		t.Fatalf("got %v, want bounded clock at 1s, with the undeclared state after the cut left out of reach", err)
	}
	p.Driver = func(ctx context.Context, _ int, observe goracle.Observe) error {
		return goracle.UseClock(ctx, second, func(ctx context.Context) error {
			observe("reach", "ghost")
			return spin(ctx)
		})
	}
	var r *goracle.ReachError
	if err := p.RunOne(t, 0); !errors.As(err, &r) || !slices.Equal(r.Undeclared, []string{"ghost"}) {
		t.Fatalf("got %v, want the undeclared state before the cut to outrank the clock", err)
	}
}

func TestClockCutFailsAModelThatPanicsOnThePrefix(t *testing.T) {
	p := prop()
	p.Model = func(int, goracle.Trace) goracle.Trace { panic("prefix") }
	p.Driver = func(ctx context.Context, _ int, observe goracle.Observe) error {
		return goracle.UseClock(ctx, second, func(ctx context.Context) error {
			observe("a", 1)
			_ = spin(ctx)
			observe("b", 2)
			return nil
		})
	}
	var m *goracle.ModelError
	if err := p.RunOne(t, 0); !errors.As(err, &m) || m.Cut != "a clock spin" || m.Observations != 1 || m.DriverError != nil {
		t.Fatalf("got %v, want a model error on one observation cut by the clock", err)
	}
}

// A cut after the last observation, with no driver error, shortens
// nothing, so a panic judging the whole trace is the check's own.
func TestClockCutThatShortensNothingLetsTheCheckPanicStand(t *testing.T) {
	p := prop()
	p.Driver = func(ctx context.Context, _ int, observe goracle.Observe) error {
		err := goracle.UseClock(ctx, second, func(ctx context.Context) error {
			observe("a", 1)
			return spin(ctx)
		})
		if _, ok := err.(*goracle.ClockError); !ok {
			t.Errorf("UseClock returned %v, want its overrun", err)
		}
		return nil
	}
	p.Check = func(int, goracle.Trace, goracle.Trace) *goracle.Violation { panic("check") }
	var e *goracle.PanicError
	if err := p.RunOne(t, 0); !errors.As(err, &e) || e.Phase != "check" {
		t.Fatalf("got %v, want the check's panic", err)
	}
}

func TestClockKeepsARealErrorJoinedWithItsCancellation(t *testing.T) {
	lost := errors.New("lost write")
	p := prop()
	var scoped error
	p.Driver = func(ctx context.Context, _ int, _ goracle.Observe) error {
		scoped = goracle.UseClock(ctx, second, func(ctx context.Context) error {
			<-ctx.Done()
			return errors.Join(ctx.Err(), lost)
		})
		return scoped
	}
	p.Check = passing
	err := p.RunOne(t, 0)
	var c *goracle.ClockError
	if !errors.As(scoped, &c) || !errors.Is(c.Later, lost) || !errors.Is(c.Later, context.Canceled) {
		t.Fatalf("UseClock returned %v, want Later to hold the whole join", scoped)
	}
	var v *goracle.ViolationError
	if !boundedClock(err, "1s") || !errors.As(err, &v) || v.Violation.Cause != c.Later {
		t.Fatalf("got %v, want bounded clock caused by the join", err)
	}
}

func TestClockScopesRunInTurnAndTheFirstCutCounts(t *testing.T) {
	p := prop()
	var next, third error
	p.Driver = func(ctx context.Context, _ int, observe goracle.Observe) error {
		_ = goracle.UseClock(ctx, second, func(ctx context.Context) error {
			observe("a", 1)
			return spin(ctx)
		})
		next = goracle.UseClock(ctx, goracle.ClockOptions{MaxTime: time.Hour}, func(context.Context) error {
			observe("b", 2)
			time.Sleep(time.Minute)
			return nil
		})
		third = goracle.UseClock(ctx, goracle.ClockOptions{MaxTime: time.Millisecond}, spin)
		return nil
	}
	p.Check = passing
	err := p.RunOne(t, 0)
	var c *goracle.ClockError
	if next != nil || !errors.As(third, &c) || c.MaxTime != time.Millisecond {
		t.Fatalf("second scope returned %v and third %v, want nil and the third's own overrun", next, third)
	}
	if !boundedClock(err, "1s") {
		t.Fatalf("got %v, want bounded clock at the first scope's 1s", err)
	}
}

// A worker started before UseClock observes during the scope and after
// the overrun. Observe reads no clock, so nothing outside the bubble
// touches the bubble. The driver's own observations at 0, 400 and 800 ms
// fall before the cut and the one at 1.2 s after it. Run with -race.
func TestClockLetsAnOutsideWorkerObserve(t *testing.T) {
	for range 50 {
		var before []int
		p := prop()
		p.Driver = func(ctx context.Context, _ int, observe goracle.Observe) error {
			first, stop := make(chan struct{}), make(chan struct{})
			var worker sync.WaitGroup
			worker.Go(func() {
				observe("worker", 0)
				close(first)
				for {
					select {
					case <-stop:
						observe("worker", 1)
						return
					default:
						observe("worker", 0)
						runtime.Gosched()
					}
				}
			})
			err := goracle.UseClock(ctx, second, func(ctx context.Context) error {
				<-first // a channel outside the bubble: virtual time stands still
				for i := 0; ; i++ {
					observe("driver", i)
					if ctx.Err() != nil {
						return ctx.Err()
					}
					time.Sleep(400 * time.Millisecond)
				}
			})
			close(stop)
			worker.Wait()
			return err
		}
		p.Check = func(_ int, tr goracle.Trace, _ goracle.Trace) *goracle.Violation {
			before = goracle.Observed[int](tr, "driver")
			return nil
		}
		if err := p.RunOne(t, 0); !boundedClock(err, "1s") || !slices.Equal(before, []int{0, 1, 2}) {
			t.Fatalf("got %v with %v before the cut, want bounded clock after driver 0 to 2", err, before)
		}
	}
}

func TestClockRefusesANestedScope(t *testing.T) {
	p := prop()
	var nested error
	p.Driver = func(ctx context.Context, _ int, observe goracle.Observe) error {
		return goracle.UseClock(ctx, goracle.ClockOptions{}, func(ctx context.Context) error {
			nested = goracle.UseClock(ctx, goracle.ClockOptions{}, func(context.Context) error { return nil })
			observe("after", 1)
			return nil
		})
	}
	p.Check = func(_ int, tr goracle.Trace, _ goracle.Trace) *goracle.Violation {
		return goracle.Differs("after", "the outer scope continues", len(tr), 1)
	}
	if err := p.RunOne(t, 0); err != nil || nested == nil || !strings.Contains(nested.Error(), "another controlled clock") {
		t.Fatalf("got %v with the nested scope's %v, want the nested scope refused and the outer one passing", err, nested)
	}
}

// A wait on the driver's context inside the clock stops virtual time, so
// the clock never reaches its budget and the unit times out. The failure
// says that a clock was running then.
func TestClockAtTheTimeoutIsNamed(t *testing.T) {
	p := prop()
	p.Timeout = 100 * time.Millisecond
	p.Driver = func(ctx context.Context, _ int, _ goracle.Observe) error {
		return goracle.UseClock(ctx, goracle.ClockOptions{}, func(context.Context) error {
			<-ctx.Done()
			return nil
		})
	}
	p.Check = passing
	if err := p.RunOne(t, 0); !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "A controlled clock was running at the deadline") {
		t.Fatalf("got %v, want a timeout that names the clock", err)
	}
}

// Only the context f receives reaches the bubble. While UseClock runs,
// Settled and ScheduleFrom refuse the driver's context, which would never
// settle it, and once it returned ScheduleFrom takes that context as no
// clock. Settled refuses a context on no clock.
func TestClockRefusesAContextOutsideItsBubble(t *testing.T) {
	p := prop()
	var inside []error
	p.Driver = func(ctx context.Context, _ int, _ goracle.Observe) error {
		for _, call := range []func(){
			func() { goracle.ScheduleFrom(ctx, nil) },
			func() { goracle.Settled(ctx, nil) },
		} {
			inside = append(inside, goracle.UseClock(ctx, goracle.ClockOptions{}, func(context.Context) error {
				call()
				return nil
			}))
		}
		goracle.ScheduleFrom(ctx, nil)
		return nil
	}
	p.Check = passing
	if err := p.RunOne(t, 0); err != nil {
		t.Fatal(err)
	}
	for _, err := range inside {
		if e, ok := errors.AsType[*goracle.PanicError](err); !ok || !strings.Contains(fmt.Sprint(e.Value), "Pass the context UseClock passed to f") {
			t.Errorf("got %v, want a panic that names the context to pass", err)
		}
	}
	defer func() {
		if r := recover(); !strings.Contains(fmt.Sprint(r), "on which no controlled clock runs") {
			t.Errorf("Settled on no clock panicked with %v", r)
		}
	}()
	goracle.Settled(context.Background(), nil)
}

// The bubble keeps the driver's values but not its cancellation: a
// cancellation from outside would close a channel of the bubble from
// outside it, which the runtime ends the process for.
func TestClockIgnoresTheDriversCancellation(t *testing.T) {
	p := prop()
	var seen error
	p.Driver = func(ctx context.Context, _ int, _ goracle.Observe) error {
		outer, cancel := context.WithCancel(ctx)
		inside, canceled := make(chan struct{}), make(chan struct{})
		go func() { <-inside; cancel(); close(canceled) }()
		return goracle.UseClock(outer, goracle.ClockOptions{}, func(ctx context.Context) error {
			close(inside)
			<-canceled
			seen = ctx.Err()
			return nil
		})
	}
	p.Check = passing
	if err := p.RunOne(t, 0); err != nil || seen != nil {
		t.Fatalf("got %v with the bubble's context at %v, want a pass that never saw the cancel", err, seen)
	}
}

// The budget is inclusive: a timer at exactly MaxTime runs in budget, and
// so does work that waits at MaxTime, from two goroutines and through a
// task that schedules another. Work one nanosecond later falls after the
// cut.
func TestClockBudgetIsInclusive(t *testing.T) {
	for range 1000 {
		err := goracle.ClockTest(t, second, func(context.Context) error {
			done := make(chan struct{})
			time.AfterFunc(time.Second, func() { close(done) })
			<-done
			return nil
		})
		if err != nil {
			t.Fatalf("work at exactly MaxTime returned %v", err)
		}
	}
	var before goracle.Trace
	p := prop()
	p.Driver = func(ctx context.Context, _ int, observe goracle.Observe) error {
		return goracle.UseClock(ctx, second, func(ctx context.Context) error {
			s := goracle.ScheduleFrom(ctx, nil)
			s.Schedule(func() { s.Schedule(func() {}, "", "") }, "", "")
			var worker sync.WaitGroup
			worker.Go(func() {
				time.Sleep(time.Second)
				goracle.Settled(ctx, nil)
			})
			time.Sleep(time.Second)
			s.WaitIdle()
			worker.Wait()
			observe("released", len(s.Released()))
			time.Sleep(time.Nanosecond)
			observe("late", 1)
			return nil
		})
	}
	p.Check = func(_ int, tr goracle.Trace, _ goracle.Trace) *goracle.Violation {
		before = tr
		return nil
	}
	for range 1000 {
		if err := p.RunOne(t, 0); !boundedClock(err, "1s") || len(before) != 1 || before[0] != (goracle.Observation{Checkpoint: "released", Value: 2}) {
			t.Fatalf("got %v with %v before the cut, want both releases at MaxTime in budget", err, before)
		}
	}
}

func TestClockTestReturnsItsOverrun(t *testing.T) {
	err := goracle.ClockTest(t, goracle.ClockOptions{MaxTime: time.Minute}, spin)
	var c *goracle.ClockError
	if !errors.As(err, &c) || c.MaxTime != time.Minute || c.Later != nil {
		t.Fatalf("got %v, want *ClockError{MaxTime: 1m}", err)
	}
	err = goracle.ClockTest(t, goracle.ClockOptions{MaxTime: -1}, func(context.Context) error {
		t.Error("a negative budget ran")
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "MaxTime is -1ns") {
		t.Fatalf("got %v, want the negative budget refused", err)
	}
}

func TestClockRecoversAPanicWithItsStack(t *testing.T) {
	err := goracle.ClockTest(t, goracle.ClockOptions{}, func(context.Context) error { panic("inside") })
	var e *goracle.PanicError
	if !errors.As(err, &e) || e.Phase != "clock" || e.Value != "inside" || !strings.Contains(string(e.Stack), "TestClockRecoversAPanicWithItsStack") {
		t.Fatalf("got %v, want the panic with the callback's stack", err)
	}
}

func TestClockReportsADeadlock(t *testing.T) {
	err := goracle.ClockTest(t, second, func(context.Context) error {
		<-make(chan struct{})
		return nil
	})
	var d *goracle.ClockDeadlockError
	if !errors.As(err, &d) || !strings.Contains(err.Error(), "all goroutines in bubble are blocked") {
		t.Fatalf("got %v, want the runtime's deadlock", err)
	}
	err = goracle.ClockTest(t, second, func(context.Context) error {
		go func() { <-make(chan struct{}) }()
		return nil
	})
	if !errors.As(err, &d) || !strings.Contains(err.Error(), "remain. The callback must join every goroutine it starts") {
		t.Fatalf("got %v, want a leaked goroutine to read as one", err)
	}
}

// Settled reads done once everything that needs no time has run.
func TestSettledWaitsForWorkThatNeedsNoTime(t *testing.T) {
	err := goracle.ClockTest(t, goracle.ClockOptions{}, func(ctx context.Context) error {
		done := make(chan struct{})
		go func() { close(done) }()
		if !goracle.Settled(ctx, done) {
			t.Error("work that needs no time did not settle")
		}
		late := make(chan struct{})
		time.AfterFunc(time.Second, func() { close(late) })
		if goracle.Settled(ctx, late) {
			t.Error("work that needs a timer settled before time passed")
		}
		<-late
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

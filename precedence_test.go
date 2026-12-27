package goracle_test

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
	"github.com/chrisprijic/goracle/internal/data"
	"github.com/chrisprijic/goracle/probe"
)

// prop is a one-case property whose driver records nothing, whose model
// owes nothing and whose check passes, for each test to change.
func prop() goracle.Property[int, goracle.Trace] {
	return goracle.Property[int, goracle.Trace]{
		ID:        "p",
		Histories: goracle.Enumerated[int]{Cases: []int{0}},
		Model:     func(int, goracle.Trace) goracle.Trace { return nil },
		Driver:    func(context.Context, int, goracle.Observe) error { return nil },
		Check:     goracle.Exact[int],
	}
}

// deep nests n slices.
func deep(n int) any {
	var v any
	for range n {
		v = []any{v}
	}
	return v
}

func TestRunOneFailsAResolvePanicBeforeTheDriverRuns(t *testing.T) {
	p := prop()
	p.Resolve = func(int) int { panic("bad plan") }
	p.Driver = func(context.Context, int, goracle.Observe) error {
		t.Error("the driver ran")
		return nil
	}
	var e *goracle.PanicError
	if err := p.RunOne(t, 0); !errors.As(err, &e) || e.Phase != "resolve" || e.Value != "bad plan" || !strings.Contains(string(e.Stack), "TestRunOneFailsAResolvePanic") {
		t.Fatalf("got %v, want the resolve panic with its stack", err)
	}
}

func TestRunOneFailsTheFirstObservationOutsideTheData(t *testing.T) {
	p := prop()
	p.Driver = func(_ context.Context, _ int, observe goracle.Observe) error {
		observe("x", make(chan int))
		observe("y", 1)
		return errors.New("the driver failed too")
	}
	p.Check = func(int, goracle.Trace, goracle.Trace) *goracle.Violation {
		t.Error("the check ran")
		return nil
	}
	var e *goracle.DataError
	if err := p.RunOne(t, 0); !errors.As(err, &e) || e.Path != `observation 0 ("x")` {
		t.Fatalf("got %v, want a data error at observation 0", err)
	}
}

func TestRunOneFailsAValuePastTheEncodingLimitAsTheFramework(t *testing.T) {
	observed := prop()
	observed.Driver = func(_ context.Context, _ int, observe goracle.Observe) error {
		observe("x", deep(10002))
		return nil
	}
	owed := prop()
	owed.Driver = func(_ context.Context, _ int, observe goracle.Observe) error {
		observe("x", deep(1))
		return nil
	}
	owed.Model = func(int, goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "x", Value: deep(10002)}} }
	dropped := prop()
	dropped.Driver = func(_ context.Context, _ int, observe goracle.Observe) error {
		observe("x", deep(10002))
		return errors.New("connection reset")
	}
	for name, p := range map[string]goracle.Property[int, goracle.Trace]{"observed": observed, "owed": owed, "observed, then the driver fails": dropped} {
		err := p.RunOne(t, 0)
		var v *goracle.ViolationError
		var d *goracle.DataError
		if !errors.Is(err, data.ErrLimit) || errors.As(err, &v) || errors.As(err, &d) {
			t.Errorf("%s: got %v, want the encoding limit", name, err)
		}
	}
	generated := goracle.Property[any, goracle.Trace]{
		ID:        "p",
		Histories: goracle.Generated[any]{Arbitrary: gen.Constant[any](nil)},
		Model:     func(any, goracle.Trace) goracle.Trace { return nil },
		Driver: func(context.Context, any, goracle.Observe) error {
			t.Error("the driver ran on a generated history past the encoding limit")
			return nil
		},
		Check: goracle.Exact[any],
	}
	if err := generated.RunOne(t, deep(10002)); !errors.Is(err, data.ErrLimit) {
		t.Errorf("generated: got %v, want the encoding limit", err)
	}
}

// A driver that fails leaves half a trace. What the callbacks then make of it
// must not hide why it failed.
func TestRunOneKeepsTheDriversErrorOverTheEncodingLimit(t *testing.T) {
	reset := errors.New("connection reset")
	fails := prop()
	fails.Driver = func(_ context.Context, _ int, observe goracle.Observe) error {
		observe("x", 1)
		return reset
	}
	tooDeep := func() *goracle.Violation { return goracle.Differs("x", "x", deep(10002), deep(10002)) }

	fails.Check = func(int, goracle.Trace, goracle.Trace) *goracle.Violation { return tooDeep() }
	if err := fails.RunOne(t, 0); err != reset {
		t.Errorf("in the check: got %v, want the driver's error", err)
	}
	predicts := fails
	predicts.Check = goracle.Exact[int]
	predicts.Model = func(_ int, tr goracle.Trace) goracle.Trace { return tr }
	predicts.Histories = goracle.Generated[int]{Arbitrary: gen.Integer(0, 3), States: []goracle.State{{Name: "s", Probe: "p#s"}}}
	predicts.Predict = func(int) map[string]bool { tooDeep(); return nil }
	if err := predicts.RunOne(t, 0); err != reset {
		t.Errorf("in Predict: got %v, want the driver's error", err)
	}
	fails.Model = func(int, goracle.Trace) goracle.Trace { tooDeep(); return nil }
	var e *goracle.ModelError
	if err := fails.RunOne(t, 0); !errors.As(err, &e) || e.DriverError != reset || !errors.Is(e.Cause, data.ErrLimit) {
		t.Errorf("in the model: got %v, want a model error over the driver's error", err)
	}
}

// Past its Timeout a unit starts no callback. Each run makes one callback
// return after the Timeout and expects none of the later ones to start.
func TestRunOneStartsNoCallbackPastTheTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		order := []string{"resolve", "driver", "model", "check", "predict", "reached"}
		for i, slow := range order[:len(order)-1] {
			var ran []string
			call := func(phase string) {
				ran = append(ran, phase)
				if phase == slow {
					time.Sleep(2 * time.Second)
				}
			}
			p := prop()
			p.Timeout = time.Second
			p.Histories = goracle.Generated[int]{Arbitrary: gen.Integer(0, 3), States: []goracle.State{{Name: "s", Probe: "p#s"}}}
			p.Resolve = func(h int) int { call("resolve"); return h }
			p.Driver = func(context.Context, int, goracle.Observe) error { call("driver"); return nil }
			p.Model = func(int, goracle.Trace) goracle.Trace { call("model"); return nil }
			p.Check = func(int, goracle.Trace, goracle.Trace) *goracle.Violation { call("check"); return nil }
			p.Predict = func(int) map[string]bool { call("predict"); return nil }
			p.Reached = func(int, goracle.Trace, goracle.Trace) []string { call("reached"); return nil }
			if err := p.RunOne(t, 0); !errors.Is(err, context.DeadlineExceeded) || !slices.Equal(ran, order[:i+1]) {
				t.Errorf("%s past the Timeout: got %v after %v, want the timeout after %v", slow, err, ran, order[:i+1])
			}
		}
	})
}

func TestRunOneFailsAModelThatRejectsATraceCutShort(t *testing.T) {
	p := prop()
	cause := errors.New("connection reset")
	p.Driver = func(_ context.Context, _ int, observe goracle.Observe) error {
		observe("a", 1)
		return cause
	}
	p.Model = func(_ int, tr goracle.Trace) goracle.Trace { return goracle.Trace{tr[0], tr[1]} }
	var e *goracle.ModelError
	var panicked *goracle.PanicError
	err := p.RunOne(t, 0)
	if !errors.As(err, &e) || e.Cut != "a driver error" || e.Observations != 1 || !errors.Is(err, cause) || !errors.As(err, &panicked) || panicked.Phase != "model" {
		t.Fatalf("got %v, want a model error over the driver's error", err)
	}
}

func TestRunOneReturnsADriverErrorOfAnyTypeAsTheDriversError(t *testing.T) {
	p := prop()
	returned := &goracle.ModelError{Cut: "the driver's own"}
	p.Driver = func(_ context.Context, _ int, observe goracle.Observe) error {
		observe("a", 1)
		return returned
	}
	p.Check = func(int, goracle.Trace, goracle.Trace) *goracle.Violation {
		return &goracle.Violation{Checkpoint: "never recorded"}
	}
	if err := p.RunOne(t, 0); err != error(returned) {
		t.Fatalf("got %v, want the driver's error itself", err)
	}
}

// A driver that calls t.Fatal or a require helper ends through
// runtime.Goexit. Its partial trace, which Exact would read as a missing
// observation, must not pass for a whole one.
func TestRunOneFailsADriverThatEndsThroughGoexit(t *testing.T) {
	p := prop()
	p.Driver = func(_ context.Context, _ int, observe goracle.Observe) error {
		observe("a", 1)
		runtime.Goexit()
		return nil
	}
	p.Model = func(int, goracle.Trace) goracle.Trace {
		return goracle.Trace{{Checkpoint: "a", Value: 1}, {Checkpoint: "b", Value: 2}}
	}
	err := p.RunOne(t, 0)
	var v *goracle.ViolationError
	if err == nil || errors.As(err, &v) || !strings.Contains(err.Error(), "runtime.Goexit") || !strings.Contains(err.Error(), "returning an error") {
		t.Fatalf("got %v, want a driver error that names runtime.Goexit and says to return an error", err)
	}
}

func TestRunOneFailsAStateOutsideTheDeclaredDomainBeforeTheVerdict(t *testing.T) {
	p := prop()
	p.Histories = goracle.Enumerated[int]{Cases: []int{0}, States: []string{"a"}}
	p.Driver = func(_ context.Context, _ int, observe goracle.Observe) error {
		for _, s := range []string{"ghost", "a", "zombie", "ghost"} {
			observe("reach", s)
		}
		return nil
	}
	var e *goracle.ReachError
	err := p.RunOne(t, 0)
	if !errors.As(err, &e) || strings.Join(e.Undeclared, " ") != "ghost zombie" || e.History != "0" {
		t.Fatalf("got %v, want ghost and zombie undeclared", err)
	}
}

func TestRunOneJudgesAProbeAgainstPredict(t *testing.T) {
	p := prop()
	p.Histories = goracle.Generated[int]{Arbitrary: gen.Integer(0, 3), States: []goracle.State{{Name: "s", Probe: "shop#discount"}}}
	p.Predict = func(h int) map[string]bool { return map[string]bool{"s": h != 2} }
	p.Driver = func(ctx context.Context, h int, _ goracle.Observe) error {
		if h > 0 {
			probe.Report(ctx, "shop#discount", h > 1)
		}
		return nil
	}
	for h, want := range []string{
		`the model predicts that this history enters "s", but probe shop#discount was never reached`,
		`the model predicts that this history enters "s", but probe shop#discount was reached with a false condition`,
		`probe shop#discount was entered, but the model predicts that this history does not enter "s"`,
		"",
	} {
		err := p.RunOne(t, h)
		var v *goracle.ViolationError
		switch {
		case want == "" && err != nil:
			t.Errorf("history %d: got %v, want a pass", h, err)
		case want != "" && (!errors.As(err, &v) || v.Violation.Checkpoint != "states" || v.Violation.Law != "reach agreement" || v.Violation.Difference != want):
			t.Errorf("history %d: got %v, want %q", h, err, want)
		}
	}
}

// Each callback gets what it is owed: a panic in the driver or in Predict
// fails the history, a probe once entered stays entered, a model that edits
// its trace does not change the trace the check reads, and the runner does
// not change the violation a check returns.
func TestRunOneGuardsEachCallback(t *testing.T) {
	var e *goracle.PanicError
	crashes := prop()
	crashes.Driver = func(context.Context, int, goracle.Observe) error { panic("driver down") }
	if err := crashes.RunOne(t, 0); !errors.As(err, &e) || e.Phase != "driver" {
		t.Errorf("a driver panic: got %v", err)
	}

	bound := prop()
	bound.Histories = goracle.Generated[int]{Arbitrary: gen.Integer(0, 3), States: []goracle.State{{Name: "s", Probe: "p#s"}}}
	bound.Driver = func(ctx context.Context, _ int, _ goracle.Observe) error {
		probe.Report(ctx, "p#s", true)
		probe.Report(ctx, "p#s", false)
		return nil
	}
	bound.Predict = func(int) map[string]bool { return map[string]bool{"s": true} }
	if err := bound.RunOne(t, 0); err != nil {
		t.Errorf("a probe entered once: got %v, want a pass", err)
	}
	bound.Predict = func(int) map[string]bool { panic("no prediction") }
	if err := bound.RunOne(t, 0); !errors.As(err, &e) || e.Phase != "predict" {
		t.Errorf("a Predict panic: got %v", err)
	}

	edits := prop()
	edits.Driver = func(_ context.Context, _ int, observe goracle.Observe) error {
		observe("a", []int{1})
		return nil
	}
	edits.Model = func(_ int, tr goracle.Trace) goracle.Trace {
		tr[0].Value.([]int)[0] = 9
		tr[0].Checkpoint = "edited"
		return nil
	}
	edits.Check = func(_ int, tr goracle.Trace, _ goracle.Trace) *goracle.Violation {
		return goracle.Differs("a", "l", tr, goracle.Trace{{Checkpoint: "a", Value: []int{1}}})
	}
	if err := edits.RunOne(t, 0); err != nil {
		t.Errorf("a model that edits its trace: got %v, want the check to read the recorded trace", err)
	}

	shared := &goracle.Violation{Checkpoint: "a", Difference: "wrong"}
	fails := prop()
	fails.Driver = func(_ context.Context, _ int, observe goracle.Observe) error {
		observe("a", 1)
		return errors.New("connection reset")
	}
	fails.Check = func(int, goracle.Trace, goracle.Trace) *goracle.Violation { return shared }
	var broken *goracle.ViolationError
	if err := fails.RunOne(t, 0); !errors.As(err, &broken) || shared.Cause != nil || shared.Law != "" {
		t.Errorf("a violation the check keeps: got %v, and the check's own is now %+v", err, shared)
	}
}

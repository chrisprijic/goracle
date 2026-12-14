package goracle

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"sync"
	"testing"
	"time"
)

// ProbeCases selects the two clean histories used for forced probe controls.
// Omit Entered if exactly one construction names the state.
type ProbeCases struct{ Entered, NotEntered string }

type probeKey struct{}
type probeWindow struct {
	sync.Mutex
	closed bool
	calls  map[string]bool
}

func (r *Recorder[V]) Context() context.Context { return r.ctx }

// Probe reports a production decision through the driver's context. Outside
// a recorded history it is inert. Join all work before the driver returns.
func Probe(ctx context.Context, name string, entered bool) {
	w, ok := ctx.Value(probeKey{}).(*probeWindow)
	if !ok {
		return
	}
	w.Lock()
	defer w.Unlock()
	if w.closed {
		panic(fmt.Sprintf("probe %q after the end of its history", name))
	}
	w.calls[name] = w.calls[name] || entered
}

func (p Property[H, V]) recorder(t *testing.T) *Recorder[V] {
	w := &probeWindow{calls: make(map[string]bool)}
	r := &Recorder[V]{t: t, states: map[string]bool{}, ctx: context.WithValue(context.Background(), probeKey{}, w),
		clock: NewClock(time.Unix(0, 0).UTC(), p.MaxTimers)}
	r.clock.onLimit = func() { r.cut = len(r.trace) }
	return r
}

func (r *Recorder[V]) finish() map[string]bool {
	w := r.ctx.Value(probeKey{}).(*probeWindow)
	w.Lock()
	defer w.Unlock()
	w.closed = true
	return w.calls
}

type forcedProbe struct {
	name    string
	entered bool
}

func (p Property[H, V]) probeStates() []string {
	names := make([]string, 0, len(p.Probes))
	for name := range p.Probes {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (p Property[H, V]) agreement(h H, o *outcome[V]) *Failure {
	if len(p.Probes) == 0 {
		return nil
	}
	input, err := snapshot(h)
	if err != nil {
		return failure(DataError, "prediction: %w", err)
	}
	prediction := p.Predict(input)
	for _, state := range p.probeStates() {
		name := p.Probes[state]
		expected, ok := prediction[state]
		if !ok {
			return failure(ModelError, "missing prediction for %q", state)
		}
		actual, called := o.Probes[name]
		if expected != actual {
			detail := fmt.Sprintf("%s: predicted %t, probe %s entered %t", state, expected, name, actual)
			if !called {
				detail += " (never reached)"
			}
			return &Failure{Kind: LawViolation, Violation: Violation{Law: "reach agreement", Checkpoint: "states", Difference: detail}}
		}
		delete(o.States, state)
		if actual {
			o.States[state] = true
		}
	}
	return nil
}

func (p Property[H, V]) controls(state string) (ProbeCases, error) {
	c, ok := p.ProbeHistories[state]
	if !ok {
		return c, nil
	}
	if c.NotEntered == "" {
		return c, fmt.Errorf("%q needs a NotEntered history", state)
	}
	if c.Entered == "" {
		for _, b := range p.Constructed {
			if slices.Contains(b.Enters, state) {
				if c.Entered != "" {
					return c, fmt.Errorf("ambiguous entered history for %q", state)
				}
				c.Entered = b.Name
			}
		}
	}
	if c.Entered == "" {
		return c, fmt.Errorf("missing entered history for %q", state)
	}
	return c, nil
}

func (p Property[H, V]) probeControl(t *testing.T, state string, entered bool) *Failure {
	bound, err := p.controls(state)
	if err != nil {
		return failure(CalibrationError, "%w", err)
	}
	name := bound.NotEntered
	if entered {
		name = bound.Entered
	}
	var candidates []example[H]
	if name != "" {
		candidates = append(candidates, p.calibrationCase(Calibration[H, V]{Name: "probe " + state, Case: name}))
	} else {
		candidates = p.candidates()
	}
	for _, e := range candidates {
		if e.failure != nil {
			return e.failure
		}
		clean := p.judge(t, e.history, e.enters, nil)
		if clean.failure != nil {
			return failure(CalibrationError, "%s clean control: %v", state, clean.failure)
		}
		if clean.States[state] != entered {
			continue
		}
		p.force = &forcedProbe{p.Probes[state], !entered}
		mutant := p.judge(t, e.history, nil, nil)
		f := mutant.failure
		if f == nil || f.Kind != LawViolation || f.Law != "reach agreement" {
			return failure(CalibrationError, "forced probe %s=%t did not break reach agreement", state, !entered)
		}
		return nil
	}
	return failure(CalibrationError, "no clean control for state %q entered=%t", state, entered)
}

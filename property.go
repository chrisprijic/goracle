// Package goracle checks production observations against independent models.
package goracle

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/chrisprijic/goracle/internal/data"
)

type Law struct {
	Name, Statement, Authority, Limits string
}

type Observation[V any] struct {
	Checkpoint string
	Value      V
}

type Trace[V any] []Observation[V]

// FixedHistory is a named regression and the states it must enter.
type FixedHistory[H any] struct {
	Name    string
	History H
	Enters  []string
}

type Construction[H any] struct {
	Name       string
	DrawnBases *int
	Build      func(H) H
	Enters     []string
}

type Driver[H, V any] func(H, *Recorder[V]) error

// Calibration checks that a law rejects a specific fault. History selects
// an enumerated label, fixed history or construction by name. Leave it
// empty to search for a witness.
// Supply exactly one of Corrupt or Driver.
type Calibration[H, V any] struct {
	Name, History, Law, Difference string
	Corrupt                        func(Trace[V]) Trace[V]
	Driver                         Driver[H, V]
	Pattern                        *regexp.Regexp
}

// Plan binds the model and driver to one resolution of a history. Build a
// fresh plan on each invocation and record only public facts in the trace.
type Plan[V any] struct {
	Driver func(*Recorder[V]) error
	Model  func(Trace[V]) Trace[V]
}

// Property describes a law over histories H and observable values V.
// Histories selects EnumeratedHistories or DiscoveryHistories. For Tape campaigns,
// supply Generate and optional Fixed regressions instead.
// Label names enumerated inputs and can override discovery regression names.
// Model predictions are compared in order by default. Alternatively, Relation
// judges exactly two recorded outcomes from related histories.
type Property[H, V any] struct {
	ID                string
	Label             func(H) string
	Law               Law
	Owns              []string
	Histories         Histories[H]
	Fixed             []FixedHistory[H]
	Generate          func(*Tape) H
	Runs              int
	Seeds             []uint64
	Constructed       []Construction[H]
	States, Measured  []string
	Model             func(H) Trace[V]
	Driver            Driver[H, V]
	Check             func(history H, got, want Trace[V]) *Violation
	Relation          func(history H, original, transformed Observation[V]) *Violation
	Calibrations      []Calibration[H, V]
	Resolve           func(H) Plan[V]
	ModelWithTrace    func(H, Trace[V]) Trace[V]
	Reached           func(H, Trace[V], Trace[V]) []string
	Probes            map[string]string
	Predict           func(H) map[string]bool
	ProbeHistories    map[string]ProbeHistories
	WorkRatio         float64
	Bases, DrawnBases int
	MaxTimers         int
	Timeout           time.Duration
	Shrink            func(H) []H
	Accepts           func(H) bool
}

type propertyRun[H, V any] struct {
	Property[H, V]
	historyPlan[H]
	States, Measured []string
	recordOnly       bool
	force            *forcedProbe
	mutant           Driver[H, V]
}

// Recorder belongs to one driver invocation. Record in order on one goroutine.
type Recorder[V any] struct {
	ctx    context.Context
	clock  *Clock
	cut    int
	trace  Trace[V]
	states map[string]bool
	err    error
}

// Observe snapshots a plain value before the driver can reuse it.
func (r *Recorder[V]) Observe(checkpoint string, value V) {
	if r.err != nil {
		return
	}
	if checkpoint == "" {
		r.err = fmt.Errorf("empty checkpoint")
		return
	}
	v, err := snapshot(value)
	if err != nil {
		r.err = fmt.Errorf("observation %q: %w", checkpoint, err)
		return
	}
	r.trace = append(r.trace, Observation[V]{checkpoint, v})
}

// Reach counts a state at most once per history.
func (r *Recorder[V]) Reach(state string) { r.states[state] = true }

func snapshot[T any](v T) (T, error) { return data.Clone(v) }

// Violation names the broken law and the observed checkpoint. An empty Law
// inherits the property's law. Return nil from Check to accept the history.
type Violation struct {
	Law, Checkpoint, Difference string
}

// Exact compares recorded checkpoints before checking for a missing tail.
func Exact[V any](got, want Trace[V]) *Violation {
	for i, actual := range got {
		if i >= len(want) {
			return &Violation{Checkpoint: actual.Checkpoint, Difference: fmt.Sprintf("unexpected observation %d: %s", i, display(actual))}
		}
		if !data.Equal(actual, want[i]) {
			return &Violation{Checkpoint: actual.Checkpoint, Difference: fmt.Sprintf("observation %d: got %s, want %s", i, display(actual), display(want[i]))}
		}
	}
	if len(got) < len(want) {
		return &Violation{Checkpoint: want[len(got)].Checkpoint, Difference: fmt.Sprintf("missing observation %d: %s", len(got), display(want[len(got)]))}
	}
	return nil
}

func display(v any) string { return data.Display(v) }

// Differs returns a violation when the two data values differ.
func Differs(checkpoint, law string, actual, expected any) *Violation {
	if data.Equal(actual, expected) {
		return nil
	}
	return &Violation{Checkpoint: checkpoint, Law: law, Difference: fmt.Sprintf("got %s, want %s", display(actual), display(expected))}
}

type FailureKind string

const (
	LawViolation     FailureKind = "violation"
	DriverError      FailureKind = "driver"
	ModelError       FailureKind = "model"
	CheckError       FailureKind = "check"
	DataError        FailureKind = "data"
	ReachError       FailureKind = "reach"
	GeneratorError   FailureKind = "generator"
	CalibrationError FailureKind = "calibration"
	Unstable         FailureKind = "unstable"
	TimeoutError     FailureKind = "timeout"
)

// Failure distinguishes a rejected observation from a broken oracle.
type Failure struct {
	Kind FailureKind
	Violation
	Cause error
}

func (f *Failure) Error() string {
	var msg strings.Builder
	fmt.Fprint(&msg, f.Kind)
	if f.Law != "" {
		fmt.Fprintf(&msg, " law %q at %q", f.Law, f.Checkpoint)
	}
	if f.Difference != "" {
		fmt.Fprint(&msg, ": ", f.Difference)
	}
	if f.Cause != nil {
		fmt.Fprint(&msg, ": ", f.Cause)
	}
	return msg.String()
}

func (f *Failure) Unwrap() error { return f.Cause }

func failure(kind FailureKind, format string, args ...any) *Failure {
	return &Failure{Kind: kind, Cause: fmt.Errorf(format, args...)}
}

type outcome[V any] struct {
	Trace   Trace[V]
	States  map[string]bool
	Probes  map[string]bool
	failure *Failure
}

func drive[H, V any](driver Driver[H, V], h H, r *Recorder[V]) (err error) {
	defer func() {
		if v := recover(); v != nil {
			if cut, ok := v.(error); ok && budgetFailure(cut) != nil {
				err = cut
				return
			}
			err = fmt.Errorf("panic: %v", v)
		}
	}()
	return driver(h, r)
}

// RunOne checks one history without running a campaign or calibrations.
func (prop Property[H, V]) RunOne(h H) error {
	p := prop.newRun()
	if err := p.validateLaw(); err != nil {
		return err
	}
	if f := p.runOne(h, nil, nil).failure; f != nil {
		return f
	}
	return nil
}

func (p propertyRun[H, V]) runOne(h H, enters []string, corrupt func(Trace[V]) Trace[V]) (o outcome[V]) {
	phase := DataError
	defer func() {
		if v := recover(); v != nil {
			o.failure = failure(phase, "panic: %v", v)
		}
	}()
	input, err := snapshot(h)
	if err != nil {
		o.failure = failure(DataError, "history: %w", err)
		return
	}
	r := p.recorder()
	var plan Plan[V]
	if p.Resolve != nil {
		phase = DriverError
		plan = p.Resolve(input)
		if plan.Driver == nil || plan.Model == nil {
			o.failure = failure(DriverError, "Resolve must supply a driver and model")
			return
		}
		p.Driver = func(_ H, r *Recorder[V]) error { return plan.Driver(r) }
	}
	if p.mutant != nil {
		p.Driver = p.mutant
	}
	driverErr := drive(p.Driver, input, r)
	o.Probes = r.finish()
	if p.force != nil {
		o.Probes[p.force.name] = p.force.entered
	}
	o.Trace, o.States = r.trace, r.states
	if r.clock.failure != nil {
		o.Trace = o.Trace[:r.cut]
		driverErr = r.clock.failure
	}
	if r.err != nil {
		o.failure = &Failure{Kind: DataError, Cause: r.err}
		return
	}
	if p.recordOnly {
		if driverErr != nil {
			if r.clock.failure != nil {
				o.failure = r.clock.failure
			} else {
				o.failure = &Failure{Kind: DriverError, Cause: driverErr}
			}
		}
		return
	}
	modelInput, err := snapshot(h)
	if err != nil {
		o.failure = failure(DataError, "model input: %w", err)
		return
	}
	phase = ModelError
	if corrupt != nil {
		phase = CalibrationError
		o.Trace = corrupt(o.Trace)
	}
	phase = ModelError
	var want Trace[V]
	if plan.Model != nil || p.ModelWithTrace != nil {
		trace, err := snapshot(o.Trace)
		if err != nil {
			o.failure = failure(DataError, "model trace: %w", err)
			return
		}
		if plan.Model != nil {
			want = plan.Model(trace)
		} else {
			want = p.ModelWithTrace(modelInput, trace)
		}
	} else if p.Model != nil {
		want = p.Model(modelInput)
	}
	if p.Reached == nil {
		for _, item := range o.Trace {
			if item.Checkpoint == "reach" {
				if state, ok := any(item.Value).(string); ok {
					o.States[state] = true
				}
			}
		}
	}
	if p.Reached != nil {
		trace, err := snapshot(o.Trace)
		if err != nil {
			o.failure = failure(DataError, "reach trace: %w", err)
			return
		}
		expected, err := snapshot(want)
		if err != nil {
			o.failure = failure(DataError, "reach expectation: %w", err)
			return
		}
		for _, s := range p.Reached(modelInput, trace, expected) {
			o.States[s] = true
		}
	}
	if driverErr != nil {
		want = want[:min(len(want), len(o.Trace))]
	}
	phase = CheckError
	var v *Violation
	if p.Check == nil && p.Relation == nil {
		v = Exact(o.Trace, want)
	} else {
		checkInput, err := snapshot(h)
		if err != nil {
			o.failure = failure(DataError, "check input: %w", err)
			return
		}
		got, err := snapshot(o.Trace)
		if err != nil {
			o.failure = failure(DataError, "trace: %w", err)
			return
		}
		switch {
		case p.Check != nil:
			v = p.Check(checkInput, got, want)
		case len(got) == 2:
			v = p.Relation(checkInput, got[0], got[1])
		case driverErr == nil:
			o.failure = failure(CheckError, "Relation requires two observations, got %d", len(got))
			return
		}
	}
	if v != nil && (v.Checkpoint == "" || v.Difference == "") {
		o.failure = failure(CheckError, "violation requires a checkpoint and difference")
		return
	}
	if v != nil && (driverErr == nil || slices.ContainsFunc(o.Trace, func(x Observation[V]) bool { return x.Checkpoint == v.Checkpoint })) {
		f := &Failure{Kind: LawViolation, Violation: *v, Cause: driverErr}
		if f.Law == "" {
			f.Law = p.Law.Name
		}
		o.failure = f
		return
	}
	if driverErr != nil {
		if r.clock.failure != nil {
			o.failure = r.clock.failure
			return
		}
		if f := budgetFailure(driverErr); f != nil {
			o.failure = f
			return
		}
		o.failure = &Failure{Kind: DriverError, Cause: driverErr}
		return
	}
	phase = ModelError
	if f := p.agreement(h, &o); f != nil {
		o.failure = f
		return
	}
	for state := range o.States {
		if !slices.Contains(p.States, state) && !slices.Contains(p.Measured, state) {
			o.failure = failure(ReachError, "undeclared state %q", state)
			return
		}
	}
	for _, state := range enters {
		if !o.States[state] {
			o.failure = failure(ReachError, "did not enter %q", state)
			return
		}
	}
	return
}

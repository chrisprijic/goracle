package goracle

import (
	"cmp"
	"context"
	"fmt"
	"reflect"
	"runtime/debug"
	"slices"

	"github.com/chrisprijic/goracle/internal/data"
)

// kind is what a history's first failure was. A shrink keeps it, so a
// smaller history that fails another way does not replace the failure.
// Kinds come from where a failure arose, never from an error's type: a
// driver that returns a *ModelError fails as setup. A violation's kind is
// "law:" and its law.
type kind string

const (
	kindSetup      kind = "setup"
	kindData       kind = "data"
	kindModel      kind = "model"
	kindUndeclared kind = "undeclared"
	// kindEnters is a built base that passed without entering a state its
	// construction names.
	kindEnters kind = "constructed-reach"
)

// sample is one history the runner holds.
type sample[H any] struct {
	value H
	// data says the value is in the data domain, so it is copied before
	// each Resolve. A generated draw that is not data is borrowed instead,
	// and read-only by contract.
	data bool
	// name is the history's name in messages, such as a case's label.
	name string
	// replay, when set, is the Replay line of the history, which the
	// deadline's notice prints.
	replay func() string
}

// text renders the history for a failure without calling its methods.
func (s sample[H]) text() string {
	if s.data {
		return data.Display(s.value)
	}
	return data.Inspect(s.value)
}

// describe is the history as a notice names it: its name, if it has one,
// its text, and its Replay line, if it has one.
func (s sample[H]) describe() string {
	d := s.text()
	if s.name != "" {
		d = s.name + " " + d
	}
	if s.replay != nil {
		d += "\n" + s.replay()
	}
	return d
}

// judged is what one execution decided before any caller's own checks: a
// framework failure and its kind, or a verdict, nil for a pass, and the
// states the history reached.
type judged struct {
	err     error
	kind    kind
	verdict *Violation
	reached reach
}

// reach is the states a history entered, each once: those that Reached or
// the trace names, in their order, then the probe-bound states that the
// model and the probe agree on, in table order. Upstream gets that order
// from a JavaScript Set, by deleting each probe-bound state and adding it
// again.
type reach []string

// exec resolves one history, records it with driver and the probe answer
// forced, if any, and judges the recording, ranked as upstream's runOne and
// judge rank it (oracle-property.ts lines 1605 to 1823): a resolve panic,
// then a latched observation, then the model, then a driver or callback
// error, then the verdict.
func (p *property[H, P, E]) exec(u *unitState, s sample[H], driver Driver[P], forced *forcedProbe) judged {
	u.histories++
	plan, err := p.plan(u, s)
	if err != nil {
		return judged{err: err, kind: kindSetup}
	}
	rec := record(u, driver, plan, forced, s.describe)
	if rec.err != nil {
		if _, ok := rec.err.(*DataError); ok {
			return judged{err: rec.err, kind: kindData}
		}
		return judged{err: rec.err, kind: kindSetup}
	}
	return p.judge(u, plan, rec)
}

// plan resolves a copy of a data history, or the borrowed history itself.
func (p *property[H, P, E]) plan(u *unitState, s sample[H]) (P, error) {
	return callback(u, "resolve", func() P {
		if s.data {
			return p.resolve(clone(s.value))
		}
		return p.resolve(s.value)
	})
}

// judge runs the model, the check and Predict once each, then reach and
// the probe agreement.
func (p *property[H, P, E]) judge(u *unitState, plan P, rec recording) judged {
	if rec.cut != nil {
		return p.clocked(u, plan, rec)
	}
	tr, driverErr := rec.trace, rec.driverErr
	expected, err := callback(u, "model", func() E { return p.spec.Model(plan, cloneTrace(tr)) })
	if err != nil {
		if _, panicked := err.(*PanicError); panicked && driverErr != nil {
			return judged{kind: kindModel, err: &ModelError{Cut: "a driver error", Observations: len(tr), Cause: err, DriverError: driverErr}}
		}
		return judged{kind: kindSetup, err: err}
	}
	v, err := callback(u, "check", func() *Violation { return p.spec.Check(plan, cloneTrace(tr), expected) })
	var predicted map[string]bool
	if err == nil && p.spec.Predict != nil {
		predicted, err = callback(u, "predict", func() map[string]bool { return p.spec.Predict(plan) })
	}
	if err != nil {
		// A trace cut short that the check cannot read leaves the driver's
		// error to decide; a codec limit is the framework's and stays.
		if _, panicked := err.(*PanicError); panicked && driverErr != nil {
			err = driverErr
		}
		return judged{kind: kindSetup, err: err}
	}
	if v != nil {
		c := *v
		c.Law = cmp.Or(c.Law, c.Checkpoint)
		v = &c
	}
	if driverErr != nil {
		if !recordedViolation(v, tr) {
			return judged{kind: kindSetup, err: driverErr}
		}
		v.Cause = driverErr
	}
	reached, err := callback(u, "reached", func() reach { return p.reach(plan, tr, expected) })
	if err != nil {
		return judged{kind: kindSetup, err: err}
	}
	for _, b := range p.probes {
		predicts := predicted[b.name]
		entered, called := rec.probes[b.probe]
		if predicts && entered {
			reached = append(reached, b.name)
		}
		if predicts == entered || v != nil {
			continue
		}
		difference := fmt.Sprintf("probe %s was entered, but the model predicts that this history does not enter %q", b.probe, b.name)
		if predicts {
			how := "was never reached"
			if called {
				how = "was reached with a false condition"
			}
			difference = fmt.Sprintf("the model predicts that this history enters %q, but probe %s %s", b.name, b.probe, how)
		}
		v = &Violation{Checkpoint: "states", Law: "reach agreement", Difference: difference}
	}
	return judged{verdict: v, reached: reached}
}

// recordedViolation reports whether v is a violation at a checkpoint that
// tr records, which a driver error or a clock cut after it cannot hide.
// Exact's report of a missing observation never is.
func recordedViolation(v *Violation, tr Trace) bool {
	return v != nil && !v.missing && slices.ContainsFunc(tr, func(o Observation) bool { return o.Checkpoint == v.Checkpoint })
}

// clocked judges a recording whose controlled clock passed its budget, as
// upstream judges a clock spin (oracle-property.ts lines 1621 to 1661). It
// judges the trace up to the cut with no driver error. The cut shortened
// the trace when anything followed it, an observation or a driver error.
// Then a model that panics on the prefix fails with a *ModelError, and a
// panic of the check, Predict or Reached leaves the clock to decide, with
// no reach. A violation at a checkpoint the prefix records decides, and
// otherwise law "bounded clock" at checkpoint "clock". The driver's error
// never decides. It becomes the Cause of what does.
func (p *property[H, P, E]) clocked(u *unitState, plan P, rec recording) judged {
	tr := rec.trace[:rec.cut.at]
	j := p.judge(u, plan, recording{trace: tr, probes: rec.probes})
	if e, ok := j.err.(*PanicError); ok && (len(tr) < len(rec.trace) || rec.driverErr != nil) {
		if e.Phase == "model" {
			return judged{kind: kindModel, err: &ModelError{Cut: "a clock spin", Observations: len(tr), Cause: e, DriverError: rec.driverErr}}
		}
		j = judged{}
	} else if j.err != nil {
		return j
	}
	if !recordedViolation(j.verdict, tr) {
		j.verdict = &Violation{
			Checkpoint: "clock",
			Law:        "bounded clock",
			Difference: fmt.Sprintf("the controlled clock passed %v of virtual time in one history: work that never goes quiet (raise MaxTime if a legal history needs more)", rec.cut.budget),
		}
	}
	if rec.driverErr != nil {
		j.verdict.Cause = rec.driverErr
	}
	return j
}

// reach is Reached in its order, or by default every value at checkpoint
// "reach" in trace order: a string as is, and anything else by its data
// encoding, so no String or Error method runs. It keeps the first of each
// name and skips the probe-bound states, whose probes decide them.
func (p *property[H, P, E]) reach(plan P, tr Trace, expected E) reach {
	var r reach
	seen := make(map[string]bool)
	for _, b := range p.probes {
		seen[b.name] = true
	}
	add := func(name string) {
		if !seen[name] {
			seen[name] = true
			r = append(r, name)
		}
	}
	if p.spec.Reached != nil {
		for _, name := range p.spec.Reached(plan, cloneTrace(tr), expected) {
			add(name)
		}
		return r
	}
	for _, o := range tr {
		if o.Checkpoint != "reach" {
			continue
		}
		if v := reflect.ValueOf(o.Value); v.Kind() == reflect.String {
			add(v.String())
			continue
		}
		enc, err := data.Encode(o.Value)
		if err != nil {
			panic(limitSignal{err})
		}
		add(string(enc))
	}
	return r
}

// decide is the second stage: a framework failure, then a state outside a
// closed domain, which upstream asserts before it throws the violation
// (oracle-property.ts line 1049), then the verdict.
func (p *property[H, P, E]) decide(j judged, s sample[H]) (kind, error) {
	if j.err != nil {
		return j.kind, j.err
	}
	if err := p.undeclared(j.reached, s); err != nil {
		return kindUndeclared, err
	}
	if j.verdict == nil {
		return "", nil
	}
	return kind("law:" + j.verdict.Law), &ViolationError{Property: p.spec.ID, Law: p.spec.Law, Violation: *j.verdict, History: s.text()}
}

// undeclared fails reached states outside a closed domain.
func (p *property[H, P, E]) undeclared(reached reach, s sample[H]) error {
	if p.declared == nil {
		return nil
	}
	var names []string
	for _, name := range reached {
		if _, ok := p.declared[name]; !ok {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	return &ReachError{Property: p.spec.ID, History: cmp.Or(s.name, s.text()), Undeclared: names}
}

// guard runs one callback and turns its panic into a *PanicError with the
// panicking goroutine's stack. A codec limit that a judgment helper or a
// copy raised inside the callback is the framework's, not the callback's,
// and returns as the limit error.
func guard[T any](phase string, body func() T) (v T, err error) {
	defer func() {
		switch r := recover().(type) {
		case nil:
		case limitSignal:
			err = r.err
		default:
			err = &PanicError{Phase: phase, Value: r, Stack: debug.Stack()}
		}
	}()
	return body(), nil
}

// callback runs one of the unit's callbacks through guard, and starts none
// past the unit's deadline.
func callback[T any](u *unitState, phase string, body func() T) (T, error) {
	if u.expired() {
		var zero T
		return zero, context.DeadlineExceeded
	}
	return guard(phase, body)
}

// clone copies a value the data domain already accepted, for one callback.
func clone[T any](v T) T {
	c, err := data.Clone(v)
	if err != nil {
		panic(limitSignal{err})
	}
	return c
}

// cloneTrace copies each observation's value on its own, so the trace
// adds no nesting depth to what the codec reads.
func cloneTrace(tr Trace) Trace {
	c := make(Trace, len(tr))
	for i, o := range tr {
		c[i] = Observation{Checkpoint: o.Checkpoint, Value: clone(o.Value)}
	}
	return c
}

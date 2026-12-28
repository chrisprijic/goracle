package goracle

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/gen"
	"github.com/chrisprijic/goracle/internal/data"
	"github.com/chrisprijic/goracle/probe"
)

// The oracles for goracle's own runner give it pretend tests, whose events
// are known in advance, and compare its report with expectedOutcome. This file
// runs them. pretend_campaign_test.go has the histories that a generated source
// runs, and each law's own file has the rest.

// An event is one thing that happens during a pretend test.
type event string

const (
	goesWell         event = "goes well"
	breaksPaymentLaw event = "breaks the payment law"
	breaksRefundLaw  event = "breaks the refund law"
	refunds          event = "enters the state refunded"
	usesUpBudget     event = "enters the state used up"
	misspellsState   event = "enters a state that nobody declared"
	stopsEarly       event = "the driver stops without an error"
	driverFails      event = "the driver fails"
	recordsNonData   event = "records something that is not data"
	recordsTooDeep   event = "records something past the encoding limit"
	comparesTooDeep  event = "the check compares something past the encoding limit"
	timesOut         event = "the unit's time runs out"
	// timesOutLate happens in Reached, the last thing that the unit calls.
	timesOutLate event = "the unit's time runs out after its check"
	// spinsClock goes well in a property without a controlled clock.
	spinsClock event = "work on the controlled clock never goes quiet"
)

var everyEvent = []event{goesWell, breaksPaymentLaw, breaksRefundLaw, refunds, usesUpBudget, misspellsState, stopsEarly, driverFails, recordsNonData, recordsTooDeep, comparesTooDeep, timesOut, timesOutLate, spinsClock}

const mostEvents = 5

// anyEvents draws the events that fail no test more often than the others.
var anyEvents = gen.Slice(gen.ConstantFrom(slices.Concat(everyEvent, slices.Repeat([]event{goesWell, refunds, usesUpBudget}, 8))...), 0, mostEvents)

// bothStates are the states that every pretend property declares. No property
// declares the one that misspellsState enters.
var bothStates = []string{"refunded", "used up"}

// A pretendProperty is what the tests of one pretend property share.
type pretendProperty struct {
	// StrictModel says that the model panics on a trace that is cut short.
	StrictModel bool
	// NamesReach says that the property names the states in Reached. The
	// driver records them otherwise.
	NamesReach bool
	// TiesProbes says that the property also declares tiedStates, and
	// predicts them.
	TiesProbes bool
	// Fails is how the driver fails, a name in driverFailures.
	Fails string
	// Holds names the value in heldValues that each history carries.
	Holds string
	// Clock is how a spin goes on, a name in spins, or empty for a driver
	// without a controlled clock.
	Clock string
}

var heldValues = map[string]any{
	"nothing": nil, "NaN": math.NaN(), "negative zero": math.Copysign(0, -1), "a map": map[string]int{"paid": 4}, "an error": errDriver,
}

// tooDeep is past the encoding limit.
var tooDeep = func() (v any) {
	for range 10_001 {
		v = []any{v}
	}
	return v
}()

// driverFailures return an error, or end the driver in another way.
var driverFailures = map[string]func() error{
	"":                      func() error { return errDriver },
	"it panics":             func() error { panic(errDriver) },
	"it panics with text":   func() error { panic(errDriver.Error()) },
	"it ends its goroutine": func() error { runtime.Goexit(); return nil },
}

var anyFailure = gen.ConstantFrom(slices.Sorted(maps.Keys(driverFailures))...)

var anyProperty = gen.Struct(
	gen.Field(func(p *pretendProperty) *bool { return &p.StrictModel }, gen.Bool()),
	gen.Field(func(p *pretendProperty) *bool { return &p.NamesReach }, gen.Bool()),
	gen.Field(func(p *pretendProperty) *string { return &p.Holds }, gen.ConstantFrom("nothing", "NaN", "negative zero", "a map", "an error")),
	gen.Field(func(p *pretendProperty) *string { return &p.Fails }, anyFailure),
	gen.Field(func(p *pretendProperty) *string { return &p.Clock }, gen.OneOf(gen.Weight(3, gen.Constant("")), anyClock)),
)

func (p pretendProperty) measured() (states []State) {
	for _, name := range bothStates {
		states = append(states, State{Name: name})
	}
	if p.TiesProbes {
		for _, s := range tiedStates {
			states = append(states, State{Name: s.name, Probe: s.probe})
		}
	}
	return states
}

func (p pretendProperty) states() (names []string) {
	for _, state := range p.measured() {
		names = append(names, state.Name)
	}
	return names
}

// A blame is what the runner reports about a pretend test.
type blame struct {
	On string // "nothing" for a pass
	// DriverToo says that the report also names the driver's error.
	DriverToo bool
}

// expectedOutcome is what to blame, and the states that the test entered.
// A test that was never judged entered none. A property that declares no
// states, not even an empty list, accepts any state.
func expectedOutcome(p pretendProperty, declared []string, events []event) (b blame, entered []string) {
	brokenLaw, unrecorded, tooDeep := "", "", false
	spun, cutShort := false, false // cutShort says that something came after the spin.
	happened := make(map[event]bool)
	for _, e := range events {
		happened[e] = true
		cutShort = cutShort || spun && e != stopsEarly
		switch {
		case e == recordsNonData:
			unrecorded = cmp.Or(unrecorded, "non-data")
		case e == recordsTooDeep:
			unrecorded = cmp.Or(unrecorded, "the encoding limit")
		case e == spinsClock:
			spun = spun || p.Clock != ""
		case spun: // Nobody judges what comes after a spin.
		case e == comparesTooDeep:
			tooDeep = true
		case e == breaksPaymentLaw, e == breaksRefundLaw, e == stopsEarly: // stopsEarly leaves out what it owes.
			brokenLaw = cmp.Or(brokenLaw, p.checkpoint(e))
		case stateOf[e] != "":
			entered = append(entered, stateOf[e])
		}
		if e == stopsEarly || e == driverFails {
			break // No later event happens.
		}
	}
	disagreement := ""
	if p.TiesProbes {
		for _, s := range tiedStates {
			entered = slices.DeleteFunc(entered, func(state string) bool { return state == s.name })
			why := s.disagreement(events, happened)
			if why == "" && happened[s.entered] {
				entered = append(entered, s.name)
			}
			disagreement = cmp.Or(disagreement, why)
		}
	}
	undeclared := declared != nil && slices.ContainsFunc(entered, func(state string) bool { return !slices.Contains(declared, state) })
	switch {
	case happened[timesOut]:
		return blame{On: "timeout"}, nil
	case unrecorded != "":
		return blame{On: unrecorded}, nil
	case (happened[driverFails] || cutShort) && p.StrictModel:
		return blame{"a model error", happened[driverFails]}, nil
	case happened[stopsEarly] && p.StrictModel:
		return blame{On: "a panic of the model"}, nil
	case cutShort && tooDeep:
		return blame{"bounded clock", happened[driverFails]}, nil
	case happened[driverFails] && !spun && (brokenLaw == "" || tooDeep):
		return blame{On: "driver"}, nil
	case tooDeep:
		return blame{On: "the encoding limit"}, nil
	case happened[timesOutLate] && p.NamesReach:
		return blame{On: "timeout"}, nil
	case undeclared: // From here on, the test was judged in time.
		return blame{On: "undeclared state"}, entered
	case brokenLaw != "":
		return blame{brokenLaw, happened[driverFails]}, entered
	case spun:
		return blame{"bounded clock", happened[driverFails]}, entered
	case disagreement != "":
		return blame{On: disagreement}, entered
	}
	return blame{On: "nothing"}, entered
}

var stateOf = map[event]string{refunds: "refunded", usesUpBudget: "used up", misspellsState: "refnded", claimsCache: "from cache"}

// checkpoint is where an event is observed. Exact names a broken law after
// its checkpoint.
func (p pretendProperty) checkpoint(e event) string {
	switch {
	case stateOf[e] != "" && !p.NamesReach:
		return "reach"
	case stateOf[e] != "":
		return "state"
	case e == breaksRefundLaw:
		return "refund law"
	}
	return "payment law"
}

var errDriver = errors.New("connection reset")

// A pretendRun runs pretend tests through the real runner, as Run would.
type pretendRun struct {
	property pretendProperty
	tests    [][]event
	env      map[string]string // the variables that Run reads
	unit     *unitState        // the one that runs now
	ran      int               // how many times the driver ran
	printed  bytes.Buffer
}

// A pretendHistory is the test at an index of pretendRun.tests.
type pretendHistory struct {
	Test  int
	Value any
}

func (r *pretendRun) history(test int) pretendHistory {
	return pretendHistory{test, heldValues[r.property.Holds]}
}

// declare is the pretend property, whose driver acts out the events.
func (r *pretendRun) declare(histories Histories[pretendHistory]) Property[pretendHistory, Trace] {
	late, deep := false, false // whether timesOutLate and comparesTooDeep happened in the driver's last run
	act := func(ctx context.Context, h pretendHistory, observe Observe) error {
		r.ran++
		late, deep = false, false
		observe("value", h.Value)
		for _, e := range r.tests[h.Test] {
			switch e {
			case breaksPaymentLaw, breaksRefundLaw:
				observe(r.property.checkpoint(e), "wrong")
			case stopsEarly:
				return nil
			case driverFails:
				return r.property.fail()
			case recordsNonData:
				observe(r.property.checkpoint(e), func() {})
			case recordsTooDeep:
				observe(r.property.checkpoint(e), tooDeep)
			default:
				observe(r.property.checkpoint(e), cmp.Or(stateOf[e], "right"))
			}
			if name, entered, ok := probeCall(e); ok {
				probe.Report(ctx, name, entered)
			}
			late, deep = late || e == timesOutLate, deep || e == comparesTooDeep && ctx.Err() == nil
			if e == timesOut {
				r.unit.timeOut()
			}
			if r.property.Clock != "" {
				time.Sleep(clockBudget / mostEvents) // This much is fine.
				if e == spinsClock {
					spins[r.property.Clock](ctx)
				}
			}
		}
		return ctx.Err() // A spin ends the clock's context, and nothing else does.
	}
	p := Property[pretendHistory, Trace]{
		ID:        "pretend",
		Histories: histories,
		Model: func(h pretendHistory, trace Trace) (expected Trace) {
			events := r.tests[h.Test]
			if r.property.StrictModel && len(trace) < 1+len(events) {
				panic("the trace is cut short")
			}
			expected = Trace{{"value", heldValues[r.property.Holds]}}
			for _, e := range events {
				expected = append(expected, Observation{r.property.checkpoint(e), cmp.Or(stateOf[e], "right")})
			}
			return expected
		},
		Driver: func(ctx context.Context, h pretendHistory, observe Observe) error {
			if r.property.Clock == "" {
				return act(ctx, h, observe)
			}
			return UseClock(ctx, ClockOptions{MaxTime: clockBudget}, func(ctx context.Context) error { return act(ctx, h, observe) })
		},
		Check: func(h pretendHistory, trace, expected Trace) *Violation {
			if deep {
				panic(limitSignal{data.ErrLimit}) // As Differs does, but at once.
			}
			return Exact(h, trace, expected)
		},
	}
	if r.property.TiesProbes {
		p.Predict = func(h pretendHistory) map[string]bool {
			predicted := make(map[string]bool)
			for _, s := range tiedStates {
				predicted[s.name] = slices.Contains(r.tests[h.Test], s.expected)
			}
			return predicted
		}
	}
	if r.property.NamesReach {
		p.Reached = func(_ pretendHistory, trace, _ Trace) []string {
			if late {
				r.unit.timeOut()
			}
			return Observed[string](trace, "state")
		}
	}
	return p
}

// timeOut takes the running unit past its deadline.
func (u *unitState) timeOut() {
	u.limit.Lock()
	defer u.limit.Unlock()
	u.past = true
}

// units compiles the pretend property.
func (r *pretendRun) units(t *testing.T, p Property[pretendHistory, Trace]) ([]unit, error) {
	config, err := Config{}.Parse(r.env)
	if err != nil {
		return nil, err
	}
	compiled, err := p.compile()
	if err != nil {
		return nil, err
	}
	warnedSearch.Store(p.ID, true) // Its probe controls search for a history on purpose.
	col := &collection{t: t, config: config}
	if _, ok := p.Histories.(Enumerated[pretendHistory]); ok {
		return compiled.enumeratedUnits(col)
	}
	return compiled.generatedUnits(col)
}

// run runs the unit of that name and returns what it blames.
func (r *pretendRun) run(t *testing.T, units []unit, name string) blame {
	at := slices.IndexFunc(units, func(u unit) bool { return u.raw == name })
	if at < 0 {
		return blame{On: "no unit"}
	}
	r.printed.Reset()
	r.unit = &unitState{t: t, out: &r.printed, property: "pretend", name: name}
	return r.property.blamed(r.unit.run(func(state *unitState) error { return units[at].run(t, state) }))
}

// counts reads the reach line that the last unit printed, if it did.
func (r *pretendRun) counts() (counts map[string]int, err error) {
	if _, line, ok := strings.Cut(r.printed.String(), " reach "); ok {
		err = json.Unmarshal([]byte(line), &counts)
	}
	return counts, err
}

// blamed reads the runner's report. The model never expects one that it does
// not know.
func (p pretendProperty) blamed(report error) blame {
	var broken *ViolationError
	var model *ModelError
	var panicked *PanicError
	var nonData *DataError
	var states *ReachError
	var spun *ClockError
	switch {
	case report == nil:
		return blame{On: "nothing"}
	case errors.Is(report, context.DeadlineExceeded):
		return blame{On: "timeout"}
	case errors.As(report, &broken) && broken.Violation.Law == "reach agreement" && broken.Violation.Checkpoint == "states":
		return blame{disagreementIn(broken.Violation.Difference), broken.Violation.Cause != nil}
	case errors.As(report, &broken) && broken.Violation.Law == "bounded clock" && broken.Violation.Checkpoint != "clock":
		return blame{On: report.Error()}
	case errors.As(report, &broken):
		return p.withCause(broken.Violation.Law, broken.Violation.Cause)
	case errors.As(report, &model):
		return p.withCause("a model error", model.DriverError)
	case errors.As(report, &panicked) && panicked.Phase == "model":
		return blame{On: "a panic of the model"}
	case errors.As(report, &nonData):
		return blame{On: "non-data"}
	case errors.As(report, &spun) && spun.MaxTime == clockBudget && spun.Later == nil:
		return blame{On: "the clock"}
	case errors.As(report, &states) && len(states.Undeclared) > 0:
		return blame{On: "undeclared state"}
	case errors.As(report, &states):
		return blame{On: "never " + strings.Join(states.Missing, ", ")}
	case errors.Is(report, data.ErrLimit):
		return blame{On: "the encoding limit"}
	case strings.Contains(report.Error(), "found no history whose clean trace passes"):
		return blame{On: "no history to force"}
	}
	for err := report; err != nil; err = errors.Unwrap(err) { // A report may add how to run it again.
		if p.failedWith(err) {
			return blame{On: "driver"}
		}
	}
	return blame{On: report.Error()}
}

// withCause is a blame whose cause can only be the driver's error.
func (p pretendProperty) withCause(on string, cause error) blame {
	if cause != nil && !p.failedWith(cause) {
		return blame{On: on + ", with the cause " + cause.Error()}
	}
	return blame{on, cause != nil}
}

// failedWith says that err is what the property's driver fails with, and not
// an error that wraps it.
func (p pretendProperty) failedWith(err error) bool {
	phase := "driver"
	if p.Clock != "" {
		phase = "clock"
	}
	panicked, _ := err.(*PanicError)
	panickedWith := func(value any) bool {
		return panicked != nil && panicked.Phase == phase && panicked.Value == value
	}
	switch p.Fails {
	case "it panics":
		return panickedWith(errDriver)
	case "it panics with text":
		return panickedWith(errDriver.Error())
	case "it ends its goroutine":
		if p.Clock == "" {
			return err == errDriverExit
		}
	}
	return err == errDriver
}

// A situation is a state that a law's outcome depends on, and a way to turn
// any history into one that is in it.
type situation[H any] struct {
	name  string
	holds func(H) bool
	build func(H) H
}

func statesOf[H any](all []situation[H]) (states []State) {
	for _, s := range all {
		states = append(states, State{Name: s.name})
	}
	return states
}

func constructedFrom[H any](all []situation[H]) (built []ConstructedHistory[H]) {
	for _, s := range all {
		built = append(built, ConstructedHistory[H]{Name: s.name, Enters: []string{s.name}, Build: s.build})
	}
	return built
}

func reachedIn[H any](all []situation[H]) func(H, Trace, Trace) []string {
	return func(h H, _, _ Trace) (states []string) {
		for _, s := range all {
			if s.holds(h) {
				states = append(states, s.name)
			}
		}
		return states
	}
}

// alwaysReports is a runner that gives every history the same report.
func alwaysReports[P any](report any) Fault[P] {
	return Corrupt(func(trace Trace, _ P) (Trace, bool) {
		trace[len(trace)-1].Value = report
		return trace, true
	})
}

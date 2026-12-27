package goracle

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"iter"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// The oracles for goracle's own runner give it pretend tests, whose events
// are known in advance, and compare its report with expectedOutcome.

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
	timesOut         event = "the unit's time runs out"
	// timesOutLate happens in Reached, the last thing that the unit calls.
	timesOutLate event = "the unit's time runs out after its check"
)

var everyEvent = []event{goesWell, breaksPaymentLaw, breaksRefundLaw, refunds, usesUpBudget, misspellsState, stopsEarly, driverFails, recordsNonData, timesOut, timesOutLate}

const mostEvents = 5

var anyEvents = gen.Slice(gen.ConstantFrom(everyEvent...), 0, mostEvents)

// A pretendProperty is what the tests of one pretend property share.
type pretendProperty struct {
	// StrictModel says that the model panics on a trace that is cut short.
	StrictModel bool
	// NamesReach says that the property names the states in Reached. The
	// driver records them otherwise.
	NamesReach bool
	// Holds names the value in heldValues that each history carries.
	Holds string
}

var heldValues = map[string]any{
	"nothing": nil, "NaN": math.NaN(), "negative zero": math.Copysign(0, -1), "a map": map[string]int{"paid": 4},
}

var anyProperty = gen.Struct(
	gen.Field(func(p *pretendProperty) *bool { return &p.StrictModel }, gen.Bool()),
	gen.Field(func(p *pretendProperty) *bool { return &p.NamesReach }, gen.Bool()),
	gen.Field(func(p *pretendProperty) *string { return &p.Holds }, gen.ConstantFrom("nothing", "NaN", "negative zero", "a map")),
)

// A blame is what the runner reports about a pretend test.
type blame struct {
	On string // "nothing" for a pass
	// DriverToo says that the report also names the driver's error.
	DriverToo bool
}

// expectedOutcome is what to blame, and the states that the test entered.
// A test that was never judged entered none.
func expectedOutcome(p pretendProperty, events []event) (b blame, entered []string) {
	brokenLaw := ""
	happened := make(map[event]bool)
	for _, e := range events {
		happened[e] = true
		switch e {
		case breaksPaymentLaw, breaksRefundLaw, stopsEarly: // stopsEarly leaves out what it owes.
			brokenLaw = cmp.Or(brokenLaw, p.checkpoint(e))
		case refunds, usesUpBudget:
			entered = append(entered, stateOf[e])
		}
		if e == stopsEarly || e == driverFails {
			break // No later event happens.
		}
	}
	switch {
	case happened[timesOut]:
		return blame{On: "timeout"}, nil
	case happened[recordsNonData]:
		return blame{On: "non-data"}, nil
	case happened[driverFails] && p.StrictModel:
		return blame{On: "model", DriverToo: true}, nil
	case happened[stopsEarly] && p.StrictModel:
		return blame{On: "model"}, nil
	case happened[driverFails] && brokenLaw == "":
		return blame{On: "driver"}, nil
	case happened[timesOutLate] && p.NamesReach:
		return blame{On: "timeout"}, nil
	case happened[misspellsState]: // From here on, the test was judged in time.
		return blame{On: "undeclared state"}, entered
	case brokenLaw != "":
		return blame{On: brokenLaw, DriverToo: happened[driverFails]}, entered
	}
	return blame{On: "nothing"}, entered
}

var stateOf = map[event]string{refunds: "refunded", usesUpBudget: "used up", misspellsState: "refnded"}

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

// A pretendRun runs pretend tests through the real runner, as Run would with
// no variable set.
type pretendRun struct {
	property pretendProperty
	tests    [][]event
	unit     *unitState // the one that runs now
	ran      int        // how many times the driver ran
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
	late := false // whether timesOutLate happened in the driver's last run
	p := Property[pretendHistory, Trace]{
		ID:        "pretend",
		Histories: histories,
		Model: func(h pretendHistory, trace Trace) (expected Trace) {
			events := r.tests[h.Test]
			if r.property.StrictModel && len(trace) < len(events) {
				panic("the trace is cut short")
			}
			for _, e := range events {
				expected = append(expected, Observation{r.property.checkpoint(e), cmp.Or(stateOf[e], "right")})
			}
			return expected
		},
		Driver: func(_ context.Context, h pretendHistory, observe Observe) error {
			r.ran++
			late = false
			for _, e := range r.tests[h.Test] {
				switch e {
				case breaksPaymentLaw, breaksRefundLaw:
					observe(r.property.checkpoint(e), "wrong")
				case stopsEarly:
					return nil
				case driverFails:
					return errDriver
				case recordsNonData:
					observe(r.property.checkpoint(e), func() {})
				default:
					observe(r.property.checkpoint(e), cmp.Or(stateOf[e], "right"))
				}
				late = late || e == timesOutLate
				if e == timesOut {
					r.timeOut()
				}
			}
			return nil
		},
		Check: Exact[pretendHistory],
	}
	if r.property.NamesReach {
		p.Reached = func(_ pretendHistory, trace, _ Trace) []string {
			if late {
				r.timeOut()
			}
			return Observed[string](trace, "state")
		}
	}
	return p
}

// timeOut takes the running unit past its deadline.
func (r *pretendRun) timeOut() {
	r.unit.limit.Lock()
	defer r.unit.limit.Unlock()
	r.unit.past = true
}

// units compiles the pretend property.
func (r *pretendRun) units(t *testing.T, p Property[pretendHistory, Trace]) ([]unit, error) {
	config, err := Config{}.Parse(nil)
	if err != nil {
		return nil, err
	}
	compiled, err := p.compile()
	if err != nil {
		return nil, err
	}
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
		return blame{On: "no unit named " + name}
	}
	r.printed.Reset()
	r.unit = &unitState{t: t, out: &r.printed, property: "pretend", name: name}
	return blamed(r.unit.run(func(state *unitState) error { return units[at].run(t, state) }))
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
func blamed(report error) blame {
	var broken *ViolationError
	var model *ModelError
	var panicked *PanicError
	var nonData *DataError
	var states *ReachError
	switch {
	case report == nil:
		return blame{On: "nothing"}
	case errors.Is(report, context.DeadlineExceeded):
		return blame{On: "timeout"}
	case errors.As(report, &broken):
		return blame{broken.Violation.Law, broken.Violation.Cause == errDriver}
	case errors.As(report, &model):
		return blame{"model", model.DriverError == errDriver}
	case errors.As(report, &panicked) && panicked.Phase == "model":
		return blame{On: "model"}
	case errors.As(report, &nonData):
		return blame{On: "non-data"}
	case errors.As(report, &states) && len(states.Undeclared) > 0:
		return blame{On: "undeclared state"}
	case errors.As(report, &states):
		return blame{On: "never " + strings.Join(states.Missing, ", ")}
	case errors.Is(report, errDriver):
		return blame{On: "driver"}
	}
	return blame{On: report.Error()}
}

// inOrder draws the tests in order from next, and never shrinks one.
func (r *pretendRun) inOrder(next *int) gen.Arbitrary[pretendHistory] {
	return gen.Custom(
		func(*rand.Rand) pretendHistory { *next++; return r.history((*next - 1) % len(r.tests)) },
		func(pretendHistory) iter.Seq[pretendHistory] { return func(func(pretendHistory) bool) {} },
		func(pretendHistory) bool { return true },
	)
}

// A pretendCampaign is the histories of one unit of a pretend campaign.
type pretendCampaign struct {
	Property pretendProperty
	Tests    [][]event // at least one
	// PromisesRefund says that a constructed history builds the tests, and
	// names the state refunded.
	PromisesRefund bool
}

type campaignReport struct {
	Ran    int
	Blame  blame
	Counts map[string]int // nil when it printed none
}

// expectedCampaign stops at the first test that fails.
func expectedCampaign(c pretendCampaign) campaignReport {
	counts := map[string]int{"refunded": 0, "used up": 0}
	for i, events := range c.Tests {
		if b := expectedBlame(pretendTest{c.Property, events, c.PromisesRefund}); b.On != "nothing" {
			return campaignReport{Ran: i + 1, Blame: b}
		}
		_, entered := expectedOutcome(c.Property, events)
		count(counts, entered)
	}
	return campaignReport{len(c.Tests), blame{On: "nothing"}, counts}
}

// count counts each declared state once, however often it was entered.
func count(counts map[string]int, entered []string) {
	for state := range counts {
		if slices.Contains(entered, state) {
			counts[state]++
		}
	}
}

func campaignOf(t *testing.T, c pretendCampaign) (campaignReport, error) {
	r := &pretendRun{property: c.Property, tests: c.Tests}
	next := 0
	histories := Generated[pretendHistory]{
		Arbitrary:  r.inOrder(&next),
		FixedSeeds: []uint64{1},
		Runs:       len(c.Tests),
		Bases:      len(c.Tests),
		Measured:   []State{{Name: "refunded"}, {Name: "used up"}},
	}
	name := "fixed seed 1: generated"
	if c.PromisesRefund {
		name = "fixed seed 1: built"
		histories.States, histories.Measured = histories.Measured[:1], histories.Measured[1:]
		histories.Constructed = []ConstructedHistory[pretendHistory]{{
			Name: "built", Enters: []string{"refunded"}, Build: func(base pretendHistory) pretendHistory { return base },
		}}
	}
	units, err := r.units(t, r.declare(histories))
	if err != nil {
		return campaignReport{}, err
	}
	next = 0 // Collecting the property builds its first history.
	b := r.run(t, units, name)
	counts, err := r.counts()
	return campaignReport{r.ran, b, counts}, err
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

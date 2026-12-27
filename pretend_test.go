package goracle

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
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
	timesOut         event = "the unit's time runs out"
	// timesOutLate happens in Reached, the last thing that the unit calls.
	timesOutLate event = "the unit's time runs out after its check"
)

// These events are about a price that can come from a cache. The answer is the
// same either way, so only a probe in the code tells.
const (
	asksAgain   event = "asks for the same price again, so the model expects the cache"
	hitsCache   event = "the probe says that the price came from the cache"
	missesCache event = "the probe says that it did not"
	claimsCache event = "the test itself says that the price came from the cache"
	usesNetwork event = "a probe that no state is tied to is called"
)

var everyEvent = []event{goesWell, breaksPaymentLaw, breaksRefundLaw, refunds, usesUpBudget, misspellsState, stopsEarly, driverFails, recordsNonData, timesOut, timesOutLate}

const mostEvents = 5

// anyEvents draws the events that fail no test more often than the others.
var anyEvents = gen.Slice(gen.ConstantFrom(slices.Concat(everyEvent, slices.Repeat([]event{goesWell, refunds, usesUpBudget}, 8))...), 0, mostEvents)

// bothStates are the states that every pretend property declares. No property
// declares the one that misspellsState enters.
var bothStates = []string{"refunded", "used up"}

const cacheProbe = "prices#from cache"

// A pretendProperty is what the tests of one pretend property share.
type pretendProperty struct {
	// StrictModel says that the model panics on a trace that is cut short.
	StrictModel bool
	// NamesReach says that the property names the states in Reached. The
	// driver records them otherwise.
	NamesReach bool
	// TiesCache says that the property also declares the state "from cache",
	// ties it to cacheProbe, and predicts it.
	TiesCache bool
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

func (p pretendProperty) states() []string {
	if p.TiesCache {
		return append(slices.Clip(bothStates), "from cache")
	}
	return bothStates
}

func (p pretendProperty) measured() (states []State) {
	for _, name := range p.states() {
		state := State{Name: name}
		if name == "from cache" {
			state.Probe = cacheProbe
		}
		states = append(states, state)
	}
	return states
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
	brokenLaw := ""
	happened := make(map[event]bool)
	for _, e := range events {
		happened[e] = true
		switch e {
		case breaksPaymentLaw, breaksRefundLaw, stopsEarly: // stopsEarly leaves out what it owes.
			brokenLaw = cmp.Or(brokenLaw, p.checkpoint(e))
		case refunds, usesUpBudget, misspellsState, claimsCache:
			entered = append(entered, stateOf[e])
		}
		if e == stopsEarly || e == driverFails {
			break // No later event happens.
		}
	}
	called, hit := happened[hitsCache] || happened[missesCache], happened[hitsCache]
	expectsCache := slices.Contains(events, asksAgain) // The plan says so, whatever the driver does.
	if p.TiesCache {
		entered = slices.DeleteFunc(entered, func(state string) bool { return state == "from cache" })
		if expectsCache && hit {
			entered = append(entered, "from cache")
		}
	}
	undeclared := declared != nil && slices.ContainsFunc(entered, func(state string) bool { return !slices.Contains(declared, state) })
	switch {
	case happened[timesOut]:
		return blame{On: "timeout"}, nil
	case happened[recordsNonData]:
		return blame{On: "non-data"}, nil
	case happened[driverFails] && p.StrictModel:
		return blame{On: "a model error", DriverToo: true}, nil
	case happened[stopsEarly] && p.StrictModel:
		return blame{On: "a panic of the model"}, nil
	case happened[driverFails] && brokenLaw == "":
		return blame{On: "driver"}, nil
	case happened[timesOutLate] && p.NamesReach:
		return blame{On: "timeout"}, nil
	case undeclared: // From here on, the test was judged in time.
		return blame{On: "undeclared state"}, entered
	case brokenLaw != "":
		return blame{On: brokenLaw, DriverToo: happened[driverFails]}, entered
	case p.TiesCache && expectsCache && !called:
		return blame{On: "reach agreement: never reached"}, entered
	case p.TiesCache && expectsCache && !hit:
		return blame{On: "reach agreement: reached with a false condition"}, entered
	case p.TiesCache && hit && !expectsCache:
		return blame{On: "reach agreement: not predicted"}, entered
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
			r.ran++
			late = false
			observe("value", h.Value)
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
				switch e {
				case hitsCache, missesCache:
					probe.Report(ctx, cacheProbe, e == hitsCache)
				case usesNetwork:
					probe.Report(ctx, "prices#network", true)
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
	if r.property.TiesCache {
		p.Predict = func(h pretendHistory) map[string]bool {
			return map[string]bool{"from cache": slices.Contains(r.tests[h.Test], asksAgain)}
		}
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
	case errors.As(report, &broken) && broken.Violation.Law == "reach agreement" && broken.Violation.Checkpoint == "states":
		for _, why := range []string{"never reached", "reached with a false condition"} {
			if strings.HasSuffix(broken.Violation.Difference, "but probe "+cacheProbe+" was "+why) {
				return blame{"reach agreement: " + why, broken.Violation.Cause != nil}
			}
		}
		return blame{"reach agreement: not predicted", broken.Violation.Cause != nil}
	case errors.As(report, &broken):
		return blame{broken.Violation.Law, broken.Violation.Cause == errDriver}
	case errors.As(report, &model):
		return blame{"a model error", model.DriverError == errDriver}
	case errors.As(report, &panicked) && panicked.Phase == "model":
		return blame{On: "a panic of the model"}
	case errors.As(report, &nonData):
		return blame{On: "non-data"}
	case errors.As(report, &states) && len(states.Undeclared) > 0:
		return blame{On: "undeclared state"}
	case errors.As(report, &states):
		return blame{On: "never " + strings.Join(states.Missing, ", ")}
	case errors.Is(report, errDriver):
		return blame{On: "driver"}
	case strings.Contains(report.Error(), "found no history whose clean trace passes"):
		return blame{On: "no history to force"}
	}
	return blame{On: report.Error()}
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

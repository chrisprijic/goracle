// When a test fails, the runner blames the first thing that went wrong,
// unless the test itself is broken because it recorded something that is not
// data.
//
// Say a budget of $10 gets payments of $4, $6 and $1, and a bug refuses the
// $6. If the connection drops after that, the bug is still what the reader
// needs to see, and the dropped connection is reported as its cause. If the
// connection drops before the $6 is tried, nobody knows about the bug yet,
// so the connection gets the blame.
//
//	Run(t, refusesThenDrops)        // → the payment law is broken. Cause: connection reset
//	Run(t, dropsThenRefuses)        // → connection reset
//	Run(t, stopsWithoutTryingTheSix) // → the payment law is broken
//	Run(t, refusesThenRecordsAFunc) // → a func is not data
//	Run(t, refundNeverComes)        // → did not enter refunded
//	Run(t, manyLists)               // → the first list of payments that fails
//
// To check this, the driver runs pretend tests, whose events are known in
// advance, through the real runner. The model reads the same events in order
// and says what to blame.
//
// The runner under test also judges this oracle, so a runner that lets a
// broken law pass would let these histories pass too. TestBlameInPlainGo
// compares the runner with the same model without its help.
//
// Limits: every pretend test uses Exact as its check. Panics, undeclared
// states, probes, controlled clocks, timeouts, values past the encoding limit
// and shrinking change the blame as well, and have no history here.
package goracle

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// An event is one thing that happens during a pretend test.
type event string

const (
	goesWell         event = "goes well"
	breaksPaymentLaw event = "breaks the payment law"
	breaksRefundLaw  event = "breaks the refund law"
	refunds          event = "refunds"
	stopsEarly       event = "the driver stops without an error"
	driverFails      event = "the driver fails"
	recordsNonData   event = "records something that is not data"
)

var everyEvent = []event{goesWell, breaksPaymentLaw, breaksRefundLaw, refunds, stopsEarly, driverFails, recordsNonData}

// A pretendTest is one history of a pretend property.
type pretendTest struct {
	Events []event
	// PromisesRefund says that the test must fail without a refund.
	PromisesRefund bool
}

// A blame is what the runner reports about a pretend test.
type blame struct {
	On string // "nothing" for a pass
	// DriverFailedLater says that the report also names the driver's error.
	DriverFailedLater bool
}

// expectedBlame reads the events in order. The first problem gets the blame.
func expectedBlame(test pretendTest) blame {
	on, refunded := "nothing", false
	for _, e := range test.Events {
		switch e {
		case breaksPaymentLaw, breaksRefundLaw:
			if on == "nothing" {
				on = checkpointOf(e)
			}
		case refunds:
			refunded = true
		case stopsEarly: // Its observation is missing, and no later event happens.
			if on == "nothing" {
				on = checkpointOf(e)
			}
			return blame{On: on}
		case driverFails: // No later event happens.
			if on == "nothing" {
				return blame{On: "driver"}
			}
			return blame{On: on, DriverFailedLater: true}
		case recordsNonData: // The pretend test itself is wrong.
			return blame{On: "non-data"}
		}
	}
	if on == "nothing" && test.PromisesRefund && !refunded {
		return blame{On: "missing refund"}
	}
	return blame{On: on}
}

// expectedCampaign is how many tests a campaign runs, and what it blames.
// It stops at the first test that fails.
func expectedCampaign(tests [][]event) (ran int, b blame) {
	for i, events := range tests {
		if b := expectedBlame(pretendTest{Events: events}); b.On != "nothing" {
			return i + 1, b
		}
	}
	return len(tests), blame{On: "nothing"}
}

// checkpointOf is where an event is observed. Exact names a broken law after
// its checkpoint.
func checkpointOf(e event) string {
	switch e {
	case breaksRefundLaw:
		return "refund law"
	case refunds:
		return "reach"
	}
	return "payment law"
}

var errDriver = errors.New("connection reset")

// pretend is a property whose driver acts out the events. ran counts its
// calls.
func pretend(histories Generated[[]event], ran *int) Property[[]event, Trace] {
	histories.Measured = []State{{Name: "refunded"}}
	recorded := func(e event) string {
		if e == refunds {
			return "refunded"
		}
		return "right"
	}
	return Property[[]event, Trace]{
		ID:        "pretend",
		Histories: histories,
		Model: func(events []event, _ Trace) Trace {
			var expected Trace
			for _, e := range events {
				expected = append(expected, Observation{checkpointOf(e), recorded(e)})
			}
			return expected
		},
		Driver: func(_ context.Context, events []event, observe Observe) error {
			*ran++
			for _, e := range events {
				switch e {
				case goesWell, refunds:
					observe(checkpointOf(e), recorded(e))
				case breaksPaymentLaw, breaksRefundLaw:
					observe(checkpointOf(e), "wrong")
				case stopsEarly:
					return nil
				case driverFails:
					return errDriver
				case recordsNonData:
					observe("payment law", func() {})
				}
			}
			return nil
		},
		Check: Exact[[]event],
	}
}

const mostEvents = 5

var anyEvents = gen.Slice(gen.ConstantFrom(everyEvent...), 0, mostEvents)

// openings are the states that the blame depends on. A pretend test enters
// one when its events start that way.
var openings = []struct {
	state  string
	events []event
}{
	{"a broken law, then the driver fails", []event{breaksPaymentLaw, driverFails}},
	{"the driver fails before a broken law", []event{goesWell, driverFails, breaksPaymentLaw}},
	{"two broken laws", []event{breaksPaymentLaw, breaksRefundLaw}},
	{"a broken law, then non-data", []event{breaksPaymentLaw, recordsNonData}},
	{"the driver stops early", []event{goesWell, stopsEarly}},
}

const missedPromise = "a promised refund never comes"

func blameStates() (states []State) {
	for _, o := range openings {
		states = append(states, State{Name: o.state})
	}
	return append(states, State{Name: missedPromise})
}

// buildStates builds each opening in front of the drawn events.
func buildStates() (built []ConstructedHistory[pretendTest]) {
	for _, o := range openings {
		built = append(built, ConstructedHistory[pretendTest]{Name: o.state, Enters: []string{o.state}, Build: func(test pretendTest) pretendTest {
			events := slices.Concat(o.events, test.Events)
			test.Events = events[:min(len(events), mostEvents)]
			return test
		}})
	}
	return append(built, ConstructedHistory[pretendTest]{Name: missedPromise, Enters: []string{missedPromise}, Build: func(test pretendTest) pretendTest {
		return pretendTest{Events: allGoWell(test.Events), PromisesRefund: true}
	}})
}

func statesOf(test pretendTest, _, _ Trace) (states []string) {
	for _, o := range openings {
		if len(test.Events) >= len(o.events) && slices.Equal(test.Events[:len(o.events)], o.events) {
			states = append(states, o.state)
		}
	}
	if expectedBlame(test).On == "missing refund" {
		states = append(states, missedPromise)
	}
	return states
}

func allGoWell(events []event) []event { return slices.Repeat([]event{goesWell}, len(events)) }

// runPretend runs one unit of a pretend property, as Run would with no
// variable set, and returns what it blames and how many histories it ran.
func runPretend(t *testing.T, unit string, histories Generated[[]event]) (ran int, b blame, err error) {
	config, err := Config{}.Parse(nil)
	if err != nil {
		return 0, blame{}, err
	}
	p, err := pretend(histories, &ran).compile()
	if err != nil {
		return 0, blame{}, err
	}
	units, err := p.generatedUnits(&collection{t: t, config: config})
	if err != nil {
		return 0, blame{}, err
	}
	for _, u := range units {
		if u.raw == unit {
			state := &unitState{t: t, property: p.spec.ID, name: unit}
			report := state.run(func(state *unitState) error { return u.run(t, state) })
			return ran, blamed(report), nil
		}
	}
	return 0, blame{}, fmt.Errorf("the pretend property has no unit %q", unit)
}

// blamed reads the runner's report. The model never expects one that it does
// not know.
func blamed(report error) blame {
	var broken *ViolationError
	var nonData *DataError
	var missed *ReachError
	switch {
	case report == nil:
		return blame{On: "nothing"}
	case errors.As(report, &broken):
		return blame{broken.Violation.Law, broken.Violation.Cause == errDriver}
	case errors.As(report, &nonData):
		return blame{On: "non-data"}
	case errors.As(report, &missed) && slices.Equal(missed.Missing, []string{"refunded"}):
		return blame{On: "missing refund"}
	case errors.Is(report, errDriver):
		return blame{On: "driver"}
	}
	return blame{On: report.Error()}
}

// blameOf runs a pretend test as a fixed history.
func blameOf(t *testing.T, test pretendTest) (blame, error) {
	fixed := FixedHistory[[]event]{Name: "test", History: test.Events}
	if test.PromisesRefund {
		fixed.Enters = []string{"refunded"}
	}
	_, b, err := runPretend(t, "fixed history: test", Generated[[]event]{Arbitrary: anyEvents, Runs: 1, Fixed: []FixedHistory[[]event]{fixed}})
	return b, err
}

// campaignOf runs a campaign that draws the given tests in order, and never
// shrinks one.
func campaignOf(t *testing.T, tests [][]event) (ran int, b blame, err error) {
	next := 0
	return runPretend(t, "fixed seed 1: generated", Generated[[]event]{
		Arbitrary: gen.Custom(
			func(*rand.Rand) []event { next++; return tests[next-1] },
			func([]event) iter.Seq[[]event] { return func(func([]event) bool) {} },
			func([]event) bool { return true },
		),
		FixedSeeds: []uint64{1},
		Runs:       len(tests),
	})
}

// alwaysBlames is a runner that gives every test the same blame.
func alwaysBlames[P any](b blame) Fault[P] {
	return Corrupt(func(trace Trace, _ P) (Trace, bool) {
		trace[len(trace)-1].Value = b
		return trace, true
	})
}

func TestBlame(t *testing.T) {
	Run(t,
		Property[pretendTest, Trace]{
			ID: "runner.blame",
			Law: Law{
				Statement: "A failed history blames the first thing that went wrong: the first broken law that Exact finds, or the driver's error. " +
					"A driver's error after a broken law is reported as its cause. " +
					"A state that the history promised and never entered is blamed only when nothing else went wrong. " +
					"An observation that is not data is blamed alone, whatever came before it.",
				Authority: "docs/reference.md#what-gets-judged",
				Limits:    "Up to five events, two laws and one promised state of a fixed history. The check is Exact. No panic, undeclared state, probe, controlled clock, timeout or value past the encoding limit.",
			},
			Owns: []string{"judge.go#property.exec", "judge.go#property.judge", "judge.go#property.decide", "judge.go#recordedViolation", "campaign.go#property.try"},
			Histories: Generated[pretendTest]{
				Arbitrary: gen.Struct(
					gen.Field(func(p *pretendTest) *[]event { return &p.Events }, anyEvents),
					gen.Field(func(p *pretendTest) *bool { return &p.PromisesRefund }, gen.Bool()),
				),
				FixedSeeds:  []uint64{1},
				Runs:        200,
				States:      blameStates(),
				Constructed: buildStates(),
			},
			Reached: statesOf,
			Model:   func(test pretendTest, _ Trace) Trace { return Trace{{"blame", expectedBlame(test)}} },
			Driver: func(_ context.Context, test pretendTest, observe Observe) error {
				b, err := blameOf(t, test)
				if err == nil {
					observe("blame", b)
				}
				return err
			},
			Check: Exact[pretendTest],
			Calibrations: []Calibration[pretendTest]{
				{Name: "a missing observation passes", History: Constructed("the driver stops early"), Law: "blame", Fault: alwaysBlames[pretendTest](blame{On: "nothing"})},
				{Name: "a broken law passes", History: Constructed("two broken laws"), Law: "blame", Fault: alwaysBlames[pretendTest](blame{On: "nothing"})},
				{Name: "the last broken law is blamed", History: Constructed("two broken laws"), Law: "blame", Fault: alwaysBlames[pretendTest](blame{On: "refund law"})},
				{Name: "the driver hides the law before it", History: Constructed("a broken law, then the driver fails"), Law: "blame", Fault: alwaysBlames[pretendTest](blame{On: "driver"})},
				{Name: "the driver's later error is left out", History: Constructed("a broken law, then the driver fails"), Law: "blame", Fault: alwaysBlames[pretendTest](blame{On: "payment law"})},
			},
		},
		Property[[][]event, Trace]{
			ID: "runner.first-failure",
			Law: Law{
				Statement: "A campaign runs its histories in order, stops at the first one that fails, and gives that one's blame.",
				Authority: "docs/reference.md#what-gets-judged",
				Limits:    "One to four histories that never shrink, on one fixed seed.",
			},
			Owns: []string{"campaign.go#campaigns.campaign"},
			Histories: Generated[[][]event]{
				Arbitrary:  gen.Slice(anyEvents, 1, 4),
				FixedSeeds: []uint64{1},
				Runs:       100,
				States:     []State{{Name: "a history fails before the last one"}, {Name: "every history passes"}},
				Constructed: []ConstructedHistory[[][]event]{
					{Name: "two failures", Enters: []string{"a history fails before the last one"}, Build: func(tests [][]event) [][]event {
						return append([][]event{{goesWell}, {breaksRefundLaw}, {breaksPaymentLaw}}, tests[0])
					}},
					{Name: "no failure", Enters: []string{"every history passes"}, Build: func(tests [][]event) [][]event {
						for i, events := range tests {
							tests[i] = allGoWell(events)
						}
						return tests
					}},
				},
			},
			Reached: func(tests [][]event, _, _ Trace) []string {
				ran, b := expectedCampaign(tests)
				switch {
				case b.On == "nothing":
					return []string{"every history passes"}
				case ran < len(tests):
					return []string{"a history fails before the last one"}
				}
				return nil
			},
			Model: func(tests [][]event, _ Trace) Trace {
				ran, b := expectedCampaign(tests)
				return Trace{{"ran", ran}, {"blame", b}}
			},
			Driver: func(_ context.Context, tests [][]event, observe Observe) error {
				ran, b, err := campaignOf(t, tests)
				if err == nil {
					observe("ran", ran)
					observe("blame", b)
				}
				return err
			},
			Check: Exact[[][]event],
			Calibrations: []Calibration[[][]event]{
				{Name: "the last failure is blamed", History: Constructed("two failures"), Law: "blame", Fault: alwaysBlames[[][]event](blame{On: "payment law"})},
			},
		},
	)
}

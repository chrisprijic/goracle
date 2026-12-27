// When a test fails, the runner blames the first thing that went wrong.
//
// Say a budget of $10 gets payments of $4, $6 and $1, and a bug refuses the
// $6. If the connection drops after that, the bug is still what the reader
// needs to see, and the dropped connection is reported as its cause. If the
// connection drops before the $6 is tried, nobody knows about the bug yet,
// so the connection gets the blame.
//
//	Run(t, refusesThenDrops)        // → the payment law is broken. Cause: connection reset
//	Run(t, dropsThenRefuses)        // → connection reset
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
// Limits: panics, undeclared states, probes, controlled clocks and shrinking
// change the blame as well, and have no history here.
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
	driverFails      event = "the driver fails"
	recordsNonData   event = "records something that is not data"
)

var everyEvent = []event{goesWell, breaksPaymentLaw, breaksRefundLaw, refunds, driverFails, recordsNonData}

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
				on = lawOf(e)
			}
		case refunds:
			refunded = true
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

func lawOf(e event) string {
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
				expected = append(expected, Observation{lawOf(e), recorded(e)})
			}
			return expected
		},
		Driver: func(_ context.Context, events []event, observe Observe) error {
			*ran++
			for _, e := range events {
				switch e {
				case goesWell, refunds:
					observe(lawOf(e), recorded(e))
				case breaksPaymentLaw, breaksRefundLaw:
					observe(lawOf(e), "wrong")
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

var anyEvents = gen.Slice(gen.ConstantFrom(everyEvent...), 0, 5)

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

// reports is a runner that always gives the same report.
func reports[P any](b blame) Fault[P] {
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
				Statement: "A failed history blames the first thing that went wrong: a broken law or the driver's error. " +
					"A driver's error after a broken law is reported as its cause. " +
					"A state that the history promised and never entered is blamed only when nothing else went wrong. " +
					"An observation that is not data is blamed alone, whatever came before it.",
				Authority: "docs/reference.md#what-gets-judged",
				Limits:    "Up to five events, two laws and one promised state. No panic, undeclared state, probe or controlled clock.",
			},
			Owns: []string{"judge.go#property.exec", "judge.go#property.judge", "judge.go#property.decide", "judge.go#recordedViolation", "campaign.go#property.try"},
			Histories: Generated[pretendTest]{
				Arbitrary: gen.Struct(
					gen.Field(func(p *pretendTest) *[]event { return &p.Events }, anyEvents),
					gen.Field(func(p *pretendTest) *bool { return &p.PromisesRefund }, gen.Bool()),
				),
				FixedSeeds: []uint64{1},
				Runs:       200,
				Fixed: []FixedHistory[pretendTest]{
					{Name: "a broken law, then the driver fails", History: pretendTest{Events: []event{goesWell, breaksPaymentLaw, driverFails}}},
					{Name: "the driver fails before a broken law", History: pretendTest{Events: []event{goesWell, driverFails, breaksPaymentLaw}}},
					{Name: "two broken laws", History: pretendTest{Events: []event{breaksPaymentLaw, breaksRefundLaw}}},
					{Name: "a broken law, then non-data", History: pretendTest{Events: []event{breaksPaymentLaw, recordsNonData}}},
					{Name: "a refund that never comes", History: pretendTest{Events: []event{goesWell}, PromisesRefund: true}},
				},
			},
			Model: func(test pretendTest, _ Trace) Trace { return Trace{{"blame", expectedBlame(test)}} },
			Driver: func(_ context.Context, test pretendTest, observe Observe) error {
				b, err := blameOf(t, test)
				if err == nil {
					observe("blame", b)
				}
				return err
			},
			Check: Exact[pretendTest],
			Calibrations: []Calibration[pretendTest]{
				{Name: "a broken law passes", History: Fixed("two broken laws"), Law: "blame", Fault: reports[pretendTest](blame{On: "nothing"})},
				{Name: "the last broken law is blamed", History: Fixed("two broken laws"), Law: "blame", Fault: reports[pretendTest](blame{On: "refund law"})},
				{Name: "the driver hides the law before it", History: Fixed("a broken law, then the driver fails"), Law: "blame", Fault: reports[pretendTest](blame{On: "driver"})},
				{Name: "the driver's later error is left out", History: Fixed("a broken law, then the driver fails"), Law: "blame", Fault: reports[pretendTest](blame{On: "payment law"})},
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
				Fixed: []FixedHistory[[][]event]{
					{Name: "two tests fail", History: [][]event{{goesWell}, {breaksRefundLaw}, {breaksPaymentLaw}}},
				},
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
				{Name: "the last failure is blamed", History: Fixed("two tests fail"), Law: "blame", Fault: reports[[][]event](blame{On: "payment law"})},
			},
		},
	)
}

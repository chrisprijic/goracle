// A driver can run its test on a clock that it controls, so that a wait of an
// hour takes no time. Then work that never stops would run for good. goracle
// gives the clock a budget, and a test that passes it fails.
//
// Say each payment waits 200 milliseconds, the budget is one second, and a retry
// loop never gives up.
//
//	pay $4                    // fine
//	pay $6, which is refused  // breaks the payment law
//	retry, for good           // the clock passes its second
//
// The report is about the refused payment, since that came first. Without it,
// the report says that the clock passed its budget. What the driver does after
// that is not judged. An error that it returns then is only the cause.
//
// The driver runs pretend tests on such a clock, through the real runner, and
// the model reads the same events. TestClockInPlainGo compares the two without
// the runner's help.
//
// Limits: how the clock works, such as two clocks in one test, a goroutine
// outside of it and a deadlock, belongs to the tests in clock_test.go. A wrong
// driver that spins belongs to runner.calibration, and two runs that spin at
// other places to runner.determinism.
package goracle

import (
	"context"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

var clockSituations = []situation[pretendTest]{
	onClock("a broken law, then a spin", false, breaksPaymentLaw, spinsClock),
	onClock("a spin, then a broken law", false, goesWell, spinsClock, breaksPaymentLaw),
	onClock("the driver fails right after a spin", false, goesWell, spinsClock, driverFails),
	onClock("a broken law, a spin, and the driver fails later", false, breaksRefundLaw, spinsClock, goesWell, driverFails),
	onClock("the driver fails before it can spin", false, goesWell, driverFails, spinsClock),
	onClock("a spin, then an undeclared state", false, spinsClock, misspellsState),
	onClock("an undeclared state, then a spin", false, misspellsState, spinsClock),
	onClock("a state, then a spin", false, refunds, spinsClock),
	onClock("the model panics on a trace that a spin cut short", true, breaksPaymentLaw, spinsClock, goesWell),
	onClock("the model panics when only the driver's error follows a spin", true, goesWell, spinsClock, driverFails),
	onClock("the check cannot read a trace that a spin cut short", false, breaksPaymentLaw, comparesTooDeep, spinsClock, goesWell),
	ending(onClock("the check cannot read a whole trace with a spin", false, comparesTooDeep, spinsClock)),
	ending(onClock("a strict model reads a whole trace with a spin", true, goesWell, spinsClock)),
	ending(onClock("the test takes exactly the budget", true, goesWell, goesWell, goesWell, goesWell, goesWell)),
}

// onClock is a test on a controlled clock whose events start in one way.
func onClock(name string, strictModel bool, start ...event) situation[pretendTest] {
	s := startsWith(name, strictModel, start...)
	return situation[pretendTest]{
		name:  name,
		holds: func(test pretendTest) bool { return test.Property.Clock != "" && s.holds(test) },
		build: func(test pretendTest) pretendTest {
			if test.Property.Clock == "" {
				test.Property.Clock = "it ticks"
			}
			test.Promises = nil
			return s.build(test)
		},
	}
}

// ending is s for a test that has no other events than those that s adds.
func ending(s situation[pretendTest]) situation[pretendTest] {
	built := func(test pretendTest) pretendTest { test.Events = nil; return s.build(test) }
	return situation[pretendTest]{
		name:  s.name,
		holds: func(test pretendTest) bool { return s.holds(test) && len(test.Events) == len(built(test).Events) },
		build: built,
	}
}

func TestClock(t *testing.T) {
	Run(t, Property[pretendTest, Trace]{
		ID: "runner.clock",
		Law: Law{
			Statement: "A driver whose controlled clock passes its budget fails its history under law bounded clock at checkpoint clock. " +
				"That ranks as the driver's error does: a broken law that was recorded before it decides. " +
				"An error that the driver returns after it does not decide, but it becomes the cause of what does. It cuts the trace short, even when it comes right after. " +
				"A model that panics on a trace that was cut short there fails the history with a ModelError, which keeps the driver's error.",
			Authority: "docs/reference.md#controlled-time",
			Limits:    "Up to five events, each of a fifth of the budget, and three ways to spin. One clock in each history. A driver that would end its goroutine returns an error instead. TestClockJudgesACallbackThatCannotReadItsTrace has the other ways in which a callback fails.",
		},
		Owns: []string{"judge.go#property.clocked", "clock.go#window.useClock", "clock.go#scope.watch", "clock.go#canceled"},
		Histories: Generated[pretendTest]{
			Arbitrary: gen.Struct(
				gen.Field(func(p *pretendTest) *pretendProperty { return &p.Property }, gen.Struct(
					gen.Field(func(p *pretendProperty) *bool { return &p.StrictModel }, gen.Bool()),
					gen.Field(func(p *pretendProperty) *bool { return &p.NamesReach }, gen.Bool()),
					gen.Field(func(p *pretendProperty) *string { return &p.Holds }, gen.Constant("nothing")),
					gen.Field(func(p *pretendProperty) *string { return &p.Fails }, anyFailure),
					gen.Field(func(p *pretendProperty) *string { return &p.Clock }, anyClock),
				)),
				gen.Field(func(p *pretendTest) *[]event { return &p.Events }, gen.Slice(gen.OneOf(
					gen.Weight(2, gen.Constant(spinsClock)), gen.Weight(2, gen.ConstantFrom(goesWell, refunds)), gen.Weight(3, gen.ConstantFrom(everyEvent...)),
				), 0, mostEvents)),
				gen.Field(func(p *pretendTest) *[]string { return &p.Promises }, anyPromises),
			),
			FixedSeeds:  []uint64{1},
			Runs:        200,
			States:      statesOf(clockSituations),
			Constructed: constructedFrom(clockSituations),
		},
		Reached: reachedIn(clockSituations),
		Model:   func(test pretendTest, _ Trace) Trace { return Trace{{"clock", expectedBlame(test)}} },
		Driver: func(_ context.Context, test pretendTest, observe Observe) error {
			b, err := blameOf(t, test)
			if err == nil {
				observe("clock", b)
			}
			return err
		},
		Check: Exact[pretendTest],
		Calibrations: []Calibration[pretendTest]{
			onClockBlames("a spin passes", "a state, then a spin", blame{On: "nothing"}),
			onClockBlames("a spin hides the law before it", "a broken law, then a spin", blame{On: "bounded clock"}),
			onClockBlames("a law after the spin counts", "a spin, then a broken law", blame{On: "payment law"}),
			onClockBlames("the driver's later error decides", "the driver fails right after a spin", blame{On: "driver"}),
			onClockBlames("the driver's later error is lost", "a broken law, a spin, and the driver fails later", blame{On: "refund law"}),
			onClockBlames("a spin hides the driver's earlier error", "the driver fails before it can spin", blame{On: "bounded clock", DriverToo: true}),
			onClockBlames("the driver's error alone cuts nothing", "the model panics when only the driver's error follows a spin", blame{On: "bounded clock", DriverToo: true}),
			onClockBlames("the model's panic is its own", "the model panics on a trace that a spin cut short", blame{On: "a panic of the model"}),
			onClockBlames("the encoding limit hides the spin", "the check cannot read a trace that a spin cut short", blame{On: "the encoding limit"}),
			onClockBlames("the last instant of the budget is a spin", "the test takes exactly the budget", blame{On: "bounded clock"}),
		},
	})
}

func onClockBlames(name, history string, wrong blame) Calibration[pretendTest] {
	return Calibration[pretendTest]{Name: name, History: Constructed(history), Law: "clock", Fault: alwaysReports[pretendTest](wrong)}
}

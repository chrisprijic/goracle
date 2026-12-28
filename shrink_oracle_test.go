// A failing unit shows a smaller example. It must be a smaller example of the
// failure that the unit found first, and not of another one that it met on the
// way.
//
// Say a budget of $10 can be overspent, and its driver also fails on no payments
// at all. The campaign draws 7 and 7, which overspends.
//
//	7, 7       overspends, so from here on only that counts
//	(nothing)  the driver fails: another failure, so it is not taken
//	4, 7       overspends: smaller, so go on from here
//	4          passes
//	0, 7       passes
//
// The unit shows 4 and 7, and its Replay line runs those alone.
//
// The driver runs a pretend campaign, whose generator offers known tests, and
// the model walks through the same tests. TestShrinkInPlainGo compares the two
// without the runner's help.
//
// Limits: the text of the report, a generator that panics and an error that
// needs a lock belong to TestChildFixtures. What a unit reports when a run
// takes longer than half of its time does too.
package goracle

import (
	"context"
	"fmt"
	"testing"
)

// kindOf is what a smaller test must fail with too. All that goes wrong in a
// driver or a callback is one kind.
func kindOf(b blame) string {
	switch b.On {
	case "driver", "the encoding limit", "a panic of the model":
		return "setup"
	}
	return b.On
}

func expectedShrink(c shrinkCase) (report shrinkReport) {
	run := func(test int, promises []string) blame {
		report.Ran = append(report.Ran, test)
		return expectedBlame(pretendTest{c.Property, c.Tests[test].Events, promises})
	}

	// The campaign stops at the first test that fails.
	draws := c.drawn()
	for i := range draws {
		test := draws[i]
		if !c.Random {
			test = draws[len(draws)-1-i]
		}
		report.Blame = run(test, c.Promises)
		if report.Blame.On != "nothing" {
			report.Shown, report.Path = test, fmt.Sprint(i)
			break
		}
	}
	if report.Blame.On == "nothing" || report.Blame.On == "timeout" {
		return shrinkReport{Ran: report.Ran, Blame: report.Blame}
	}

	// Then it moves to the first smaller test that fails the same way, and goes
	// on from there.
	first := kindOf(report.Blame)
	for moved := !c.PlantedBug; moved; {
		moved = false
		for i, smaller := range c.smaller(report.Shown) {
			if c.Timeout >= 0 && c.HalfAt > 0 && len(report.Ran) >= c.HalfAt {
				break // Half of the time is over.
			}
			blamed := run(smaller, nil) // It owes no states.
			if blamed.On == "timeout" {
				return shrinkReport{Ran: report.Ran, Blame: blamed}
			}
			if kindOf(blamed) == first {
				report.Blame, report.Shown, moved = blamed, smaller, true
				report.Path += fmt.Sprint(":", i)
				break
			}
		}
	}
	report.Replayed, report.ReplayBlame = []int{report.Shown}, report.Blame
	return report
}

func drawn(events ...event) shrinkTest {
	return shrinkTest{Events: events, InPlaceOf: lastOffering}
}

func offered(inPlaceOf int, events ...event) shrinkTest {
	return shrinkTest{Events: events, InPlaceOf: inPlaceOf}
}

// overspends is a campaign whose first example can shrink twice.
var overspends = []shrinkTest{
	drawn(breaksPaymentLaw, goesWell), offered(0, driverFails), offered(0, breaksPaymentLaw), offered(2), offered(2, breaksPaymentLaw),
}

var shrinkSituations = []situation[shrinkCase]{
	oneShrink("a smaller example fails another way", func(*shrinkCase) {}, overspends...),
	oneShrink("a smaller example breaks another law", func(*shrinkCase) {},
		drawn(breaksPaymentLaw), offered(0, breaksRefundLaw), offered(0, breaksPaymentLaw)),
	oneShrink("a smaller example enters an undeclared state", func(*shrinkCase) {},
		drawn(breaksPaymentLaw), offered(0, misspellsState, breaksPaymentLaw), offered(0, breaksPaymentLaw)),
	oneShrink("a model error becomes a panic of the model", func(c *shrinkCase) { c.Property.StrictModel = true },
		drawn(driverFails), offered(0, stopsEarly), offered(0, driverFails)),
	oneShrink("a driver error becomes bad data", func(*shrinkCase) {},
		drawn(driverFails), offered(0, recordsNonData), offered(0, driverFails)),
	oneShrink("a driver that panics becomes a comparison that is too deep", func(c *shrinkCase) { c.Property.Fails = "it panics" },
		drawn(driverFails), offered(0, comparesTooDeep)),
	oneShrink("a comparison that is too deep becomes a driver that ends its goroutine", func(c *shrinkCase) { c.Property.Fails = "it ends its goroutine" },
		drawn(comparesTooDeep), offered(0, driverFails)),
	// The smaller test is one that the campaign draws too, and it owes no
	// states all the same.
	oneShrink("a built example misses its state", func(c *shrinkCase) { c.Random, c.Promises = true, []string{"used up"} },
		drawn(refunds), shrinkTest{Events: []event{refunds}, AlsoDrawn: true}),
	oneShrink("another unit fails another way", func(c *shrinkCase) { c.Random = true },
		drawn(breaksPaymentLaw), drawn(breaksRefundLaw), offered(0, breaksRefundLaw), offered(0, breaksPaymentLaw)),
	oneShrink("half of the time passes in a run", func(c *shrinkCase) { c.HalfAt = 3 }, overspends...),
	oneShrink("half of the time passes in the generator", func(c *shrinkCase) { c.HalfAt, c.Slow = 2, true }, overspends...),
	oneShrink("there is no timeout", func(c *shrinkCase) { c.HalfAt, c.Timeout = 1, NoTimeout }, overspends...),
	oneShrink("a copy with a planted bug", func(c *shrinkCase) { c.PlantedBug = true }, overspends...),
}

func TestShrink(t *testing.T) {
	Run(t, Property[shrinkCase, Trace]{
		ID: "runner.shrink",
		Law: Law{
			Statement: "A failing unit reports the kind of its own first failure, and the law when it broke one, whatever another unit finds. " +
				"The example that it shows still fails that way. A smaller example that fails another way counts as passing. " +
				"Only a built example owes the states that it names, so one that misses them never shrinks. " +
				"Once half of its timeout has passed, a unit starts no smaller example, and reports what it has. " +
				"With a negative timeout, which is none, it goes on until no smaller example fails that way. " +
				"In a copy with a planted bug, a unit stops at its first failure and shows that example. " +
				"The Replay line runs the example that is shown, once and alone, and it fails the same way.",
			Authority: "docs/reference.md#replay",
			Limits:    "Up to ten tests, of up to two events each. All errors of a driver are one kind.",
		},
		Owns: []string{"shrink.go#campaigns.shrink", "campaign.go#campaigns.replay", "campaign.go#nth", "unit.go#unitState.driverKind"},
		Histories: Generated[shrinkCase]{
			Arbitrary:   anyShrinkCase,
			FixedSeeds:  []uint64{1},
			Runs:        300,
			States:      statesOf(shrinkSituations),
			Constructed: constructedFrom(shrinkSituations),
		},
		Reached: reachedIn(shrinkSituations),
		Model:   func(c shrinkCase, _ Trace) Trace { return Trace{{"shrink", expectedShrink(c)}} },
		Driver: func(_ context.Context, c shrinkCase, observe Observe) error {
			report, err := shrinkOf(t, c)
			if err == nil {
				observe("shrink", report)
			}
			return err
		},
		Check: Exact[shrinkCase],
		Calibrations: []Calibration[shrinkCase]{
			shrinksWrong("the smallest example is of another failure", "a smaller example fails another way", func(r *shrinkReport) {
				r.Ran, r.Blame, r.Shown, r.Path = r.Ran[:2], blame{On: "driver"}, 1, "0:0"
			}),
			shrinksWrong("the example is not the one that the failure is of", "a smaller example fails another way", func(r *shrinkReport) { r.Shown = 0 }),
			shrinksWrong("another law is as good", "a smaller example breaks another law", func(r *shrinkReport) { r.Blame.On = "refund law" }),
			shrinksWrong("the first failure of another unit decides", "another unit fails another way", func(r *shrinkReport) { r.Blame.On = "refund law" }),
			shrinksWrong("a smaller example runs too late", "half of the time passes in the generator", func(r *shrinkReport) { r.Ran = append(r.Ran, 2) }),
			shrinksWrong("it stops without a timeout", "there is no timeout", func(r *shrinkReport) { r.Ran, r.Shown, r.Path = r.Ran[:1], 0, "0" }),
			shrinksWrong("a copy with a planted bug shrinks", "a copy with a planted bug", func(r *shrinkReport) { r.Ran = append(r.Ran, 1) }),
			shrinksWrong("the Replay line shrinks again", "a smaller example fails another way", func(r *shrinkReport) { r.Replayed = append(r.Replayed, 3) }),
			shrinksWrong("the Replay line passes", "a smaller example fails another way", func(r *shrinkReport) { r.ReplayBlame.On = "nothing" }),
		},
	})
}

// shrinksWrong is a runner that reports something else.
func shrinksWrong(name, history string, change func(*shrinkReport)) Calibration[shrinkCase] {
	return Calibration[shrinkCase]{
		Name: name, History: Constructed(history), Law: "shrink",
		Fault: Corrupt(func(trace Trace, _ shrinkCase) (Trace, bool) {
			report := trace[0].Value.(shrinkReport)
			change(&report)
			trace[0].Value = report
			return trace, true
		}),
	}
}

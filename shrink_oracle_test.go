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
// Limits: the text of the report, a generator that panics, an error that needs
// a lock and a run that takes longer than half of the time belong to
// TestChildFixtures, a history that is too deep to copy to
// TestShrinkSkipsWhatItCannotCopy, and a deadlock to testdata/evidence.
package goracle

import (
	"context"
	"fmt"
	"testing"
)

// kindOf is what a smaller test must fail with too. An error, a panic or a
// value too deep to compare is one kind, wherever it happens. Data that goracle
// cannot keep, and a model that panics on a trace that an error cut short, are
// kinds of their own.
func kindOf(b blame) string {
	switch b.On {
	case "driver", "the encoding limit", "a panic of the model":
		return "setup"
	}
	return b.On
}

func expectedShrink(c shrinkCase) shrinkReport {
	var report unitReport
	run := func(test int, promises []string) blame {
		report.Ran = append(report.Ran, test)
		return expectedBlame(pretendTest{c.Property, c.Tests[test].Events, promises})
	}

	// The campaign stops at the first test that fails.
	for i, test := range c.drawn() {
		report.Blame = run(test, c.Promises)
		if report.Blame.On != "nothing" {
			report.Shown, report.Path = test, fmt.Sprint(i)
			break
		}
	}
	if report.Blame.On == "nothing" {
		return shrinkReport{Campaign: report}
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
			if kindOf(blamed) == first {
				report.Blame, report.Shown, moved = blamed, smaller, true
				report.Path += fmt.Sprint(":", i)
				break
			}
		}
	}
	replay := report
	replay.Ran = []int{report.Shown}
	return shrinkReport{report, replay}
}

func drawn(events ...event) shrinkTest { return shrinkTest{Events: events} }

// smaller is offered in place of the test that is that many before it.
func smaller(back int, events ...event) shrinkTest { return shrinkTest{Events: events, Back: back} }

// overspends is a campaign whose first example can shrink twice: to the third
// test, and from there to the last one.
var overspends = []shrinkTest{
	drawn(breaksPaymentLaw, goesWell), smaller(1, driverFails), smaller(2, breaksPaymentLaw), smaller(1, goesWell), smaller(2, breaksPaymentLaw),
}

var shrinkSituations = []situation[shrinkCase]{
	oneShrink("a smaller example fails another way", func(*shrinkCase) {}, overspends...),
	oneShrink("a smaller example breaks another law", func(*shrinkCase) {},
		drawn(breaksPaymentLaw), smaller(1, breaksRefundLaw), smaller(2, breaksPaymentLaw)),
	oneShrink("a smaller example enters an undeclared state", func(*shrinkCase) {},
		drawn(breaksPaymentLaw), smaller(1, misspellsState, breaksPaymentLaw), smaller(2, breaksPaymentLaw)),
	oneShrink("the fifth smaller example is the first that fails the same way", func(*shrinkCase) {},
		drawn(breaksPaymentLaw), smaller(1, breaksRefundLaw), smaller(2, driverFails), smaller(3, breaksRefundLaw), smaller(4, driverFails), smaller(5, breaksPaymentLaw)),
	oneShrink("the example shrinks seven times", func(*shrinkCase) {},
		drawn(breaksPaymentLaw), smaller(1, breaksPaymentLaw), smaller(1, breaksPaymentLaw), smaller(1, breaksPaymentLaw),
		smaller(1, breaksPaymentLaw), smaller(1, breaksPaymentLaw), smaller(1, breaksPaymentLaw), smaller(1, breaksPaymentLaw)),
	oneShrink("the second drawn test fails", func(*shrinkCase) {},
		drawn(goesWell), drawn(breaksPaymentLaw), smaller(1, breaksPaymentLaw)),
	oneShrink("a model error becomes a panic of the model", func(c *shrinkCase) { c.Property.StrictModel = true },
		drawn(driverFails), smaller(1, stopsEarly), smaller(2, driverFails)),
	oneShrink("a driver error becomes bad data", func(*shrinkCase) {},
		drawn(driverFails), smaller(1, recordsNonData), smaller(2, driverFails)),
	oneShrink("a value that is too deep becomes bad data", func(*shrinkCase) {},
		drawn(recordsTooDeep), smaller(1, recordsNonData), smaller(2, driverFails)),
	oneShrink("a driver that panics becomes a comparison that is too deep", func(c *shrinkCase) { c.Property.Fails = "it panics" },
		drawn(driverFails), smaller(1, comparesTooDeep)),
	oneShrink("a comparison that is too deep becomes a driver that ends its goroutine", func(c *shrinkCase) { c.Property.Fails = "it ends its goroutine" },
		drawn(comparesTooDeep), smaller(1, driverFails)),
	oneShrink("a clock that spins shrinks to another that does", func(c *shrinkCase) { c.Property.Clock, c.Property.Fails = "it ticks", "" },
		drawn(spinsClock, goesWell), smaller(1, breaksPaymentLaw, spinsClock), smaller(2, driverFails), smaller(3, spinsClock, driverFails)),
	// The smaller test is one that the campaign draws too, and it owes no
	// states all the same.
	oneShrink("a built example misses its state", func(c *shrinkCase) { c.Random, c.Promises = true, []string{"used up"} },
		drawn(refunds), shrinkTest{Events: []event{refunds}, Back: 1, AlsoDrawn: true}),
	oneShrink("another unit fails another way", func(c *shrinkCase) { c.Random = true },
		drawn(breaksPaymentLaw), smaller(1, breaksRefundLaw), smaller(2, breaksPaymentLaw), drawn(breaksRefundLaw)),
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
			Limits:    "Up to ten tests that all end in time, of up to two events each. All errors of a driver are one kind, and a deadlock is left out.",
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
				r.Campaign.Blame, r.Campaign.Shown, r.Campaign.Path = blame{On: "driver"}, 1, "0:0"
			}),
			shrinksWrong("the example is not the one that the failure is of", "a smaller example fails another way", func(r *shrinkReport) { r.Campaign.Shown = 0 }),
			shrinksWrong("another law is as good", "a smaller example breaks another law", func(r *shrinkReport) { r.Campaign.Blame.On = "refund law" }),
			shrinksWrong("the first failure of another unit decides", "another unit fails another way", func(r *shrinkReport) { r.Campaign.Blame.On = "refund law" }),
			shrinksWrong("a smaller example runs too late", "half of the time passes in the generator", func(r *shrinkReport) { r.Campaign.Ran = append(r.Campaign.Ran, 2) }),
			shrinksWrong("it stops without a timeout", "there is no timeout", func(r *shrinkReport) {
				r.Campaign.Ran, r.Campaign.Shown, r.Campaign.Path = r.Campaign.Ran[:1], 0, "0"
			}),
			shrinksWrong("a copy with a planted bug shrinks", "a copy with a planted bug", func(r *shrinkReport) { r.Campaign.Ran = append(r.Campaign.Ran, 1) }),
			shrinksWrong("the Replay line shrinks again", "a smaller example fails another way", func(r *shrinkReport) { r.Replay.Ran = append(r.Replay.Ran, 3) }),
			shrinksWrong("the Replay line passes", "a smaller example fails another way", func(r *shrinkReport) { r.Replay = unitReport{Ran: r.Replay.Ran, Blame: blame{On: "nothing"}} }),
			shrinksWrong("the Replay line runs the first draw", "the second drawn test fails", func(r *shrinkReport) { r.Replay = unitReport{Ran: []int{0}, Blame: blame{On: "nothing"}} }),
			shrinksWrong("the Replay line shows another path", "a smaller example fails another way", func(r *shrinkReport) { r.Replay.Path = "0" }),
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

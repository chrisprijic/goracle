// A test that cannot fail proves nothing, so a calibration makes it fail on
// purpose, and goracle checks that it does for the right reason.
//
// Say a budget of $10 gets payments of $4 and $6, and the test records the
// balance after each. Its check forgot to compare the balances, so it passes
// whatever they are. A calibration adds $1 to the first one and says that law
// "balance" must complain.
//
//	History: Fixed("4 then 6")  // the check compares balances → passes
//	History: Fixed("4 then 6")  // the check forgot them       → "the check passed it"
//	History: Fixed("4 then 6")  // Law: "paid"                 → "the check reported law balance"
//	History: Fixed("4 then 6")  // the real code already fails → "selected clean run failed"
//	History: Fixed("nothing")   // there is no balance         → "selected corruption did not apply"
//	History: Fixed("4 than 6")  // a typo                      → the property does not load
//
// The driver plants wrong answers in pretend tests, through the real runner,
// and the model works out what comes of them from their events.
// TestCalibrationInPlainGo compares the two without the runner's help.
//
// Limits: a wrong answer adds observations to a right one.
package goracle

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

var anyPlantedAnswer = gen.Struct(
	gen.Field(func(c *plantedAnswer) *pretendProperty { return &c.Property }, gen.Struct(
		gen.Field(func(p *pretendProperty) *bool { return &p.StrictModel }, gen.Bool()),
		gen.Field(func(p *pretendProperty) *bool { return &p.NamesReach }, gen.Bool()),
		gen.Field(func(p *pretendProperty) *bool { return &p.TiesProbes }, gen.Bool()),
		gen.Field(func(p *pretendProperty) *string { return &p.Holds }, gen.ConstantFrom("nothing", "NaN", "negative zero", "a map")),
		gen.Field(func(p *pretendProperty) *string { return &p.Clock }, gen.OneOf(gen.Weight(3, gen.Constant("")), anyClock)),
	)),
	gen.Field(func(c *plantedAnswer) *[][]event { return &c.Tests }, gen.Slice(anyCleanEvents, 1, 3)),
	gen.Field(func(c *plantedAnswer) *choice { return &c.Choice }, gen.ConstantFrom(everyChoice...)),
	gen.Field(func(c *plantedAnswer) *int { return &c.Chosen }, gen.Integer(0, 2)),
	gen.Field(func(c *plantedAnswer) *[]string { return &c.Promises }, gen.UniqueSlice(gen.ConstantFrom("refunded", "from cache"), itself[string], 0, 2)),
	gen.Field(func(c *plantedAnswer) *bool { return &c.WrongDriver }, gen.Bool()),
	gen.Field(func(c *plantedAnswer) *[]event { return &c.Adds }, gen.Slice(gen.ConstantFrom(breaksPaymentLaw, breaksPaymentLaw, breaksPaymentLaw, breaksRefundLaw, mixesUpLaws, cannotBeRead, driverFails, recordsNonData, spinsClock, spinsClock), 0, 3)),
	gen.Field(func(c *plantedAnswer) *bool { return &c.OnlyRefunds }, gen.Bool()),
	gen.Field(func(c *plantedAnswer) *string { return &c.Law }, gen.ConstantFrom("payment law", "payment law", "bounded clock")),
	gen.Field(func(c *plantedAnswer) *string { return &c.Difference }, gen.ConstantFrom("none", "text that it has", "text that it lacks", "a pattern that it matches", "a pattern that it misses", "that it is about the second")),
)

// anyCleanEvents draws mostly events that fail no test, since a wrong answer
// is judged only after a clean run that passes.
var anyCleanEvents = gen.Slice(gen.ConstantFrom(slices.Concat(cacheEvents, slices.Repeat([]event{goesWell, refunds}, 12))...), 0, 3)

var paid, wronglyPaid = [][]event{{goesWell}}, []event{breaksPaymentLaw}

var calibrationSituations = []situation[plantedAnswer]{
	planted("the check catches a changed trace", plantedAnswer{Tests: paid, Choice: byName, Adds: wronglyPaid}),
	planted("the check catches a wrong driver on a fresh copy", plantedAnswer{Tests: paid, Choice: byConstruction, WrongDriver: true, Adds: wronglyPaid}),
	planted("the check passes the wrong answer", plantedAnswer{Tests: paid, Choice: byName}),
	planted("a changed trace keeps the probes", plantedAnswer{Property: pretendProperty{TiesProbes: true}, Tests: [][]event{{asksAgain, hitsCache}}, Choice: byName}),
	planted("the check reports another law", plantedAnswer{Tests: paid, Choice: byIndex, Adds: []event{breaksRefundLaw}}),
	planted("the check reports another law at the same place", plantedAnswer{Tests: paid, Choice: byName, Adds: []event{mixesUpLaws}}),
	planted("the check panics on the wrong answer", plantedAnswer{Tests: paid, Choice: byName, WrongDriver: true, Adds: []event{cannotBeRead}}),
	planted("the check reports another difference", plantedAnswer{Tests: paid, Choice: byLabel, Adds: wronglyPaid, Difference: "text that it lacks"}),
	planted("the clean run fails", plantedAnswer{Tests: [][]event{{breaksPaymentLaw}}, Choice: byName, Adds: wronglyPaid}),
	planted("the chosen history misses its state", plantedAnswer{Tests: paid, Choice: byName, Promises: []string{"refunded"}, Adds: wronglyPaid}),
	planted("the chosen history misses one of two states", plantedAnswer{Property: pretendProperty{TiesProbes: true}, Tests: [][]event{{refunds}}, Choice: byConstruction, Promises: []string{"refunded", "from cache"}, Adds: wronglyPaid}),
	planted("there is nothing to change", plantedAnswer{Tests: paid, Choice: byName, OnlyRefunds: true, Adds: wronglyPaid}),
	planted("the wrong driver fails", plantedAnswer{Tests: paid, Choice: byName, WrongDriver: true, Adds: []event{driverFails}}),
	planted("the wrong driver breaks the law and then spins", plantedAnswer{Tests: paid, Choice: byName, WrongDriver: true, Adds: []event{breaksPaymentLaw, spinsClock}}),
	planted("the wrong driver breaks the law, spins and fails", plantedAnswer{Tests: paid, Choice: byConstruction, WrongDriver: true, Adds: []event{breaksPaymentLaw, spinsClock, driverFails}}),
	planted("the wrong driver only spins", plantedAnswer{Tests: paid, Choice: byName, WrongDriver: true, Adds: []event{spinsClock}, Law: "bounded clock"}),
	planted("the clean run spins", plantedAnswer{Property: pretendProperty{Clock: "it ticks"}, Tests: [][]event{{spinsClock}}, Choice: byName, Adds: wronglyPaid}),
	planted("a search passes over a history that spins", plantedAnswer{Property: pretendProperty{Clock: "it ticks"}, Tests: [][]event{{spinsClock}, {goesWell}}, Choice: searches, Adds: wronglyPaid}),
	planted("a search finds a history that passes", plantedAnswer{Tests: [][]event{{breaksPaymentLaw}, {goesWell}}, Choice: searches, Adds: wronglyPaid}),
	planted("a search judges one changed trace", plantedAnswer{Tests: [][]event{{refunds, refunds}, {refunds}}, Choice: searches, Adds: wronglyPaid, Difference: "that it is about the second"}),
	planted("a search judges a changed trace with its probes", plantedAnswer{Property: pretendProperty{TiesProbes: true}, Tests: [][]event{{goesWell}, {refunds, asksAgain, hitsCache}}, Chosen: 1, Choice: searches, OnlyRefunds: true}),
	planted("a search goes on to the next wrong driver", plantedAnswer{Tests: [][]event{{refunds, refunds}, {refunds}}, Choice: searches, WrongDriver: true, Adds: wronglyPaid, Difference: "that it is about the second"}),
	planted("a search finds nothing", plantedAnswer{Tests: [][]event{{breaksPaymentLaw}}, Choice: searchesCases, WrongDriver: true, Adds: wronglyPaid}),
}

// planted holds for every answer that ends as c does, by the same means: the
// choice, the kind of fault, probes, as many states, and as many histories.
func planted(name string, c plantedAnswer) situation[plantedAnswer] {
	c.Property.Holds, c.Law, c.Difference = "nothing", cmp.Or(c.Law, "payment law"), cmp.Or(c.Difference, "none")
	return situation[plantedAnswer]{
		name: name,
		holds: func(other plantedAnswer) bool {
			got, want := expectedCalibration(other), expectedCalibration(c)
			return other.Choice == c.Choice && other.WrongDriver == c.WrongDriver && other.probed() == c.probed() && other.spins() == c.spins() && other.Law == c.Law && len(other.possible().Promises) == len(c.possible().Promises) && got.Says == want.Says &&
				min(len(got.Ran), 2) == min(len(want.Ran), 2) && min(len(got.RanWrong), 2) == min(len(want.RanWrong), 2)
		},
		build: func(plantedAnswer) plantedAnswer { return c },
	}
}

// probed says that the chosen history calls the probe of a state.
func (c plantedAnswer) probed() bool {
	c = c.possible()
	return c.Property.TiesProbes && slices.Contains(c.Tests[c.Chosen], asksAgain)
}

// spins says whether a history spins, and what the wrong driver adds to a spin.
func (c plantedAnswer) spins() (all [2]string) {
	c = c.possible()
	if slices.ContainsFunc(c.Tests, func(events []event) bool { return c.Property.stopped(events) == "the clock" }) {
		all[0] = "the clock"
	}
	if slices.Contains(c.Adds, spinsClock) {
		all[1] = fmt.Sprint(c.Adds)
	}
	return all
}

func TestCalibration(t *testing.T) {
	Run(t, Property[plantedAnswer, Trace]{
		ID: "runner.calibration",
		Law: Law{
			Statement: "A calibration runs its chosen history and no other. " +
				"The clean run must pass and enter the states that the history names. " +
				"The wrong answer must then apply, and the check must report exactly the named law, with the named difference if there is one. " +
				"A changed trace reuses the clean run and its probes. " +
				"A wrong driver gets one run of its own, on a copy that is built and resolved again from the same base, and a law that it breaks before it fails, or before its clock spins, still counts. " +
				"With no chosen history, a changed trace is judged on the first history that passes and that it applies to. " +
				"A wrong driver is judged on each that passes, until one is caught. " +
				"A search takes the cases, or the fixed histories, one of each construction and 100 drawn ones, in this order. " +
				"A failure names the calibration and the history, and keeps its cause.",
			Authority: "docs/reference.md#histories-and-reach",
			Limits:    "One to three histories of up to three events, and a wrong answer that adds up to three events.",
		},
		Owns: []string{"calibrate.go#property.bound", "calibrate.go#property.search", "calibrate.go#Calibration.rejects", "calibrate.go#campaigns.candidates"},
		Histories: Generated[plantedAnswer]{
			Arbitrary:   anyPlantedAnswer,
			FixedSeeds:  []uint64{1},
			Runs:        200,
			States:      statesOf(calibrationSituations),
			Constructed: constructedFrom(calibrationSituations),
		},
		Reached: reachedIn(calibrationSituations),
		Model:   func(c plantedAnswer, _ Trace) Trace { return Trace{{"calibration", expectedCalibration(c)}} },
		Driver: func(_ context.Context, c plantedAnswer, observe Observe) error {
			report, err := calibrationOf(t, c)
			if err == nil {
				observe("calibration", report)
			}
			return err
		},
		Check: Exact[plantedAnswer],
		Calibrations: []Calibration[plantedAnswer]{
			reports("a check that passes will do", "the check passes the wrong answer", func(r *calibrationReport) { r.Says, r.On = "caught", "" }),
			reports("any law will do", "the check reports another law", func(r *calibrationReport) { r.Says, r.On = "caught", "" }),
			reports("a checkpoint named like the law will do", "the check reports another law at the same place", func(r *calibrationReport) { r.Says, r.On = "caught", "" }),
			reports("a panic counts as caught", "the check panics on the wrong answer", func(r *calibrationReport) { r.Says, r.On, r.Cause = "caught", "", blame{} }),
			reports("the wrong driver gets the same plan", "the check catches a wrong driver on a fresh copy", func(r *calibrationReport) { r.Plans = 1 }),
			reports("any difference will do", "the check reports another difference", func(r *calibrationReport) { r.Says, r.On = "caught", "" }),
			reports("the clean run may fail", "the clean run fails", func(r *calibrationReport) { r.Says, r.On, r.Cause = "caught", "", blame{} }),
			reports("a missed state is ignored", "the chosen history misses its state", func(r *calibrationReport) { r.Says, r.On = "caught", "" }),
			reports("the wrong driver gets the same copy", "the check catches a wrong driver on a fresh copy", func(r *calibrationReport) { r.Built = r.Built[:1] }),
			reports("a changed trace needs another run", "the check catches a changed trace", func(r *calibrationReport) { r.Ran = append(r.Ran, r.Ran...) }),
			reports("a changed trace loses the probes", "a changed trace keeps the probes", func(r *calibrationReport) { r.Says = "wrong law" }),
			reports("a search loses the probes", "a search judges a changed trace with its probes", func(r *calibrationReport) { r.Says = "wrong law" }),
			reports("one of two states will do", "the chosen history misses one of two states", func(r *calibrationReport) { r.Says, r.On = "caught", "" }),
			reports("a search gives up on the first wrong driver", "a search goes on to the next wrong driver", func(r *calibrationReport) { r.Says, r.On = "wrong difference", "fixed history: 0" }),
			reports("a spin hides the law before it", "the wrong driver breaks the law and then spins", func(r *calibrationReport) { r.Says, r.On = "wrong law", "fixed history: 0" }),
			reports("the wrong driver may not spin", "the wrong driver only spins", func(r *calibrationReport) { r.Says, r.On = "the wrong answer failed", "fixed history: 0" }),
			reports("the clean run may spin", "the clean run spins", func(r *calibrationReport) { r.Says, r.On, r.Cause = "caught", "", blame{} }),
			reports("a search that finds nothing passes", "a search finds nothing", func(r *calibrationReport) { r.Says = "caught" }),
		},
	})
}

// reports is a runner whose report about a calibration is changed.
func reports(name, history string, change func(*calibrationReport)) Calibration[plantedAnswer] {
	return Calibration[plantedAnswer]{
		Name: name, History: Constructed(history), Law: "calibration",
		Fault: Corrupt(func(trace Trace, _ plantedAnswer) (Trace, bool) {
			report := trace[0].Value.(calibrationReport)
			change(&report)
			trace[0].Value = report
			return trace, true
		}),
	}
}

// When a test fails, the runner reports the first thing that went wrong,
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
//	Run(t, modelNeedsAllPayments)   // → the model panicked on a trace that the driver's error cut short
//	Run(t, refusesThenRecordsAFunc) // → a func is not data
//	Run(t, refundNeverComes)        // → did not enter refunded
//	Run(t, manyLists)               // → the first list of payments that fails
//
// To check this, the driver runs pretend tests, whose events are known in
// advance, through the real runner. The model reads the same events in order
// and says what to blame.
//
// The runner under test also judges this oracle, so a runner that lets a
// broken law pass would let these histories pass too. TestVerdictInPlainGo
// compares the runner with the same model without its help.
//
// Limits: every pretend test uses Exact as its check. Panics other than the
// model's, probes, controlled clocks, values past the encoding limit and
// shrinking change the verdict as well, and have no history here.
package goracle

import (
	"context"
	"slices"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// A pretendTest is one fixed history of a pretend property.
type pretendTest struct {
	Property pretendProperty
	Events   []event
	// PromisesRefund says that the history names the state refunded.
	PromisesRefund bool
}

func expectedBlame(test pretendTest) blame {
	b, entered := expectedOutcome(test.Property, test.Events)
	if b.On == "nothing" && test.PromisesRefund && !slices.Contains(entered, "refunded") {
		return blame{On: "never refunded"}
	}
	return b
}

func blameOf(t *testing.T, test pretendTest) (blame, error) {
	r := &pretendRun{property: test.Property, tests: [][]event{test.Events}}
	fixed := FixedHistory[pretendHistory]{Name: "test", History: r.history(0)}
	if test.PromisesRefund {
		fixed.Enters = []string{"refunded"}
	}
	units, err := r.units(t, r.declare(Generated[pretendHistory]{
		Arbitrary: r.inOrder(new(int)),
		Runs:      1,
		Fixed:     []FixedHistory[pretendHistory]{fixed},
		Measured:  []State{{Name: "refunded"}, {Name: "used up"}},
	}))
	if err != nil {
		return blame{}, err
	}
	return r.run(t, units, "fixed history: test"), nil
}

// verdictSituations are what the verdict of one history depends on.
var verdictSituations = []situation[pretendTest]{
	startsWith("a broken law, then the driver fails", false, breaksPaymentLaw, driverFails),
	startsWith("the driver fails before a broken law", false, goesWell, driverFails, breaksPaymentLaw),
	startsWith("two broken laws", false, breaksPaymentLaw, breaksRefundLaw),
	startsWith("a broken law, then non-data", false, breaksPaymentLaw, recordsNonData),
	startsWith("the driver stops early", false, goesWell, stopsEarly),
	startsWith("the model panics on a trace cut short", true, breaksPaymentLaw, driverFails),
	{
		name:  "a promised refund never comes",
		holds: func(test pretendTest) bool { return expectedBlame(test).On == "never refunded" },
		build: func(test pretendTest) pretendTest {
			test.PromisesRefund = true
			test.Events = allGoWell(test.Events)
			return test
		},
	},
}

// startsWith is a test whose events start in one way.
func startsWith(name string, strictModel bool, start ...event) situation[pretendTest] {
	return situation[pretendTest]{
		name: name,
		holds: func(test pretendTest) bool {
			return test.Property.StrictModel == strictModel && len(test.Events) >= len(start) && slices.Equal(test.Events[:len(start)], start)
		},
		build: func(test pretendTest) pretendTest {
			events := slices.Concat(start, test.Events)
			test.Property.StrictModel = strictModel
			test.Events = events[:min(len(events), mostEvents)]
			return test
		},
	}
}

func allGoWell(events []event) []event { return slices.Repeat([]event{goesWell}, len(events)) }

// anyCampaign draws one to four tests.
var anyCampaign = gen.Struct(
	gen.Field(func(c *pretendCampaign) *pretendProperty { return &c.Property }, anyProperty),
	gen.Field(func(c *pretendCampaign) *[][]event { return &c.Tests }, gen.Slice(anyEvents, 1, 4)),
	gen.Field(func(c *pretendCampaign) *bool { return &c.PromisesRefund }, gen.Bool()),
)

// alwaysReports is a runner that gives every history the same report.
func alwaysReports[P any](report any) Fault[P] {
	return Corrupt(func(trace Trace, _ P) (Trace, bool) {
		trace[len(trace)-1].Value = report
		return trace, true
	})
}

func TestVerdict(t *testing.T) {
	Run(t,
		Property[pretendTest, Trace]{
			ID: "runner.verdict",
			Law: Law{
				Statement: "A history fails with a violation of a law exactly when it breaks that law first, whatever values the history holds. " +
					"A driver's error decides before a later broken law, a broken law before a state that the history names and never enters. " +
					"A driver's error after a broken law becomes its cause. " +
					"A model must accept any prefix of a trace: one that panics on a trace that the driver's error cut short fails the history with a ModelError. " +
					"An observation that is not data decides alone.",
				Authority: "docs/reference.md#what-gets-judged",
				Limits:    "Up to five events, two laws, and one named state of a fixed history. The check is Exact. No probe, controlled clock or value past the encoding limit.",
			},
			Owns: []string{"judge.go#property.exec", "judge.go#property.judge", "judge.go#property.decide", "judge.go#recordedViolation", "campaign.go#property.try"},
			Histories: Generated[pretendTest]{
				Arbitrary: gen.Struct(
					gen.Field(func(p *pretendTest) *pretendProperty { return &p.Property }, anyProperty),
					gen.Field(func(p *pretendTest) *[]event { return &p.Events }, anyEvents),
					gen.Field(func(p *pretendTest) *bool { return &p.PromisesRefund }, gen.Bool()),
				),
				FixedSeeds:  []uint64{1},
				Runs:        200,
				States:      statesOf(verdictSituations),
				Constructed: constructedFrom(verdictSituations),
			},
			Reached: reachedIn(verdictSituations),
			Model:   func(test pretendTest, _ Trace) Trace { return Trace{{"verdict", expectedBlame(test)}} },
			Driver: func(_ context.Context, test pretendTest, observe Observe) error {
				b, err := blameOf(t, test)
				if err == nil {
					observe("verdict", b)
				}
				return err
			},
			Check: Exact[pretendTest],
			Calibrations: []Calibration[pretendTest]{
				{Name: "a missing observation passes", History: Constructed("the driver stops early"), Law: "verdict", Fault: alwaysReports[pretendTest](blame{On: "nothing"})},
				{Name: "a broken law passes", History: Constructed("two broken laws"), Law: "verdict", Fault: alwaysReports[pretendTest](blame{On: "nothing"})},
				{Name: "the last broken law is blamed", History: Constructed("two broken laws"), Law: "verdict", Fault: alwaysReports[pretendTest](blame{On: "refund law"})},
				{Name: "the driver hides the law before it", History: Constructed("a broken law, then the driver fails"), Law: "verdict", Fault: alwaysReports[pretendTest](blame{On: "driver"})},
				{Name: "the driver's later error is left out", History: Constructed("a broken law, then the driver fails"), Law: "verdict", Fault: alwaysReports[pretendTest](blame{On: "payment law"})},
				{Name: "the driver hides the model's panic", History: Constructed("the model panics on a trace cut short"), Law: "verdict", Fault: alwaysReports[pretendTest](blame{On: "driver"})},
			},
		},
		Property[pretendCampaign, Trace]{
			ID: "runner.verdict-campaign",
			Law: Law{
				Statement: "A campaign runs its histories in order, and its first failing history decides its verdict.",
				Authority: "docs/reference.md#what-gets-judged",
				Limits:    "One to four histories that never shrink, on one fixed seed.",
			},
			Owns: []string{"campaign.go#campaigns.campaign", "campaign.go#property.try"},
			Histories: Generated[pretendCampaign]{
				Arbitrary:   anyCampaign,
				FixedSeeds:  []uint64{1},
				Runs:        100,
				States:      statesOf(campaignSituations),
				Constructed: constructedFrom(campaignSituations),
			},
			Reached: reachedIn(campaignSituations),
			Model: func(c pretendCampaign, _ Trace) Trace {
				report := expectedCampaign(c)
				return Trace{{"ran", report.Ran}, {"verdict", report.Blame}}
			},
			Driver: func(_ context.Context, c pretendCampaign, observe Observe) error {
				report, err := campaignOf(t, c)
				if err == nil {
					observe("ran", report.Ran)
					observe("verdict", report.Blame)
				}
				return err
			},
			Check: Exact[pretendCampaign],
			Calibrations: []Calibration[pretendCampaign]{
				{Name: "the last failure is blamed", History: Constructed("two histories fail"), Law: "verdict", Fault: alwaysReports[pretendCampaign](blame{On: "payment law"})},
				{Name: "a missed state passes", History: Constructed("a built history misses its state"), Law: "verdict", Fault: alwaysReports[pretendCampaign](blame{On: "nothing"})},
			},
		},
	)
}

// campaignSituations are what the verdict of a campaign depends on.
var campaignSituations = []situation[pretendCampaign]{
	{
		name: "two histories fail",
		holds: func(c pretendCampaign) bool {
			return len(c.Tests) > 1 && !c.PromisesRefund && slices.Equal(c.Tests[0], []event{breaksRefundLaw}) && slices.Equal(c.Tests[1], []event{breaksPaymentLaw})
		},
		build: func(c pretendCampaign) pretendCampaign {
			c.PromisesRefund = false
			c.Tests = append([][]event{{breaksRefundLaw}, {breaksPaymentLaw}}, c.Tests[0])
			return c
		},
	},
	{
		name:  "every history passes",
		holds: func(c pretendCampaign) bool { return expectedCampaign(c).Blame.On == "nothing" },
		build: func(c pretendCampaign) pretendCampaign {
			for i, events := range c.Tests {
				c.Tests[i] = append(allGoWell(events[:min(len(events), mostEvents-1)]), refunds)
			}
			return c
		},
	},
	{
		name:  "a built history misses its state",
		holds: func(c pretendCampaign) bool { return expectedCampaign(c).Blame.On == "never refunded" },
		build: func(c pretendCampaign) pretendCampaign {
			c.PromisesRefund = true
			c.Tests = [][]event{{refunds}, {usesUpBudget}}
			return c
		},
	},
}

// When a test fails, the runner reports the first thing that went wrong,
// unless the test itself is broken: it recorded something that is not data,
// entered a state that nobody declared, or ran out of time.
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
// Limits: every pretend test uses Exact as its check. Probes, controlled clocks
// and shrinking change the verdict as well. runner.agreement, runner.clock and
// runner.shrink are about those. So do panics other than the model's and the
// driver's, which have no history here.
package goracle

import (
	"context"
	"slices"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// verdictSituations are what the verdict of one history depends on.
var verdictSituations = []situation[pretendTest]{
	startsWith("a broken law, then the driver fails", false, breaksPaymentLaw, driverFails),
	startsWith("the driver fails before a broken law", false, goesWell, driverFails, breaksPaymentLaw),
	startsWith("two broken laws", false, breaksPaymentLaw, breaksRefundLaw),
	startsWith("a broken law, then non-data", false, breaksPaymentLaw, recordsNonData),
	startsWith("a broken law, then a value too deep to record", false, breaksPaymentLaw, recordsTooDeep, driverFails),
	startsWith("a value too deep to compare, then the driver fails", false, breaksPaymentLaw, comparesTooDeep, driverFails),
	startsWith("a broken law, and a value too deep to compare", false, breaksPaymentLaw, comparesTooDeep, goesWell),
	startsWith("the driver stops early", false, goesWell, stopsEarly),
	startsWith("the model panics on a trace cut short", true, breaksPaymentLaw, driverFails),
	{
		name: "a test enters one of the two states that it names",
		holds: func(test pretendTest) bool {
			return len(test.Promises) == 2 && expectedBlame(test).On == "never used up"
		},
		build: func(test pretendTest) pretendTest {
			test.Promises = bothStates
			test.Events = []event{goesWell, refunds}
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

func TestVerdict(t *testing.T) {
	Run(t,
		Property[pretendTest, Trace]{
			ID: "runner.verdict",
			Law: Law{
				Statement: "A history that breaks a law fails with a violation of the first law it breaks, whatever values the history holds, unless something here decides before it. " +
					"A driver's error decides before a later broken law, and a broken law before a state that the history names and never enters. " +
					"A driver's error after a broken law becomes its cause. " +
					"A model must accept any prefix of a trace: one that panics on a trace that the driver's error cut short fails the history with a ModelError. " +
					"A driver fails when it returns an error, panics, or ends its goroutine. " +
					"An observation that is not data, or too deep to encode, decides before the driver's error and before a broken law. " +
					"A check that compares a value too deep to encode decides before a broken law, but not before the driver's error. " +
					"A state that nobody declared, and a unit that runs out of time, each decide before a broken law.",
				Authority: "docs/reference.md#what-gets-judged",
				Limits:    "Up to five events, two laws, and two states that a fixed history may name. The check is Exact. No probe. runner.clock says how a controlled clock that spins decides.",
			},
			Owns: []string{"judge.go#property.exec", "judge.go#property.judge", "judge.go#property.decide", "judge.go#recordedViolation", "campaign.go#property.try"},
			Histories: Generated[pretendTest]{
				Arbitrary: gen.Struct(
					gen.Field(func(p *pretendTest) *pretendProperty { return &p.Property }, anyProperty),
					gen.Field(func(p *pretendTest) *[]event { return &p.Events }, anyEvents),
					gen.Field(func(p *pretendTest) *[]string { return &p.Promises }, anyPromises),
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
				{Name: "the encoding limit hides the driver's error", History: Constructed("a value too deep to compare, then the driver fails"), Law: "verdict", Fault: alwaysReports[pretendTest](blame{On: "the encoding limit"})},
				{Name: "the driver's error hides a value too deep to record", History: Constructed("a broken law, then a value too deep to record"), Law: "verdict", Fault: alwaysReports[pretendTest](blame{On: "payment law", DriverToo: true})},
				{Name: "a broken law decides before the encoding limit", History: Constructed("a broken law, and a value too deep to compare"), Law: "verdict", Fault: alwaysReports[pretendTest](blame{On: "payment law"})},
				{Name: "the driver hides the model's panic", History: Constructed("the model panics on a trace cut short"), Law: "verdict", Fault: alwaysReports[pretendTest](blame{On: "driver"})},
			},
		},
		Property[pretendCampaign, Trace]{
			ID: "runner.verdict-campaign",
			Law: Law{
				Statement: "A campaign runs its histories in order, and its first failing history decides its verdict.",
				Authority: "docs/reference.md#what-gets-judged",
				Limits:    "One to four histories that never shrink, on one fixed seed and then a random one.",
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

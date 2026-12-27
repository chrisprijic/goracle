// A test that says it checks a state must really enter it, and the runner
// counts how often each state was entered.
//
// Say a budget of $10 gets payments of $4 and $6, to check the moment when
// it is used up. Someone raises the budget to $100. Both payments are still
// right, so the test would pass, but the budget is never used up. A test
// that names the state "used up" fails instead.
//
//	Run(t, spendItAll)     // budget $100 → did not enter used up
//	Run(t, madeUpPayments) // budget $10 → prints reach {"used up":54}
//	Run(t, listOfCases)    // no case uses up the budget → no enumerated history entered used up
//	Run(t, listOfCases)    // the only case that does so breaks a law → that case fails, and still counts
//	Run(t, listOfCases)    // the connection drops in that case → it was never judged, so it does not count
//	Run(t, misspelled)     // a case enters "usd up" → which the property does not declare
//
// The driver runs pretend tests through the real runner, as in TestVerdict,
// and the model counts the states from their events. TestCampaignInPlainGo
// and TestReachInPlainGo compare the two without the runner's help.
//
// Limits: two states. States that a probe marks have a law of their own.
package goracle

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// A pretendList is a pretend property with an enumerated source.
type pretendList struct {
	Property pretendProperty
	Cases    []pretendCase
	// Refunded and UsedUp say how the source declares each state.
	Refunded, UsedUp need
}

type pretendCase struct {
	Events []event
	// LeftOut says that a -run filter left the case out.
	LeftOut bool
	Label   string // empty for the case's number
}

type need string

const (
	required   need = "required"
	measured   need = "measured"
	undeclared need = "undeclared"
)

// states are the names in bothStates that the source declares with a need.
func (l pretendList) states(which need) (names []string) {
	for i, need := range []need{l.Refunded, l.UsedUp} {
		if need == which {
			names = append(names, bothStates[i])
		}
	}
	return names
}

func (l pretendList) label(i int) string {
	return cmp.Or(l.Cases[i].Label, fmt.Sprintf("case %d", i))
}

type listReport struct {
	Units  []string // nil when the source does not load
	Cases  []blame  // of each case that was not left out
	Reach  blame    // of the reach unit
	Reran  int      // how many cases the reach unit ran
	Counts map[string]int
}

// expectedList counts, for each declared state, the cases that were judged
// and entered it. The reach unit runs only the cases that were left out.
func expectedList(list pretendList) listReport {
	report := listReport{Reach: blame{On: "nothing"}}
	for i := range list.Cases {
		if label := list.label(i); label == "reach" || label == "determinism" {
			return listReport{}
		}
		report.Units = append(report.Units, list.label(i))
	}
	declared := slices.Concat(list.states(required), list.states(measured))
	counts := make(map[string]int)
	for _, state := range declared {
		counts[state] = 0
	}
	for _, c := range list.Cases {
		b, entered := expectedOutcome(list.Property, declared, c.Events)
		count(counts, entered)
		if !c.LeftOut {
			report.Cases = append(report.Cases, b)
		} else if report.Reach.On == "nothing" && len(declared) > 0 {
			report.Reran++
			if b.On == "timeout" || b.On == "undeclared state" {
				report.Reach = b
			}
		}
	}
	never := slices.DeleteFunc(list.states(required), func(state string) bool { return counts[state] > 0 })
	switch {
	case len(declared) == 0:
		report.Reach.On = "no unit"
		report.Units = append(report.Units, "determinism")
		return report
	case report.Reach.On != "nothing":
	case len(never) > 0:
		report.Reach.On = "never " + strings.Join(never, ", ")
	default:
		report.Counts = counts
	}
	report.Units = append(report.Units, "reach", "determinism")
	return report
}

func listOf(t *testing.T, list pretendList) (report listReport, err error) {
	r := &pretendRun{property: list.Property}
	source := Enumerated[pretendHistory]{States: list.states(required), Measured: list.states(measured)}
	for i, c := range list.Cases {
		r.tests = append(r.tests, c.Events)
		source.Cases = append(source.Cases, r.history(i))
	}
	p := r.declare(source)
	p.Label = func(h pretendHistory) string { return list.label(h.Test) }
	units, err := r.units(t, p)
	if err != nil {
		if strings.Contains(err.Error(), "names a framework unit") {
			err = nil
		}
		return listReport{}, err
	}
	for _, u := range units {
		report.Units = append(report.Units, u.raw)
	}
	for i, c := range list.Cases {
		if !c.LeftOut {
			report.Cases = append(report.Cases, r.run(t, units, list.label(i)))
		}
	}
	before := r.ran
	report.Reach = r.run(t, units, "reach")
	report.Reran = r.ran - before
	report.Counts, err = r.counts()
	return report, err
}

// listSituations are what the reach unit of an enumerated source depends on.
var listSituations = []situation[pretendList]{
	listOfCases("no case enters a required state", pretendCase{Events: []event{goesWell}}),
	listOfCases("the only case that enters a state breaks a law", pretendCase{Events: []event{refunds, breaksPaymentLaw}}),
	listOfCases("the only case that enters a state is never judged", pretendCase{Events: []event{refunds, driverFails}}),
	listOfCases("the only case that enters a state runs out of time", pretendCase{Events: []event{refunds, timesOut}}),
	listOfCases("the only case that enters a state is judged too late", pretendCase{Events: []event{refunds, timesOutLate}}),
	listOfCases("a case enters a state twice", pretendCase{Events: []event{refunds, refunds}}),
	listOfCases("a case breaks a law and misspells a state", pretendCase{Events: []event{breaksPaymentLaw, misspellsState}}),
	listOfCases("the reach unit runs alone", pretendCase{Events: []event{refunds}, LeftOut: true}, pretendCase{Events: []event{breaksPaymentLaw}, LeftOut: true}),
	listOfCases("the reach unit finds a misspelled state", pretendCase{Events: []event{misspellsState}, LeftOut: true}),
	{
		name: "the source only measures its states",
		holds: func(list pretendList) bool {
			return len(list.states(required)) == 0 && len(list.states(measured)) == 2
		},
		build: func(list pretendList) pretendList {
			list.Refunded, list.UsedUp = measured, measured
			return list
		},
	},
}

// listOfCases is a list of exactly these cases. The source requires the
// state refunded and measures the other, and the property names them.
func listOfCases(name string, cases ...pretendCase) situation[pretendList] {
	return situation[pretendList]{
		name: name,
		holds: func(list pretendList) bool {
			return !list.Property.StrictModel && list.Property.NamesReach && list.Refunded == required && list.UsedUp == measured &&
				slices.EqualFunc(list.Cases, cases, func(caseA, caseB pretendCase) bool {
					return caseA.LeftOut == caseB.LeftOut && caseA.Label == caseB.Label && slices.Equal(caseA.Events, caseB.Events)
				})
		},
		build: func(list pretendList) pretendList {
			list.Property.StrictModel, list.Property.NamesReach = false, true
			list.Refunded, list.UsedUp, list.Cases = required, measured, cases
			return list
		},
	}
}

var anyNeed = gen.ConstantFrom(required, measured, undeclared)

func TestReach(t *testing.T) {
	Run(t,
		Property[pretendList, Trace]{
			ID: "runner.reach",
			Law: Law{
				Statement: "An enumerated source that declares a state, required or measured, has a reach unit after its cases. " +
					"It fails when no case entered a required state, and otherwise reports how many entered each declared state, whether the property names the states or the driver records them. " +
					"A case counts once it was judged, whether it passed or broke its law. A case that failed before a verdict, or ran out of time, counts for nothing. " +
					"The reach unit reuses what each case recorded, and runs only the cases whose own unit never started. Run alone, it runs every case and gives the same counts. " +
					"When the source declares a state, a case that enters an undeclared one fails for that, before its broken law, and so does the reach unit when it runs that case. " +
					"A label that names a case reach or determinism, as the runner's own units are named, stops the source from loading.",
				Authority: "docs/reference.md#histories-and-reach",
				Limits:    "Up to four cases and two states. States that a probe marks are not covered.",
			},
			Owns: []string{"enumerated.go#property.enumeratedUnits", "enumerated.go#property.enumeratedReach", "judge.go#property.reach", "judge.go#property.undeclared"},
			Histories: Generated[pretendList]{
				Arbitrary: gen.Struct(
					gen.Field(func(l *pretendList) *pretendProperty { return &l.Property }, anyProperty),
					gen.Field(func(l *pretendList) *[]pretendCase { return &l.Cases }, gen.Slice(gen.Struct(
						gen.Field(func(c *pretendCase) *[]event { return &c.Events }, anyEvents),
						gen.Field(func(c *pretendCase) *bool { return &c.LeftOut }, gen.Bool()),
						gen.Field(func(c *pretendCase) *string { return &c.Label }, gen.ConstantFrom(append(slices.Repeat([]string{""}, 30), "reach", "determinism")...)),
					), 0, 4)),
					gen.Field(func(l *pretendList) *need { return &l.Refunded }, anyNeed),
					gen.Field(func(l *pretendList) *need { return &l.UsedUp }, anyNeed),
				),
				FixedSeeds:  []uint64{1},
				Runs:        200,
				States:      statesOf(listSituations),
				Constructed: constructedFrom(listSituations),
			},
			Reached: reachedIn(listSituations),
			Model:   func(list pretendList, _ Trace) Trace { return Trace{{"reach", expectedList(list)}} },
			Driver: func(_ context.Context, list pretendList, observe Observe) error {
				report, err := listOf(t, list)
				if err == nil {
					observe("reach", report)
				}
				return err
			},
			Check: Exact[pretendList],
			Calibrations: []Calibration[pretendList]{
				{Name: "a state that no case entered passes", History: Constructed("no case enters a required state"), Law: "reach", Fault: changesReport(func(r *listReport) { r.Reach.On = "nothing" })},
				{Name: "a case that breaks a law is not counted", History: Constructed("the only case that enters a state breaks a law"), Law: "reach", Fault: changesReport(func(r *listReport) { r.Counts["refunded"]-- })},
				{Name: "a state counts twice in one case", History: Constructed("a case enters a state twice"), Law: "reach", Fault: changesReport(func(r *listReport) { r.Counts["refunded"]++ })},
				{Name: "a broken law hides a misspelled state", History: Constructed("a case breaks a law and misspells a state"), Law: "reach", Fault: changesReport(func(r *listReport) { r.Cases[0].On = "payment law" })},
				{Name: "the reach unit runs nothing", History: Constructed("the reach unit runs alone"), Law: "reach", Fault: changesReport(func(r *listReport) { r.Reran = 0 })},
			},
		},
		Property[pretendCampaign, Trace]{
			ID: "runner.reach-campaign",
			Law: Law{
				Statement: "A fixed or constructed history that does not enter a state it names fails. " +
					"Each passing unit of a campaign reports how many of its histories entered each declared state, whether the property names the states or the driver records them. " +
					"A unit counts only its own histories, and one that fails or runs out of time reports none.",
				Authority: "docs/reference.md#histories-and-reach",
				Limits:    "One to four histories that never shrink, on one fixed seed and then a random one, and two states. TestVerdict checks the states that a fixed history names.",
			},
			Owns: []string{"campaign.go#campaigns.campaign", "campaign.go#property.try", "judge.go#property.reach"},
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
				return Trace{{"passes", report.Blame.On == "nothing"}, {"reach", report.Counts}}
			},
			Driver: func(_ context.Context, c pretendCampaign, observe Observe) error {
				report, err := campaignOf(t, c)
				if err == nil {
					observe("passes", report.Blame.On == "nothing")
					observe("reach", report.Counts)
				}
				return err
			},
			Check: Exact[pretendCampaign],
			Calibrations: []Calibration[pretendCampaign]{
				{Name: "a campaign prints no counts", History: Constructed("every history passes"), Law: "reach", Fault: alwaysReports[pretendCampaign](map[string]int(nil))},
				{Name: "a failed campaign prints counts", History: Constructed("two histories fail"), Law: "reach", Fault: alwaysReports[pretendCampaign](map[string]int{"refunded": 0, "used up": 0})},
			},
		},
	)
}

// changesReport is a runner that reports something else.
func changesReport(change func(*listReport)) Fault[pretendList] {
	return Corrupt(func(trace Trace, _ pretendList) (Trace, bool) {
		report := trace[0].Value.(listReport)
		change(&report)
		trace[0].Value = report
		return trace, true
	})
}

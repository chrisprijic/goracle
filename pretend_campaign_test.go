package goracle

import (
	"iter"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// A pretendTest is one fixed history of a pretend property.
type pretendTest struct {
	Property pretendProperty
	Events   []event
	Promises []string // the states that the history names
}

func expectedBlame(test pretendTest) blame {
	b, entered := expectedOutcome(test.Property, test.Property.states(), test.Events)
	missed := slices.DeleteFunc(slices.Clone(test.Promises), func(state string) bool { return slices.Contains(entered, state) })
	if b.On == "nothing" && len(missed) > 0 {
		return blame{On: "never " + strings.Join(missed, ", ")}
	}
	return b
}

func blameOf(t *testing.T, test pretendTest) (blame, error) {
	r := &pretendRun{property: test.Property, tests: [][]event{test.Events}}
	units, err := r.units(t, r.declare(Generated[pretendHistory]{
		Arbitrary: r.inOrder(new(int)),
		Runs:      1,
		Fixed:     []FixedHistory[pretendHistory]{{Name: "test", History: r.history(0), Enters: test.Promises}},
		Measured:  test.Property.measured(),
	}))
	if err != nil {
		return blame{}, err
	}
	return r.run(t, units, "fixed history: test"), nil
}

// inOrder draws the tests in order from next, and never shrinks one.
func (r *pretendRun) inOrder(next *int) gen.Arbitrary[pretendHistory] {
	return gen.Custom(
		func(*rand.Rand) pretendHistory { *next++; return r.history((*next - 1) % len(r.tests)) },
		func(pretendHistory) iter.Seq[pretendHistory] { return func(func(pretendHistory) bool) {} },
		func(pretendHistory) bool { return true },
	)
}

// A pretendCampaign is the histories of one unit of a pretend campaign.
type pretendCampaign struct {
	Property pretendProperty
	Tests    [][]event // at least one
	// Promises are the states that every test must enter. When there are any,
	// a constructed history that names them builds the tests.
	Promises []string
	// Random says that the unit is the one with a random seed, which runs
	// after the one with a fixed seed.
	Random bool
}

type campaignReport struct {
	Ran    int
	Blame  blame
	Counts map[string]int // nil when it printed none
}

// expectedCampaign stops at the first test that fails.
func expectedCampaign(c pretendCampaign) campaignReport {
	counts := make(map[string]int)
	for _, state := range c.Property.states() {
		counts[state] = 0
	}
	for i, events := range c.Tests {
		if b := expectedBlame(pretendTest{c.Property, events, c.Promises}); b.On != "nothing" {
			return campaignReport{Ran: i + 1, Blame: b}
		}
		_, entered := expectedOutcome(c.Property, c.Property.states(), events)
		count(counts, entered)
	}
	return campaignReport{len(c.Tests), blame{On: "nothing"}, counts}
}

// count counts each declared state once, however often it was entered.
func count(counts map[string]int, entered []string) {
	for state := range counts {
		if slices.Contains(entered, state) {
			counts[state]++
		}
	}
}

func campaignOf(t *testing.T, c pretendCampaign) (campaignReport, error) {
	r := &pretendRun{property: c.Property, tests: c.Tests}
	next := 0
	histories := Generated[pretendHistory]{
		Arbitrary:  r.inOrder(&next),
		FixedSeeds: []uint64{1},
		Runs:       len(c.Tests),
		Bases:      len(c.Tests),
		Measured:   c.Property.measured(),
	}
	unit := "generated"
	if len(c.Promises) > 0 {
		unit = "built"
		for _, state := range c.Promises {
			histories.States = append(histories.States, State{Name: state})
		}
		histories.Constructed = []ConstructedHistory[pretendHistory]{{
			Name: "built", Enters: c.Promises, Build: func(base pretendHistory) pretendHistory { return base },
		}}
	}
	units, err := r.units(t, r.declare(histories))
	if err != nil {
		return campaignReport{}, err
	}
	next = 0 // Collecting the property builds its first history.
	b := r.run(t, units, "fixed seed 1: "+unit)
	if c.Random {
		next, r.ran = 0, 0
		b = r.run(t, units, "random seed: "+unit)
	}
	counts, err := r.counts()
	return campaignReport{r.ran, b, counts}, err
}

// anyPromises draws the states that a history names.
var anyPromises = gen.Slice(gen.ConstantFrom(bothStates...), 0, 2)

// anyCampaign draws one to four tests.
var anyCampaign = gen.Struct(
	gen.Field(func(c *pretendCampaign) *pretendProperty { return &c.Property }, anyProperty),
	gen.Field(func(c *pretendCampaign) *[][]event { return &c.Tests }, gen.Slice(anyEvents, 1, 4)),
	gen.Field(func(c *pretendCampaign) *[]string { return &c.Promises }, anyPromises),
	gen.Field(func(c *pretendCampaign) *bool { return &c.Random }, gen.Bool()),
)

// campaignSituations are what the verdict of a campaign depends on.
var campaignSituations = []situation[pretendCampaign]{
	{
		name: "two histories fail",
		holds: func(c pretendCampaign) bool {
			return len(c.Tests) > 1 && len(c.Promises) == 0 && slices.Equal(c.Tests[0], []event{breaksRefundLaw}) && slices.Equal(c.Tests[1], []event{breaksPaymentLaw})
		},
		build: func(c pretendCampaign) pretendCampaign {
			c.Promises = nil
			c.Tests = append([][]event{{breaksRefundLaw}, {breaksPaymentLaw}}, c.Tests[0])
			return c
		},
	},
	{
		name:  "every history passes",
		holds: func(c pretendCampaign) bool { return expectedCampaign(c).Blame.On == "nothing" },
		build: func(c pretendCampaign) pretendCampaign {
			for i, events := range c.Tests {
				c.Tests[i] = append(allGoWell(events[:min(len(events), mostEvents-2)]), refunds, usesUpBudget)
			}
			return c
		},
	},
	{
		name:  "a built history misses its state",
		holds: func(c pretendCampaign) bool { return expectedCampaign(c).Blame.On == "never used up" },
		build: func(c pretendCampaign) pretendCampaign {
			c.Promises = bothStates
			c.Tests = [][]event{{refunds, usesUpBudget}, {refunds}}
			return c
		},
	},
}

func allGoWell(events []event) []event { return slices.Repeat([]event{goesWell}, len(events)) }

// A state can be invisible in the answers, so the code itself says when it is
// entered, and the model must agree.
//
// Say a shop remembers prices. Asking for the price of tea twice gives $4
// both times, the second time from the cache. A cache that never saves
// anything also gives $4 twice, so a test that looks only at prices passes.
// With a probe where the code looks in its cache, the test fails, since the
// model expects the second answer to come from there.
//
//	Run(t, askTwice)            // the cache works → passes, prints reach {"from cache":12}
//	Run(t, askTwice)            // the cache saves nothing → reach agreement: reached with a false condition
//	Run(t, askTwice)            // the code never looks → reach agreement: never reached
//	Run(t, askOnce)             // the cache answers all the same → reach agreement: not predicted
//	Run(t, askTwiceWrongPrice)  // the price is wrong as well → the payment law is broken
//	Run(t, askTwiceDropped)     // the connection drops first → connection reset
//	Run(t, askTwiceNextDay)     // the cache works, but nothing refreshes the price → reach agreement, about the other probe
//
// The driver runs pretend tests through the real runner, as in TestVerdict,
// and the model works out what the code and the model said from their events.
// TestAgreementInPlainGo compares the two without the runner's help.
//
// Limits: two states with a probe each, and one probe without a state.
package goracle

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// cacheEvents are the events that a probe's state depends on, and those that
// decide before it does.
var cacheEvents = []event{asksAgain, hitsCache, missesCache, asksNextDay, refreshesPrice, keepsPrice, claimsCache, usesNetwork, breaksPaymentLaw, driverFails, misspellsState, stopsEarly, recordsNonData, comparesTooDeep, timesOut, timesOutLate, spinsClock}

// anyCacheEvents draws those about the cache more often than the others.
var anyCacheEvents = gen.Slice(gen.ConstantFrom(slices.Concat(cacheEvents, slices.Repeat(cacheEvents[:8], 6))...), 0, mostEvents)

// anyCacheProperty ties states to probes.
var anyCacheProperty = gen.Struct(
	gen.Field(func(p *pretendProperty) *bool { return &p.StrictModel }, gen.Bool()),
	gen.Field(func(p *pretendProperty) *bool { return &p.NamesReach }, gen.Bool()),
	gen.Field(func(p *pretendProperty) *bool { return &p.TiesProbes }, gen.Constant(true)),
	gen.Field(func(p *pretendProperty) *string { return &p.Holds }, gen.Constant("nothing")),
	gen.Field(func(p *pretendProperty) *string { return &p.Fails }, anyFailure),
	gen.Field(func(p *pretendProperty) *string { return &p.Clock }, gen.OneOf(gen.Weight(3, gen.Constant("")), anyClock)),
)

// agreementSituations are what the agreement of a campaign's first test
// depends on.
var agreementSituations = []situation[pretendCampaign]{
	firstTest("the code and the model agree on the cache", asksAgain, hitsCache),
	firstTest("the code does not look in its cache", asksAgain),
	firstTest("the cache has nothing", asksAgain, missesCache),
	firstTest("the cache has it only once", asksAgain, missesCache, hitsCache, missesCache),
	firstTest("the model does not expect the cache", hitsCache),
	firstTest("neither expects the cache", missesCache),
	firstTest("the test claims the state by itself", claimsCache),
	firstTest("a wrong price, and no cache", asksAgain, breaksPaymentLaw),
	firstTest("a wrong price, no cache, and the driver fails", asksAgain, breaksPaymentLaw, driverFails),
	firstTest("the driver fails, and no cache", asksAgain, driverFails),
	firstTest("a misspelled state, and no cache", asksAgain, misspellsState),
	firstTest("a probe without a state", usesNetwork),
	firstTest("the cache works, and nothing refreshes the price", asksAgain, hitsCache, asksNextDay),
	firstTest("no cache, and nothing refreshes the price", asksNextDay, asksAgain),
	{
		name: "a built history misses the cache as the model expects",
		holds: func(c pretendCampaign) bool {
			return expectedCampaign(c).Blame.On == "never from cache"
		},
		build: func(c pretendCampaign) pretendCampaign {
			c.Promises, c.Tests = []string{"from cache"}, [][]event{{missesCache}}
			return c
		},
	},
}

// firstTest is a campaign whose first test has exactly these events. Its
// model takes any trace, and no history names a state. A built one has no
// other test, whose own failure a calibration could plant by chance.
func firstTest(name string, events ...event) situation[pretendCampaign] {
	return situation[pretendCampaign]{
		name: name,
		holds: func(c pretendCampaign) bool {
			return !c.Property.StrictModel && len(c.Promises) == 0 && slices.Equal(c.Tests[0], events)
		},
		build: func(c pretendCampaign) pretendCampaign {
			c.Property.StrictModel, c.Promises, c.Tests = false, nil, [][]event{events}
			return c
		},
	}
}

// A forcedControl is the check that goracle adds for a state with a probe. It
// forces the probe's answer on one of the property's histories that passes,
// and the runner must then report a disagreement.
type forcedControl struct {
	Property pretendProperty
	Tests    [][]event
	State    int // in tiedStates
	// Entered is the forced answer.
	Entered bool
}

// expectedControl passes at the first history that passes and that the model
// expects to give the other answer.
func expectedControl(c forcedControl) blame {
	for _, events := range c.Tests {
		// A control is only about its probe, so a history that enters a state
		// that nobody declared will do.
		b, _ := expectedOutcome(c.Property, nil, events)
		switch {
		case c.Property.stopped(events) != "" && b.On != "non-data" && (b.On != "timeout" || happensLate(events)): // The next history may do.
		case b.On == "timeout", b.On == "non-data", b.On == "the encoding limit", b.On == "a panic of the model":
			return b
		case b.On == "nothing" && slices.Contains(events, tiedStates[c.State].expected) != c.Entered:
			return b
		}
	}
	return blame{On: "no history to force"}
}

func controlOf(t *testing.T, c forcedControl) (blame, error) {
	r := &pretendRun{property: c.Property, tests: c.Tests}
	source := Generated[pretendHistory]{Arbitrary: r.inOrder(new(int)), Runs: 1, Measured: c.Property.measured()}
	for i := range c.Tests {
		source.Fixed = append(source.Fixed, FixedHistory[pretendHistory]{Name: fmt.Sprint(i), History: r.history(i)})
	}
	units, err := r.units(t, r.declare(source))
	if err != nil {
		return blame{}, err
	}
	state, answer := tiedStates[c.State], "not entered"
	if c.Entered {
		answer = "entered"
	}
	return r.run(t, units, fmt.Sprintf("calibration: probe %s forced %s (state %q)", state.probe, answer, state.name)), nil
}

var controlSituations = []situation[forcedControl]{
	{
		name:  "a history to force",
		holds: func(c forcedControl) bool { return expectedControl(c).On == "nothing" },
		build: func(c forcedControl) forcedControl {
			c.Tests = [][]event{{missesCache}, {asksAgain, hitsCache, asksNextDay, refreshesPrice}}
			return c
		},
	},
	{
		name:  "no history to force",
		holds: func(c forcedControl) bool { return expectedControl(c).On == "no history to force" },
		build: func(c forcedControl) forcedControl {
			c.Tests = [][]event{{asksAgain}, {asksAgain, hitsCache, asksNextDay}, {breaksPaymentLaw}}
			return c
		},
	},
}

// twoRuns are the events of two runs of one history.
type twoRuns struct{ First, Second []event }

// expectedDeterminism compares which answers each tied probe gave, whatever
// their order and number.
func expectedDeterminism(runs twoRuns) (same bool) {
	return !slices.ContainsFunc(tiedStates, func(s tiedState) bool {
		answers := func(events []event) (called, entered bool) {
			entered = slices.Contains(events, s.entered)
			return entered || slices.Contains(events, s.missed), entered
		}
		calledFirst, enteredFirst := answers(runs.First)
		calledSecond, enteredSecond := answers(runs.Second)
		return calledFirst != calledSecond || enteredFirst != enteredSecond
	})
}

func determinismOf(t *testing.T, runs twoRuns) (same bool, err error) {
	r := &pretendRun{property: pretendProperty{TiesProbes: true, Holds: "nothing"}, tests: [][]event{runs.First, runs.Second}}
	p := r.declare(Generated[pretendHistory]{
		Arbitrary: r.inOrder(new(int)),
		Runs:      1,
		Fixed:     []FixedHistory[pretendHistory]{{Name: "test", History: r.history(0)}},
		Measured:  r.property.measured(),
	})
	act := p.Driver
	p.Driver = func(ctx context.Context, h pretendHistory, _ Observe) error {
		h.Test = r.ran % 2
		return act(ctx, h, func(string, any) {}) // Only the probes can differ.
	}
	units, err := r.units(t, p)
	if err != nil {
		return false, err
	}
	return r.run(t, units, "determinism: fixed history: test").On == "nothing", nil
}

var anyProbeEvents = gen.Slice(gen.ConstantFrom(hitsCache, missesCache, refreshesPrice, keepsPrice, usesNetwork), 0, 3)

var twoRunsSituations = []situation[twoRuns]{
	differ("one run enters the state", []event{missesCache}, []event{hitsCache}),
	differ("one run does not call the probe", []event{missesCache}, nil),
	differ("one run enters the second state", []event{hitsCache, keepsPrice}, []event{hitsCache, refreshesPrice}),
	differ("the calls come in another order", []event{hitsCache, missesCache}, []event{missesCache, hitsCache, hitsCache}),
	differ("only a probe without a state differs", []event{usesNetwork}, nil),
}

func differ(name string, first, second []event) situation[twoRuns] {
	return situation[twoRuns]{
		name: name,
		holds: func(runs twoRuns) bool {
			return slices.Equal(runs.First, first) && slices.Equal(runs.Second, second)
		},
		build: func(twoRuns) twoRuns { return twoRuns{first, second} },
	}
}

// A loading is what a property says about states with a probe. An enumerated
// source can tie none.
type loading struct{ Enumerated, TiesProbe, Predicts bool }

func loads(l loading) bool {
	r := &pretendRun{property: pretendProperty{TiesProbes: l.TiesProbe, Holds: "nothing"}, tests: [][]event{nil}}
	p := r.declare(Generated[pretendHistory]{Arbitrary: r.inOrder(new(int)), Runs: 1, Measured: r.property.measured()})
	if l.Enumerated {
		p.Histories = Enumerated[pretendHistory]{Cases: []pretendHistory{r.history(0)}}
	}
	p.Predict = nil
	if l.Predicts {
		p.Predict = func(pretendHistory) map[string]bool { return nil }
	}
	_, err := p.compile()
	return err == nil
}

func TestAgreement(t *testing.T) {
	const authority = "docs/reference.md#histories-and-reach"
	Run(t,
		Property[pretendCampaign, Trace]{
			ID: "runner.agreement",
			Law: Law{
				Statement: "A history whose model expects a state with a probe, while no call of the probe says true, violates law reach agreement at checkpoint states, and so does the other way around. " +
					"A driver's error, a broken law, a state that nobody declared, a timeout, an observation that is not data and a comparison past the encoding limit decide before that. A state that a built history names and never enters decides after it. " +
					"The failure says whether the probe was never reached or was reached with a false condition. " +
					"When two states disagree, it names the one that the property declares first. " +
					"A state counts only where the model and its probe agree, whatever the property's own reach says. " +
					"A probe that no state is tied to changes nothing.",
				Authority: authority,
				Limits:    "One to three histories of up to five events that never shrink, on one fixed seed and then a random one. Two states with a probe each, and one probe without a state.",
			},
			Owns: []string{"judge.go#property.judge", "judge.go#property.reach", "window.go#window.report"},
			Histories: Generated[pretendCampaign]{
				Arbitrary: gen.Struct(
					gen.Field(func(c *pretendCampaign) *pretendProperty { return &c.Property }, anyCacheProperty),
					gen.Field(func(c *pretendCampaign) *[][]event { return &c.Tests }, gen.Slice(anyCacheEvents, 1, 3)),
					gen.Field(func(c *pretendCampaign) *[]string { return &c.Promises }, gen.Slice(gen.ConstantFrom("from cache", "refreshed"), 0, 1)),
					gen.Field(func(c *pretendCampaign) *bool { return &c.Random }, gen.Bool()),
				),
				FixedSeeds:  []uint64{1},
				Runs:        200,
				States:      statesOf(agreementSituations),
				Constructed: constructedFrom(agreementSituations),
			},
			Reached: reachedIn(agreementSituations),
			Model:   func(c pretendCampaign, _ Trace) Trace { return Trace{{"agreement", expectedCampaign(c)}} },
			Driver: func(_ context.Context, c pretendCampaign, observe Observe) error {
				report, err := campaignOf(t, c)
				if err == nil {
					observe("agreement", report)
				}
				return err
			},
			Check: Exact[pretendCampaign],
			Calibrations: []Calibration[pretendCampaign]{
				blames("a disagreement passes", "the cache has nothing", "nothing"),
				blames("an unexpected entry passes", "the model does not expect the cache", "nothing"),
				blames("only the first probe is judged", "the cache works, and nothing refreshes the price", "nothing"),
				blames("the last probe is blamed", "no cache, and nothing refreshes the price", "refreshed: never reached"),
				blames("the wrong reason", "the code does not look in its cache", "from cache: reached with a false condition"),
				blames("only the last call counts", "the cache has it only once", "from cache: reached with a false condition"),
				blames("a disagreement hides a broken law", "a wrong price, and no cache", "from cache: never reached"),
				blames("a disagreement hides the driver's error", "the driver fails, and no cache", "from cache: never reached"),
				blames("a missed state hides a disagreement", "the test claims the state by itself", "never from cache"),
			},
		},
		Property[forcedControl, Trace]{
			ID: "runner.agreement-controls",
			Law: Law{
				Statement: "A state with a probe adds two checks, one for each answer that it forces on the probe. " +
					"Each passes exactly when some history passes and its model expects the other answer. " +
					"A history that enters a state that nobody declared may pass here.",
				Authority: authority,
				Limits:    "One to three fixed histories, searched in order. Selected histories belong to the calibration law.",
			},
			Owns: []string{"calibrate.go#property.controls", "calibrate.go#property.search"},
			Histories: Generated[forcedControl]{
				Arbitrary: gen.Struct(
					gen.Field(func(c *forcedControl) *pretendProperty { return &c.Property }, anyCacheProperty),
					gen.Field(func(c *forcedControl) *[][]event { return &c.Tests }, gen.Slice(anyCacheEvents, 1, 3)),
					gen.Field(func(c *forcedControl) *int { return &c.State }, gen.Integer(0, len(tiedStates)-1)),
					gen.Field(func(c *forcedControl) *bool { return &c.Entered }, gen.Bool()),
				),
				FixedSeeds:  []uint64{1},
				Runs:        100,
				States:      statesOf(controlSituations),
				Constructed: constructedFrom(controlSituations),
			},
			Reached: reachedIn(controlSituations),
			Model:   func(c forcedControl, _ Trace) Trace { return Trace{{"control", expectedControl(c)}} },
			Driver: func(_ context.Context, c forcedControl, observe Observe) error {
				b, err := controlOf(t, c)
				if err == nil {
					observe("control", b)
				}
				return err
			},
			Check: Exact[forcedControl],
			Calibrations: []Calibration[forcedControl]{
				{Name: "a control passes with nothing to force", History: Constructed("no history to force"), Law: "control", Fault: alwaysReports[forcedControl](blame{On: "nothing"})},
				{Name: "a control never passes", History: Constructed("a history to force"), Law: "control", Fault: alwaysReports[forcedControl](blame{On: "no history to force"})},
			},
		},
		Property[twoRuns, Trace]{
			ID: "runner.agreement-determinism",
			Law: Law{
				Statement: "Two runs of one history agree exactly when both or neither reached the probe of each state, and both or neither entered it. " +
					"The order and the number of calls, and a probe that no state is tied to, change nothing.",
				Authority: authority,
				Limits:    "Up to three calls in each run, of two probes with a state and one without.",
			},
			Owns: []string{"determinism.go#property.determinism"},
			Histories: Generated[twoRuns]{
				Arbitrary: gen.Struct(
					gen.Field(func(r *twoRuns) *[]event { return &r.First }, anyProbeEvents),
					gen.Field(func(r *twoRuns) *[]event { return &r.Second }, anyProbeEvents),
				),
				FixedSeeds:  []uint64{1},
				Runs:        100,
				States:      statesOf(twoRunsSituations),
				Constructed: constructedFrom(twoRunsSituations),
			},
			Reached: reachedIn(twoRunsSituations),
			Model:   func(runs twoRuns, _ Trace) Trace { return Trace{{"same", expectedDeterminism(runs)}} },
			Driver: func(_ context.Context, runs twoRuns, observe Observe) error {
				same, err := determinismOf(t, runs)
				if err == nil {
					observe("same", same)
				}
				return err
			},
			Check: Exact[twoRuns],
			Calibrations: []Calibration[twoRuns]{
				{Name: "a difference in entry passes", History: Constructed("one run enters the state"), Law: "same", Fault: alwaysReports[twoRuns](true)},
				{Name: "only the first probe is compared", History: Constructed("one run enters the second state"), Law: "same", Fault: alwaysReports[twoRuns](true)},
				{Name: "the order of calls counts", History: Constructed("the calls come in another order"), Law: "same", Fault: alwaysReports[twoRuns](false)},
				{Name: "a probe without a state counts", History: Constructed("only a probe without a state differs"), Law: "same", Fault: alwaysReports[twoRuns](false)},
			},
		},
		Property[loading, Trace]{
			ID: "runner.agreement-loading",
			Law: Law{
				Statement: "A property loads only when it both predicts and ties a state to a probe, or does neither.",
				Authority: authority,
				Limits:    "Two states, both with a probe or both without. An enumerated source can tie none.",
			},
			Owns:      []string{"compile.go#ResolvedProperty.compile"},
			Histories: Enumerated[loading]{Cases: []loading{{}, {Predicts: true}, {TiesProbe: true}, {TiesProbe: true, Predicts: true}, {Enumerated: true}, {Enumerated: true, Predicts: true}}},
			Model:     func(l loading, _ Trace) Trace { return Trace{{"loads", l.TiesProbe == l.Predicts}} },
			Driver: func(_ context.Context, l loading, observe Observe) error {
				observe("loads", loads(l))
				return nil
			},
			Check: Exact[loading],
			Calibrations: []Calibration[loading]{
				{Name: "a probe without a prediction loads", History: At(2), Law: "loads", Fault: alwaysReports[loading](true)},
			},
		},
	)
}

// blames is a runner that blames something else for a constructed campaign.
func blames(name, history, on string) Calibration[pretendCampaign] {
	return Calibration[pretendCampaign]{
		Name: name, History: Constructed(history), Law: "agreement",
		Fault: Corrupt(func(trace Trace, _ pretendCampaign) (Trace, bool) {
			report := trace[0].Value.(campaignReport)
			report.Blame = blame{On: on}
			trace[0].Value = report
			return trace, true
		}),
	}
}

// A calibration names the example that it needs, and a name that means no
// example, or two, must fail before any code runs.
//
// Say the budget's test has two examples, "4 then 6" and "nothing".
//
//	Fixed("4 then 6")                 // loads
//	Fixed("4 than 6")                 // does not load, and the failure says which calibration asked
//	Constructed("4 then 6")           // does not load: it is a fixed history, not a construction
//	At(0)                             // does not load: only listed cases have an index
//	Difference: Literal("")           // does not load: every difference holds it
//
// goracle also adds two calibrations for each state with a probe. Each forces
// the probe's answer, so it needs an example that gives the other one.
//
// The plain Go versions are in calibrate_test.go.
package goracle

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// A plantedChoice is what a calibration asks for, and what the source has.
type plantedChoice struct {
	By         choice
	Name       string
	Index      int
	Difference string // a name in emptyDifferences, or "text"
	// Enumerated says that the source lists its cases, and that Names labels
	// them. They name the fixed histories otherwise, each once.
	Enumerated bool
	Names      []string
	Built      []string
}

var emptyDifferences = map[string]*regexp.Regexp{"empty text": Literal(""), "a pattern that needs nothing": regexp.MustCompile(`x*`)}

// A choiceReport says whether the property loads.
type choiceReport struct {
	Loads bool
	// Names says that the failure names the calibration.
	Names bool
	// Ran counts the driver's runs.
	Ran int
}

func (s plantedChoice) possible() plantedChoice {
	if !s.Enumerated {
		s.Names = slices.Compact(slices.Sorted(slices.Values(s.Names)))
	}
	return s
}

func expectedChoice(s plantedChoice) choiceReport {
	s = s.possible()
	count := func(names []string) (found int) {
		for _, name := range names {
			if name == s.Name {
				found++
			}
		}
		return found
	}
	found := 0
	switch {
	case s.By == searches:
		found = 1
	case s.By == byIndex && s.Enumerated && 0 <= s.Index && s.Index < len(s.Names):
		found = 1
	case s.By == byLabel && s.Enumerated, s.By == byName && !s.Enumerated:
		found = count(s.Names)
	case s.By == byConstruction && !s.Enumerated:
		found = count(s.Built)
	}
	loads := found == 1 && s.Difference == "text"
	return choiceReport{Loads: loads, Names: !loads}
}

func choiceOf(t *testing.T, s plantedChoice) choiceReport {
	s = s.possible()
	r := &pretendRun{property: pretendProperty{Holds: "nothing"}, tests: [][]event{nil, nil, nil}}
	source := Generated[pretendHistory]{Arbitrary: r.inOrder(new(int)), Runs: 1}
	cases := Enumerated[pretendHistory]{}
	for i, name := range s.Names {
		source.Fixed = append(source.Fixed, FixedHistory[pretendHistory]{Name: name, History: r.history(0)}) // Equal, so only the name tells.
		cases.Cases = append(cases.Cases, r.history(i))
	}
	for _, name := range s.Built {
		source.Constructed = append(source.Constructed, ConstructedHistory[pretendHistory]{Name: name, Build: func(h pretendHistory) pretendHistory { return h }})
	}
	p := r.declare(source)
	if s.Enumerated {
		p.Histories = cases
		p.Label = func(h pretendHistory) string { return s.Names[h.Test] }
	}
	planted := Calibration[pretendHistory]{Name: "planted", Law: "payment law", Difference: emptyDifferences[s.Difference], Fault: Mutant(p.Driver)}
	if s.Difference == "text" {
		planted.Difference = Literal(s.Difference)
	}
	switch s.By {
	case byName:
		planted.History = Fixed(s.Name)
	case byConstruction:
		planted.History = Constructed(s.Name)
	case byIndex:
		planted.History = At(s.Index)
	case byLabel:
		planted.History = Labeled(s.Name)
	}
	p.Calibrations = []Calibration[pretendHistory]{{Name: "other", Law: "payment law", Fault: planted.Fault}, planted}
	_, err := r.units(t, p)
	return choiceReport{Loads: err == nil, Names: err != nil && strings.Contains(err.Error(), `"planted"`), Ran: r.ran}
}

var choiceSituations = []situation[plantedChoice]{
	plantedAs("a name that fits", plantedChoice{By: byName, Names: []string{"nothing", "7"}}),
	plantedAs("a name that nothing has", plantedChoice{By: byName, Names: []string{"nothing"}}),
	plantedAs("a label that two cases have", plantedChoice{By: byLabel, Enumerated: true, Names: []string{"7", "7"}}),
	plantedAs("a fixed history by the name of a construction", plantedChoice{By: byName, Names: []string{"nothing"}, Built: []string{"7"}}),
	plantedAs("an index past the last case", plantedChoice{By: byIndex, Index: 1, Enumerated: true, Names: []string{"7"}}),
	plantedAs("an empty difference", plantedChoice{By: byName, Names: []string{"7"}, Difference: "empty text"}),
}

func plantedAs(name string, s plantedChoice) situation[plantedChoice] {
	s.Name, s.Difference = "7", cmp.Or(s.Difference, "text")
	return situation[plantedChoice]{
		name: name,
		holds: func(other plantedChoice) bool {
			return other.By == s.By && other.Enumerated == s.Enumerated && other.Difference == s.Difference && other.Index == s.Index &&
				(other.Name == s.Name && slices.Equal(other.Names, s.Names) && slices.Equal(other.Built, s.Built))
		},
		build: func(plantedChoice) plantedChoice { return s },
	}
}

// A chosenControl is one of the two calibrations that goracle adds for the
// state with a probe, which chooses their histories. The other such state
// chooses its own.
type chosenControl struct {
	Property pretendProperty
	Tests    [][]event // the fixed histories, at least one
	// Entering are constructions that name the state. Each builds the test at
	// its index. There is always one more, which does not name it.
	Entering []int
	// NotEntered and Entered number the fixed histories, and then the
	// constructions. One past them all is a name that nothing has, and -1
	// chooses nothing.
	NotEntered, Entered int
	// Forced is the answer that the control forces.
	Forced bool
	// Second says that the state is the property's second one with a probe.
	Second bool
	// AlsoRefunded says that the fixed histories name the state refunded too.
	AlsoRefunded bool
	// Probeless says that the state chooses histories but has no probe.
	Probeless bool
}

func (c chosenControl) state() tiedState {
	if c.Second {
		return tiedStates[1]
	}
	return tiedStates[0]
}

func (c chosenControl) otherState() tiedState {
	c.Second = !c.Second
	return c.state()
}

func (c chosenControl) possible() chosenControl {
	c.Property.TiesProbes = true
	c.Entering = slices.Clone(c.Entering)
	for i := range c.Entering {
		c.Entering[i] %= len(c.Tests)
	}
	last := len(c.Tests) + len(c.Entering)
	c.NotEntered, c.Entered = min(c.NotEntered, last), min(c.Entered, last)
	if c.NotEntered < 0 {
		c.Entered = max(c.Entered, 0) // Without both, the controls search.
	}
	return c
}

func (c chosenControl) name(chosen int) Selector {
	if chosen < len(c.Tests) {
		return Fixed(fmt.Sprint(chosen))
	}
	return Constructed(fmt.Sprint(chosen - len(c.Tests)))
}

func expectedChosenControl(c chosenControl) (report calibrationReport) {
	c = c.possible()
	last := len(c.Tests) + len(c.Entering)
	if c.Entered < 0 && len(c.Entering) == 1 {
		c.Entered = len(c.Tests) // The one construction that names the state.
	}
	if c.Probeless || c.NotEntered < 0 || c.Entered < 0 || c.NotEntered == last || c.Entered == last {
		return calibrationReport{Says: "does not load"}
	}
	chosen := c.Entered
	if c.Forced {
		chosen = c.NotEntered
	}
	clean := plantedAnswer{Property: c.Property, Choice: byName, WrongDriver: true}
	test, name := chosen, fmt.Sprint("fixed history: ", chosen)
	if built := chosen - len(c.Tests); built >= 0 {
		test, name = c.Entering[built], fmt.Sprint("constructed history: ", built)
		clean.Promises = []string{c.state().name}
	} else if c.AlsoRefunded {
		clean.Promises = []string{"refunded"}
	}
	events := c.Tests[test]
	report.Says, report.Cause = clean.expectedClean(events)
	report.Ran = []int{test}
	switch {
	case report.Says == "timeout":
		return report
	case report.Says != "":
	case slices.Contains(events, c.state().expected) == c.Forced:
		report.Says = "the probe says so already"
	default:
		return calibrationReport{Says: "caught", Ran: []int{test, test}}
	}
	report.On = name
	return report
}

func chosenControlOf(t *testing.T, c chosenControl) (report calibrationReport) {
	c = c.possible()
	r := &pretendRun{property: c.Property, tests: c.Tests}
	source := Generated[pretendHistory]{Arbitrary: r.inOrder(new(int)), Runs: 1, Measured: c.Property.measured()}
	for i := range c.Tests {
		fixed := FixedHistory[pretendHistory]{Name: fmt.Sprint(i), History: r.history(i)}
		if c.AlsoRefunded {
			fixed.Enters = []string{"refunded"}
		}
		source.Fixed = append(source.Fixed, fixed)
	}
	for i, state := range source.Measured {
		if state.Probe != "" { // The chosen state replaces them below.
			source.Measured[i].Histories = ProbeHistories{NotEntered: Fixed("0"), Entered: Fixed("0")}
		}
	}
	for i, test := range c.Entering {
		source.Constructed = append(source.Constructed, ConstructedHistory[pretendHistory]{
			Name: fmt.Sprint(i), Enters: []string{c.state().name}, Build: func(pretendHistory) pretendHistory { return r.history(test) },
		})
	}
	another := ConstructedHistory[pretendHistory]{Name: "another", Build: func(pretendHistory) pretendHistory { return r.history(0) }}
	at := slices.IndexFunc(source.Measured, func(state State) bool { return state.Name == c.state().name })
	state := source.Measured[at]
	state.Histories = ProbeHistories{}
	if c.NotEntered >= 0 {
		state.Histories.NotEntered = c.name(c.NotEntered)
	}
	if c.Entered >= 0 {
		state.Histories.Entered = c.name(c.Entered)
	}
	probe := state.Probe
	if c.Probeless {
		state.Probe = ""
	}
	if source.Measured[at] = state; len(c.Entering) > 0 {
		// A state that a construction names must be required. Both are, since a
		// failure names the first state that is declared.
		source.States, source.Measured = source.Measured[len(bothStates):], source.Measured[:len(bothStates)]
		another.Enters = []string{c.otherState().name}
	}
	source.Constructed = append(source.Constructed, another)
	p := r.declare(source)
	p.Calibrations = []Calibration[pretendHistory]{{Name: "planted", History: Fixed("0"), Law: "payment law", Fault: Mutant(p.Driver)}}
	right := p.Driver
	p.Driver = func(ctx context.Context, h pretendHistory, observe Observe) error {
		report.Ran = append(report.Ran, h.Test)
		return right(ctx, h, observe)
	}
	units, err := r.units(t, p)
	if err != nil {
		report.Says = err.Error()
		for _, asked := range []string{"probe state %[1]q: ", `"probe %[2]s forced `} {
			if strings.HasPrefix(report.Says, "pretend: calibration history selector for "+fmt.Sprintf(asked, state.Name, probe)) {
				report.Says = "does not load"
			}
		}
		return report
	}
	answer := "not entered"
	if c.Forced {
		answer = "entered"
	}
	r.runCalibration(t, units, fmt.Sprintf("probe %s forced %s (state %q)", probe, answer, state.Name), &report)
	return report
}

// builtInputs are the bases from which the calibrations of these names build
// the same construction, when they are declared in this order.
func builtInputs(t *testing.T, names []string, env map[string]string) (inputs map[string]uint64, err error) {
	r := &pretendRun{property: pretendProperty{Holds: "nothing"}, tests: [][]event{nil}, env: env}
	next, drawn := 0, uint64(0)
	p := r.declare(Generated[pretendHistory]{
		Arbitrary:   r.drawing(&next, &drawn),
		Runs:        1,
		Constructed: []ConstructedHistory[pretendHistory]{{Name: "built", Build: func(h pretendHistory) pretendHistory { return h }}},
	})
	for _, name := range names {
		p.Calibrations = append(p.Calibrations, Calibration[pretendHistory]{Name: name, History: Constructed("built"), Law: "payment law", Fault: Mutant(p.Driver)})
	}
	units, err := r.units(t, p)
	inputs = make(map[string]uint64)
	for _, u := range units {
		if name, ok := strings.CutPrefix(u.raw, "calibration: "); ok {
			r.run(t, units, u.raw)
			inputs[name] = drawn
		}
	}
	return inputs, err
}

// An inputsReport compares the inputs of two declarations, the second in
// another order and under another seed.
type inputsReport struct {
	// Same says that each name got the same input in both, and Distinct that
	// no two names got the same one.
	Same, Distinct bool
}

func inputsOf(t *testing.T, names []string) (inputsReport, error) {
	first, err := builtInputs(t, names, nil)
	if err != nil {
		return inputsReport{}, err
	}
	backwards := slices.Clone(names)
	slices.Reverse(backwards)
	second, err := builtInputs(t, append(backwards, "one more"), map[string]string{"GORACLE_SEED": "7"})
	delete(second, "one more")
	distinct := make(map[uint64]bool)
	for _, input := range first {
		distinct[input] = true
	}
	return inputsReport{maps.Equal(first, second), len(distinct) == len(names)}, err
}

var anyIndex = gen.Integer(-1, 5)

func TestCalibrationChoice(t *testing.T) {
	const authority = "docs/reference.md#histories-and-reach"
	word := gen.ConstantFrom("4 then 6", "nothing", "7", "77")
	Run(t,
		Property[plantedChoice, Trace]{
			ID: "runner.calibration-choice",
			Law: Law{
				Statement: "A calibration's choice must fit its source and mean exactly one of its histories: the name of a fixed history or of a construction, or the index or label of a case. " +
					"A required difference must not hold in an empty text. " +
					"Otherwise the property does not load, the failure names the calibration, and no driver runs. " +
					"Another history with equal data never stands in for the chosen one.",
				Authority: authority,
				Limits:    "Up to three histories of each kind, and three names.",
			},
			Owns: []string{"calibrate.go#Selector.only", "calibrate.go#pickCase", "calibrate.go#campaigns.pick", "compile.go#ResolvedProperty.differences"},
			Histories: Generated[plantedChoice]{
				Arbitrary: gen.Struct(
					gen.Field(func(c *plantedChoice) *choice { return &c.By }, gen.ConstantFrom(everyChoice[:5]...)),
					gen.Field(func(c *plantedChoice) *string { return &c.Name }, word),
					gen.Field(func(c *plantedChoice) *int { return &c.Index }, gen.Integer(-1, 3)),
					gen.Field(func(c *plantedChoice) *string { return &c.Difference }, gen.ConstantFrom("text", "text", "text", "empty text", "a pattern that needs nothing")),
					gen.Field(func(c *plantedChoice) *bool { return &c.Enumerated }, gen.Bool()),
					gen.Field(func(c *plantedChoice) *[]string { return &c.Names }, gen.Slice(word, 0, 3)),
					gen.Field(func(c *plantedChoice) *[]string { return &c.Built }, gen.UniqueSlice(word, itself[string], 0, 3)),
				),
				FixedSeeds:  []uint64{1},
				Runs:        150,
				States:      statesOf(choiceSituations),
				Constructed: constructedFrom(choiceSituations),
			},
			Reached: reachedIn(choiceSituations),
			Model:   func(c plantedChoice, _ Trace) Trace { return Trace{{"loads", expectedChoice(c)}} },
			Driver: func(_ context.Context, c plantedChoice, observe Observe) error {
				observe("loads", choiceOf(t, c))
				return nil
			},
			Check: Exact[plantedChoice],
			Calibrations: []Calibration[plantedChoice]{
				{Name: "a name that nothing has loads", History: Constructed("a name that nothing has"), Law: "loads", Fault: alwaysReports[plantedChoice](choiceReport{Loads: true})},
				{Name: "the first of two will do", History: Constructed("a label that two cases have"), Law: "loads", Fault: alwaysReports[plantedChoice](choiceReport{Loads: true})},
				{Name: "a construction stands in for a fixed history", History: Constructed("a fixed history by the name of a construction"), Law: "loads", Fault: alwaysReports[plantedChoice](choiceReport{Loads: true})},
				{Name: "an empty difference loads", History: Constructed("an empty difference"), Law: "loads", Fault: alwaysReports[plantedChoice](choiceReport{Loads: true})},
				{Name: "the failure does not say which calibration", History: Constructed("a name that nothing has"), Law: "loads", Fault: alwaysReports[plantedChoice](choiceReport{})},
				{Name: "the driver runs first", History: Constructed("a name that nothing has"), Law: "loads", Fault: alwaysReports[plantedChoice](choiceReport{Names: true, Ran: 1})},
			},
		},
		Property[chosenControl, Trace]{
			ID: "runner.calibration-controls",
			Law: Law{
				Statement: "A state with a probe may choose the two histories that its forced checks run, each a fixed history or a construction. " +
					"The one that does not enter must be chosen. " +
					"A state without a probe may not choose any. " +
					"The one that enters may be left out when exactly one construction names the state. " +
					"Each check runs only its history, whose clean run must pass, enter the states that the history names, and give the answer that is not forced.",
				Authority: authority,
				Limits:    "One to three fixed histories and up to two constructions that name the state, for either of two states with a probe.",
			},
			Owns: []string{"calibrate.go#property.controls", "calibrate.go#property.bound"},
			Histories: Generated[chosenControl]{
				Arbitrary: gen.Struct(
					gen.Field(func(c *chosenControl) *pretendProperty { return &c.Property }, anyCacheProperty),
					gen.Field(func(c *chosenControl) *[][]event { return &c.Tests }, gen.Slice(anyCleanEvents, 1, 3)),
					gen.Field(func(c *chosenControl) *[]int { return &c.Entering }, gen.Slice(gen.Integer(0, 2), 0, 2)),
					gen.Field(func(c *chosenControl) *int { return &c.NotEntered }, anyIndex),
					gen.Field(func(c *chosenControl) *int { return &c.Entered }, anyIndex),
					gen.Field(func(c *chosenControl) *bool { return &c.Forced }, gen.Bool()),
					gen.Field(func(c *chosenControl) *bool { return &c.Second }, gen.Bool()),
					gen.Field(func(c *chosenControl) *bool { return &c.AlsoRefunded }, gen.ConstantFrom(false, false, false, true)),
					gen.Field(func(c *chosenControl) *bool { return &c.Probeless }, gen.ConstantFrom(false, false, false, true)),
				),
				FixedSeeds:  []uint64{1},
				Runs:        150,
				States:      statesOf(chosenSituations),
				Constructed: constructedFrom(chosenSituations),
			},
			Reached: reachedIn(chosenSituations),
			Model:   func(c chosenControl, _ Trace) Trace { return Trace{{"control", expectedChosenControl(c)}} },
			Driver: func(_ context.Context, c chosenControl, observe Observe) error {
				observe("control", chosenControlOf(t, c))
				return nil
			},
			Check: Exact[chosenControl],
			Calibrations: []Calibration[chosenControl]{
				{Name: "the only construction is not found", History: Constructed("the only construction is chosen"), Law: "control", Fault: alwaysReports[chosenControl](calibrationReport{Says: "does not load"})},
				{Name: "only the state with the probe counts", History: Constructed("a fixed history misses another state that it names"), Law: "control", Fault: alwaysReports[chosenControl](calibrationReport{Says: "caught", Ran: []int{1, 1}})},
				{Name: "histories without a probe load", History: Constructed("the state has no probe"), Law: "control", Fault: alwaysReports[chosenControl](calibrationReport{Says: "caught", Ran: []int{1, 1}})},
				{Name: "the first of two constructions will do", History: Constructed("two constructions name the state"), Law: "control", Fault: alwaysReports[chosenControl](calibrationReport{Says: "caught", Ran: []int{1, 1}})},
				{Name: "a history that says so already will do", History: Constructed("the probe says so already"), Law: "control", Fault: alwaysReports[chosenControl](calibrationReport{Says: "caught", Ran: []int{1, 1}})},
			},
		},
		Property[[]string, Trace]{
			ID: "runner.calibration-inputs",
			Law: Law{
				Statement: "A calibration that chooses a construction gets the same input whatever other calibrations the property has, in whatever order, and whatever seed the run has. " +
					"Calibrations with other names get other inputs.",
				Authority: authority,
				Limits:    "Up to twelve names, some outside ASCII. Two names may get one input in general, since a seed has 32 bits.",
			},
			Owns: []string{"calibrate.go#calibrationSeed", "calibrate.go#campaigns.pick"},
			Histories: Generated[[]string]{
				Arbitrary:  gen.UniqueSlice(gen.ConstantFrom("a", "b", "ab", "ba", "a b", "größe", "grösse", "🙂", "🙃", "calibration 1", "calibration 2", "calibration 12"), itself[string], 1, 12),
				FixedSeeds: []uint64{1},
				Runs:       50,
				Fixed:      []FixedHistory[[]string]{{Name: "two orders of two letters", History: []string{"ab", "ba"}}},
			},
			Model: func([]string, Trace) Trace { return Trace{{"inputs", inputsReport{Same: true, Distinct: true}}} },
			Driver: func(_ context.Context, names []string, observe Observe) error {
				report, err := inputsOf(t, names)
				if err == nil {
					observe("inputs", report)
				}
				return err
			},
			Check: Exact[[]string],
			Calibrations: []Calibration[[]string]{
				{Name: "the order decides", History: Fixed("two orders of two letters"), Law: "inputs", Fault: alwaysReports[[]string](inputsReport{Distinct: true})},
				{Name: "every calibration gets one input", History: Fixed("two orders of two letters"), Law: "inputs", Fault: alwaysReports[[]string](inputsReport{Same: true})},
			},
		},
	)
}

func itself[T any](value T) T { return value }

var chosenSituations = []situation[chosenControl]{
	chosenAs("the only construction is chosen", chosenControl{Entering: []int{1}, Entered: -1}),
	chosenAs("two constructions name the state", chosenControl{Entering: []int{1, 1}, Entered: -1}),
	chosenAs("the probe says so already", chosenControl{NotEntered: 1, Entered: 1, Forced: true}),
	chosenAs("a fixed history that does not enter", chosenControl{Entered: 1, Forced: true}),
	chosenAs("a fixed history misses another state that it names", chosenControl{Entered: 1, Second: true, AlsoRefunded: true}),
	chosenAs("nothing is chosen for the answer no", chosenControl{NotEntered: -1, Entered: 1}),
	chosenAs("the state has no probe", chosenControl{Entered: 1, Probeless: true}),
}

// chosenAs has one test that does not enter the state and then one that does.
func chosenAs(name string, c chosenControl) situation[chosenControl] {
	c.Property, c.Tests = pretendProperty{TiesProbes: true, Holds: "nothing"}, [][]event{{goesWell}, {asksAgain, hitsCache}}
	return situation[chosenControl]{
		name: name,
		holds: func(other chosenControl) bool {
			return len(other.Entering) == len(c.Entering) && (other.Entered < 0) == (c.Entered < 0) && (other.NotEntered < 0) == (c.NotEntered < 0) &&
				other.Forced == c.Forced && other.Probeless == c.Probeless && other.AlsoRefunded == c.AlsoRefunded && expectedChosenControl(other).Says == expectedChosenControl(c).Says
		},
		build: func(chosenControl) chosenControl { return c },
	}
}

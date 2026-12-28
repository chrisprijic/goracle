package goracle

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

const (
	// mixesUpLaws breaks the refund law at a checkpoint that is named like the
	// payment law.
	mixesUpLaws  event = "breaks the refund law where payments are recorded"
	cannotBeRead event = "records something that makes the check panic"
)

// A plantedAnswer is a calibration of a pretend property.
type plantedAnswer struct {
	Property pretendProperty
	Tests    [][]event // at least one
	Choice   choice
	Chosen   int // in Tests, unless the choice is a search
	// Promises are the states that the chosen history names.
	Promises []string
	// WrongDriver says that the fault is a driver, and not a changed trace.
	WrongDriver bool
	// Adds is what the fault adds to a right answer. With driverFails, the
	// fault fails.
	Adds []event
	// OnlyRefunds says that the fault changes only a history with a refund.
	OnlyRefunds bool
	Law         string
	Difference  string // a name in requiredDifferences
}

// A choice is how a calibration gets its history.
type choice string

const (
	byName         choice = "the name of a fixed history"
	byConstruction choice = "the name of a built history"
	byIndex        choice = "the index of a case"
	byLabel        choice = "the label of a case"
	byDefaultLabel choice = "the label of a case that the property does not label"
	searches       choice = "a search of a generated source"
	searchesCases  choice = "a search of the cases"
)

var everyChoice = []choice{byName, byConstruction, byIndex, byLabel, searches, searchesCases, byDefaultLabel}

func (c choice) enumerated() bool {
	return c == byIndex || c == byLabel || c == byDefaultLabel || c == searchesCases
}

func (c choice) searches() bool { return c == searches || c == searchesCases }

var requiredDifferences = map[string]*regexp.Regexp{
	"none":                        nil,
	"text that it has":            Literal("was recorded"),
	"text that it lacks":          Literal("^observation"),
	"a pattern that it matches":   regexp.MustCompile(`^observation \d was`),
	"a pattern that it misses":    regexp.MustCompile(`^\d`),
	"that it is about the second": Literal("observation 2 was"),
}

// possible makes the parts fit each other.
func (c plantedAnswer) possible() plantedAnswer {
	c.Chosen %= len(c.Tests)
	if c.Choice.enumerated() {
		c.Property.TiesProbes = false
	}
	if c.Choice == byDefaultLabel {
		c.Property.Holds = "nothing" // The label is the history's data.
	}
	if !c.WrongDriver { // Only a driver can spin.
		c.Adds = slices.DeleteFunc(slices.Clone(c.Adds), func(e event) bool { return e == spinsClock })
	}
	// Only a fixed or a built history names states, which must be declared.
	c.Promises = slices.DeleteFunc(slices.Clone(c.Promises), func(state string) bool {
		return c.Choice.searches() || c.Choice.enumerated() || !slices.Contains(c.Property.states(), state)
	})
	return c
}

// A calibrationReport is what came of a calibration.
type calibrationReport struct {
	Says string
	// On is the history that a failure names, and Cause what it wraps.
	On    string
	Cause blame
	// Ran and RanWrong are the tests that the property's driver and the wrong
	// one ran.
	Ran, RanWrong []int
	// Built is the base of each build of the chosen construction, numbered in
	// the order in which it was first drawn.
	Built []int
	// Plans counts how often a history was resolved.
	Plans int
}

// expectedCalibration follows the calibration from one candidate to the next.
func expectedCalibration(c plantedAnswer) (report calibrationReport) {
	c = c.possible()
	names, tests := c.candidates()
	for i, name := range names {
		events := c.Tests[tests[i]]
		report.Ran = append(report.Ran, tests[i])
		if c.Choice == byConstruction {
			report.Built = append(report.Built, 0)
		}
		expectedClean := c.expectedClean
		if c.Choice.searches() {
			expectedClean = c.expectedSearched
		}
		says, cause := expectedClean(events)
		if says == "try the next" {
			continue
		}
		if says == "" && c.WrongDriver {
			report.RanWrong = append(report.RanWrong, tests[i])
			if c.Choice == byConstruction {
				report.Built = append(report.Built, 0)
			}
		}
		if says == "" {
			says, cause = c.expectedJudgment(events)
		}
		if c.Choice.searches() && c.WrongDriver && slices.Contains([]string{"passed", "wrong law", "wrong difference"}, says) {
			continue
		}
		if says != "caught" && says != "timeout" {
			report.On = name
		}
		report.Says, report.Cause, report.Plans = says, cause, len(report.Ran)+len(report.RanWrong)
		if says == "timeout" { // The unit reports nothing else, whatever it still did.
			report.Built, report.Plans = nil, 0
		}
		return report
	}
	report.Says, report.Plans = "no history", len(report.Ran)+len(report.RanWrong)
	return report
}

// candidates are the histories that the calibration may run, in order. A
// search of a generated source takes the fixed histories, the two built ones, and
// 100 drawn ones. Building took the first two draws.
func (c plantedAnswer) candidates() (names []string, tests []int) {
	add := func(name string, test int) { names, tests = append(names, name), append(tests, test) }
	switch c.Choice {
	case byName:
		add(fmt.Sprint("fixed history: ", c.Chosen), c.Chosen)
	case byConstruction:
		add("constructed history: built", c.Chosen)
	case byIndex, byLabel:
		add(fmt.Sprint("case ", c.Chosen), c.Chosen)
	case byDefaultLabel:
		add(defaultLabel(c.Chosen), c.Chosen)
	case searchesCases:
		for i := range c.Tests {
			add(fmt.Sprint("case ", i), i)
		}
	case searches:
		for i := range c.Tests {
			add(fmt.Sprint("fixed history: ", i), i)
		}
		add("constructed history: built", c.Chosen)
		add("constructed history: second", (c.Chosen+1)%len(c.Tests))
		for i := range 100 {
			add(fmt.Sprint("sample ", i), (i+2)%len(c.Tests))
		}
	}
	return names, tests
}

func (c plantedAnswer) changes(events []event) bool {
	return !c.OnlyRefunds || slices.Contains(events, refunds)
}

// expectedClean is why the calibration ends before its wrong answer is judged,
// or empty.
func (c plantedAnswer) expectedClean(events []event) (says string, cause blame) {
	clean, entered := expectedOutcome(c.Property, c.Property.states(), events)
	switch {
	case clean.On == "timeout" && !happensLate(events):
		return "timeout", blame{}
	case clean.On != "non-data" && c.Property.stopped(events) != "":
		return "the clean run failed", blame{On: c.Property.stopped(events)}
	case clean.On == "timeout":
		return "timeout", blame{}
	case clean.On != "nothing":
		return "the clean run failed", clean
	case slices.ContainsFunc(c.Promises, func(state string) bool { return !slices.Contains(entered, state) }):
		return "missed a state", blame{}
	case !c.WrongDriver && !c.changes(events):
		return "did not apply", blame{}
	case c.corruptionFails(events):
		return "the wrong answer failed", blame{On: "a panic in corrupt"}
	}
	return "", blame{}
}

// expectedSearched is expectedClean for a candidate of a search, which does not
// mind a state that nobody declared.
func (c plantedAnswer) expectedSearched(events []event) (says string, cause blame) {
	clean, _ := expectedOutcome(c.Property, nil, events)
	switch {
	case clean.On == "timeout" && !happensLate(events):
		return "timeout", blame{}
	case clean.On == "non-data":
		return "failed", clean
	case c.corruptionFails(events):
		return "failed", blame{On: "a panic in corrupt"}
	case !c.WrongDriver && !c.changes(events), c.Property.stopped(events) != "":
		return "try the next", blame{}
	case clean.On == "timeout":
		return "timeout", blame{}
	case clean.On == "a panic of the model", clean.On == "the encoding limit":
		return "failed", clean
	case clean.On != "nothing":
		return "try the next", blame{}
	}
	return "", blame{}
}

func (c plantedAnswer) corruptionFails(events []event) bool {
	return !c.WrongDriver && c.changes(events) && slices.Contains(c.Adds, driverFails)
}

// happensLate says that the unit's time runs out only once the test is judged.
func happensLate(events []event) bool {
	for _, e := range events {
		if e == timesOut || e == stopsEarly || e == driverFails {
			return e != timesOut
		}
	}
	return true
}

// expectedJudgment is what the check makes of the wrong answer.
func (c plantedAnswer) expectedJudgment(events []event) (says string, cause blame) {
	failed := "the wrong answer failed"
	if c.Choice.searches() {
		failed = "failed"
	}
	broken, readable, spun, cutShort := "", true, false, false
	if c.changes(events) {
		for _, e := range c.Adds {
			cutShort = cutShort || spun && e != spinsClock // Another spin records nothing.
			switch {
			case e == recordsNonData:
				return failed, blame{On: "non-data"}
			case spun: // Nobody judges what comes after a spin.
			case e == spinsClock:
				spun = true
			case e == driverFails && (broken == "" || !readable):
				return failed, blame{On: "driver"}
			case e == cannotBeRead:
				readable = false
			case e == mixesUpLaws && broken == "":
				broken = "refund law"
			case e != driverFails && broken == "":
				broken = c.Property.checkpoint(e)
			}
			if e == driverFails {
				break
			}
		}
	}
	if spun && broken == "" {
		broken = "bounded clock"
	}
	isAboutSecond := len(events) == 1 // The value comes first, then one observation for each event.
	switch {
	case !readable && cutShort: // The clock decides when the check cannot.
		broken = "bounded clock"
	case !readable:
		return failed, blame{On: "a panic in check"}
	}
	switch {
	case broken == "":
		return "passed", blame{}
	case broken != c.Law:
		return "wrong law", blame{}
	case broken == "bounded clock" && c.Difference != "none": // Its difference is about time.
		return "wrong difference", blame{}
	case c.Difference == "text that it lacks", c.Difference == "a pattern that it misses", c.Difference == "that it is about the second" && !isAboutSecond:
		return "wrong difference", blame{}
	}
	return "caught", blame{}
}

// calibrationOf declares the calibration between two that it must not be
// confused with, and runs only that one.
func calibrationOf(t *testing.T, c plantedAnswer) (report calibrationReport, err error) {
	c = c.possible()
	r := &pretendRun{property: c.Property, tests: c.Tests}
	next, drawn := 0, uint64(0)
	var bases []uint64
	source := Generated[pretendHistory]{
		Arbitrary:  r.drawing(&next, &drawn),
		Runs:       1,
		FixedSeeds: []uint64{1},
		Measured:   c.Property.measured(),
		Constructed: []ConstructedHistory[pretendHistory]{{Name: "built", Build: func(pretendHistory) pretendHistory {
			if !slices.Contains(bases, drawn) {
				bases = append(bases, drawn)
			}
			if c.Choice == byConstruction {
				report.Built = append(report.Built, slices.Index(bases, drawn))
			}
			return r.history(c.Chosen)
		}}},
	}
	for i := range c.Tests {
		source.Fixed = append(source.Fixed, FixedHistory[pretendHistory]{Name: fmt.Sprint(i), History: r.history(i)})
	}
	building := func(name string, test int) ConstructedHistory[pretendHistory] {
		return ConstructedHistory[pretendHistory]{Name: name, Build: func(pretendHistory) pretendHistory { return r.history(test) }}
	}
	calibration := Calibration[pretendHistory]{Name: "planted", Law: c.Law, Difference: requiredDifferences[c.Difference]}
	switch c.Choice {
	case byName:
		calibration.History = Fixed(fmt.Sprint(c.Chosen))
		source.Fixed[c.Chosen].Enters = c.Promises
		// It has equal data, but another name, and names another state.
		twin := FixedHistory[pretendHistory]{Name: "twin", History: r.history(c.Chosen), Enters: []string{"used up"}}
		source.Fixed = slices.Insert(source.Fixed, 0, twin)
	case byConstruction:
		calibration.History = Constructed("built")
		source.Constructed[0].Enters = c.Promises
		// The states that a construction names must be required.
		promised := func(state State) bool { return slices.Contains(c.Promises, state.Name) }
		source.States = slices.DeleteFunc(c.Property.measured(), func(state State) bool { return !promised(state) })
		source.Measured = slices.DeleteFunc(source.Measured, promised)
		source.Constructed = slices.Insert(source.Constructed, 0, building("twin", c.Chosen))
	case searches:
		source.Constructed = append(source.Constructed, building("second", (c.Chosen+1)%len(c.Tests)))
	case byIndex:
		calibration.History = At(c.Chosen)
	case byLabel:
		calibration.History = Labeled(fmt.Sprint("case ", c.Chosen))
	case byDefaultLabel:
		calibration.History = Labeled(defaultLabel(c.Chosen))
	}
	p := r.declare(source)
	if c.Choice.enumerated() {
		cases := Enumerated[pretendHistory]{Measured: c.Property.states()}
		for i := range c.Tests {
			cases.Cases = append(cases.Cases, r.history(i))
		}
		p.Histories = cases
		if c.Choice != byDefaultLabel {
			p.Label = func(h pretendHistory) string { return fmt.Sprint("case ", h.Test) }
		}
	}
	right := p.Driver
	p.Driver = func(ctx context.Context, h pretendHistory, observe Observe) error {
		report.Ran = append(report.Ran, h.Test)
		return right(ctx, h, observe)
	}
	p.Resolve = func(h pretendHistory) pretendHistory { report.Plans++; return h }
	exact := p.Check
	p.Check = func(h pretendHistory, trace, expected Trace) *Violation {
		v := exact(h, trace, expected)
		if slices.ContainsFunc(trace, func(o Observation) bool { return o.Value == string(cannotBeRead) }) {
			panic("the check cannot read this")
		}
		first := slices.IndexFunc(trace, func(o Observation) bool { return o.Value == "wrong" || o.Value == string(mixesUpLaws) })
		if first >= 0 && trace[first].Value == string(mixesUpLaws) {
			v.Law = "refund law"
		}
		return v
	}
	calibration.Fault = c.fault(right, &report.RanWrong)
	other := Calibration[pretendHistory]{Name: "other", Law: "another law", Fault: calibration.Fault}
	switch c.Choice { // The others search when this one does not, and the reverse.
	case searches:
		other.History = Fixed("0")
	case searchesCases:
		other.History = At(0)
	}
	last := other
	last.Name = "last"
	p.Calibrations = []Calibration[pretendHistory]{other, calibration, last}
	units, err := r.units(t, p)
	if err != nil {
		return report, err
	}
	next, bases, report.Built, report.Plans = 0, nil, nil, 0 // Registration built a history too.
	r.runCalibration(t, units, "planted", &report)
	return report, nil
}

// drawing is inOrder, and keeps the number that the stream's seed gave.
func (r *pretendRun) drawing(next *int, drawn *uint64) gen.Arbitrary[pretendHistory] {
	return gen.Custom(
		func(random *rand.Rand) pretendHistory {
			*drawn = random.Uint64()
			*next++
			return r.history((*next - 1) % len(r.tests))
		},
		func(pretendHistory) iter.Seq[pretendHistory] { return func(func(pretendHistory) bool) {} },
		func(pretendHistory) bool { return true },
	)
}

// fault is the wrong answer. A wrong driver does what right does first.
func (c plantedAnswer) fault(right Driver[pretendHistory], ran *[]int) Fault[pretendHistory] {
	added := func(e event) Observation {
		switch e {
		case recordsNonData:
			return Observation{c.Property.checkpoint(e), func() {}}
		case mixesUpLaws, cannotBeRead:
			return Observation{c.Property.checkpoint(e), string(e)}
		}
		return Observation{c.Property.checkpoint(e), "wrong"}
	}
	if c.WrongDriver {
		return Mutant(func(ctx context.Context, h pretendHistory, observe Observe) error {
			*ran = append(*ran, h.Test)
			if err := right(ctx, h, observe); err != nil || !c.changes(c.Tests[h.Test]) {
				return err
			}
			for _, e := range c.Adds {
				switch e {
				case driverFails:
					return c.Property.fail()
				case spinsClock:
					_ = UseClock(ctx, ClockOptions{MaxTime: clockBudget}, func(ctx context.Context) error {
						spins["it ticks"](ctx)
						return nil
					})
					continue
				}
				observe(added(e).Checkpoint, added(e).Value)
			}
			return nil
		})
	}
	return Corrupt(func(trace Trace, h pretendHistory) (Trace, bool) {
		if !c.changes(c.Tests[h.Test]) {
			return trace, false
		}
		for _, e := range c.Adds {
			if e == driverFails {
				panic("the corruption fails")
			}
			trace = append(trace, added(e))
		}
		return trace, true
	})
}

// defaultLabel is the data of a history that holds nothing.
func defaultLabel(test int) string { return fmt.Sprintf(`{"Test":%d,"Value":null}`, test) }

var namedHistory = regexp.MustCompile(`(fixed|constructed) history: \w+|case \d+|\{.*null\}|sample \d+`)

// calibrationTexts are what the runner's text about a calibration says, the
// first that it holds.
var calibrationTexts = []struct{ text, says string }{
	{"selected clean run failed: ", "the clean run failed"},
	{"selected history did not enter the required opposite clean probe premise", "the probe says so already"},
	{"selected history did not enter ", "missed a state"},
	{"selected corruption did not apply", "did not apply"},
	{"selected corruption failed: ", "the wrong answer failed"},
	{"selected mutant judgment failed: ", "the wrong answer failed"},
	{"selected mutant run failed: ", "the wrong answer failed"},
	{"but the check passed it.", "passed"},
	{"but the check reported law ", "wrong law"},
	{"but the check reported difference ", "wrong difference"},
	{" found no history whose clean trace passes and where the check reports ", "no history"},
	{` on "`, "failed"},
}

// runCalibration runs the calibration of that name and reads its report,
// which must name the calibration.
func (r *pretendRun) runCalibration(t *testing.T, units []unit, name string, report *calibrationReport) {
	at := slices.IndexFunc(units, func(u unit) bool { return u.raw == "calibration: "+name })
	if at < 0 {
		report.Says = "no such calibration"
		return
	}
	r.unit = &unitState{t: t, out: &r.printed, property: "pretend", name: units[at].raw}
	err := r.unit.run(func(state *unitState) error { return units[at].run(t, state) })
	if err == nil {
		report.Says = "caught"
		return
	}
	if r.property.blamed(err).On == "timeout" {
		report.Says, report.Built, report.Plans = "timeout", nil, 0
		return
	}
	text, named := strings.CutPrefix(err.Error(), fmt.Sprintf("pretend: calibration %q", name))
	at = slices.IndexFunc(calibrationTexts, func(known struct{ text, says string }) bool { return strings.Contains(text, known.text) })
	if !named || at < 0 {
		report.Says = err.Error()
		return
	}
	report.Says = calibrationTexts[at].says
	if report.Says != "no history" { // It lists some that it tried.
		report.On = namedHistory.FindString(text)
	}
	if strings.HasSuffix(report.Says, "failed") {
		report.Cause = r.property.blamed(err)
		if panicked := (*PanicError)(nil); errors.As(err, &panicked) && !slices.Contains([]string{"model", "driver", "clock"}, panicked.Phase) {
			report.Cause = blame{On: "a panic in " + panicked.Phase}
		}
	}
}

// A driver that records something else each time cannot be trusted, so the
// runner runs some histories twice and compares what the two runs recorded.
//
// Say a shop gives every order the next number, and a test records the total
// and the number. Its check looks only at the total, so the test passes. When
// it fails one day, on order 1047, running it again gives order 1048, and
// nobody can tell the bug from the counter.
//
//	Run(t, order)        // records total 4, order 1047, then total 4, order 1048 → recorded different traces at observation 1
//	Run(t, orderIsNew)   // records total 4, is new, both times → passes
//	Run(t, receipt)      // records total 4, and only the first time a receipt → recorded different traces at observation 1
//	Run(t, basket)       // records a map of prices → passes, whatever order the map was built in
//	Run(t, basket)       // the price of milk in the map changes → recorded different traces at observation 0
//	Run(t, dropped)      // the connection drops in the second run → connection reset
//
// The driver acts out the two runs through the real runner, and the model
// knows what each recorded value is as data. TestDeterminismInPlainGo compares
// the two without the runner's help.
//
// Limits: which probes each run called belongs to TestAgreement, and which
// cases of a long list run twice to TestDeterminismOfAList. No controlled
// clock.
package goracle

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"iter"
	"maps"
	"math"
	"math/rand/v2"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// A requestError carries data that its text leaves out.
type requestError struct{ Request int }

func (*requestError) Error() string { return "request failed" }

// A seenValue is something that a driver records.
type seenValue struct {
	make func() any
	// data is what the value is as data. Two values with one data are the same.
	data string
	// rejected is what to blame for a value that cannot be recorded.
	rejected string
}

var seenValues = map[string]seenValue{
	"4":                         {make: func() any { return 4 }, data: "4"},
	"5":                         {make: func() any { return 5 }, data: "5"},
	"4.0":                       {make: func() any { return 4.0 }, data: "4.0"},
	"zero":                      {make: func() any { return 0.0 }, data: "0"},
	"minus zero":                {make: func() any { return math.Copysign(0, -1) }, data: "-0"},
	"not a number":              {make: func() any { return math.NaN() }, data: "NaN"},
	"infinity":                  {make: func() any { return math.Inf(1) }, data: "inf"},
	"minus infinity":            {make: func() any { return math.Inf(-1) }, data: "-inf"},
	"nothing":                   {make: func() any { return nil }, data: "nil"},
	"tea":                       {make: func() any { return "tea" }, data: "tea"},
	"a basket, tea at 4":        {make: func() any { return basket{[]string{"tea"}, pricesOf("tea", 4)} }, data: "tea; tea: 4"},
	"a basket, tea at 5":        {make: func() any { return basket{[]string{"tea"}, pricesOf("tea", 5)} }, data: "tea; tea: 5"},
	"tea, then milk":            {make: func() any { return []string{"tea", "milk"} }, data: "tea, milk"},
	"milk, then tea":            {make: func() any { return []string{"milk", "tea"} }, data: "milk, tea"},
	"tea 4 and milk 2":          {make: func() any { return pricesOf("tea", 4, "milk", 2) }, data: "milk: 2, tea: 4"},
	"milk 2 and tea 4":          {make: func() any { return pricesOf("milk", 2, "tea", 4) }, data: "milk: 2, tea: 4"},
	"tea 4 and milk 3":          {make: func() any { return pricesOf("tea", 4, "milk", 3) }, data: "milk: 3, tea: 4"},
	"tea 4 and oats 2":          {make: func() any { return pricesOf("tea", 4, "oats", 2) }, data: "oats: 2, tea: 4"},
	"tea 4":                     {make: func() any { return pricesOf("tea", 4) }, data: "tea: 4"},
	"no tea":                    {make: func() any { return errors.New("no tea") }, data: "no tea"},
	"no tea, in another error":  {make: func() any { return errors.New("no tea") }, data: "no tea"},
	"request 1 failed":          {make: func() any { return &requestError{1} }, data: "request 1"},
	"request 2 failed":          {make: func() any { return &requestError{2} }, data: "request 2"},
	"an order, since 1 failed":  {make: func() any { return fmt.Errorf("order: %w", &requestError{1}) }, data: "order, 1"},
	"an order, since 2 failed":  {make: func() any { return fmt.Errorf("order: %w", &requestError{2}) }, data: "order, 2"},
	"something that is no data": {make: func() any { return func() {} }, rejected: "non-data"},
	"something too deep":        {make: func() any { return tooDeep }, rejected: "the encoding limit"},
}

type basket struct {
	Items  []string
	Prices map[string]int
}

// pricesOf adds the prices to a map in the order given.
func pricesOf(pairs ...any) map[string]int {
	prices := make(map[string]int)
	for pair := range slices.Chunk(pairs, 2) {
		prices[pair[0].(string)] = pair[1].(int)
	}
	return prices
}

// A reading is one observation. Value is a name in seenValues.
type reading struct{ Checkpoint, Value string }

// A recordedRun is what the driver records in one run, and whether it fails
// after that.
type recordedRun struct {
	Readings []reading
	Fails    bool
	// Spin is the reading that a spin of a controlled clock comes before,
	// counted from 1. One past the last is after them all, and 0 is no spin.
	Spin int
}

// compared is what the determinism unit compares: the readings, and then the
// place of the spin.
func (run recordedRun) compared() (all []reading) {
	for _, seen := range run.Readings {
		all = append(all, reading{seen.Checkpoint, seenValues[seen.Value].data})
	}
	if run.Spin > 0 {
		all = append(all, reading{"the clock's cut", fmt.Sprint(min(run.Spin-1, len(run.Readings)))})
	}
	return all
}

type repeatedTest struct {
	First, Second recordedRun
	// How is the way in which a run fails, a name in driverFailures.
	How string
	// Before counts the cases before this one in a list, which record the same
	// in both runs. It is negative for a fixed history of a generated source.
	Before int
}

type repeatReport struct {
	Says string
	// Of is the history that a difference names.
	Of string
	// Resolved and Driven count the calls of Resolve and the driver.
	Resolved, Driven int
}

func expectedRepeat(test repeatedTest) repeatReport {
	before := max(0, test.Before)
	report := repeatReport{Says: "the same", Resolved: before + 1, Driven: 2*before + 2}
	for i, run := range []recordedRun{test.First, test.Second} {
		ended := ""
		for _, seen := range run.Readings {
			ended = cmp.Or(ended, seenValues[seen.Value].rejected)
		}
		if run.Fails {
			ended = cmp.Or(ended, "driver")
		}
		if ended != "" {
			report.Says, report.Driven = ended, 2*before+i+1
			return report
		}
	}
	first, second := test.First.compared(), test.Second.compared()
	for i := range max(len(first), len(second)) {
		if i >= min(len(first), len(second)) || first[i] != second[i] {
			report.Says, report.Of = fmt.Sprint("different at ", i), "fixed history: test"
			if test.Before >= 0 {
				report.Of = fmt.Sprint("case ", test.Before)
			}
			break
		}
	}
	return report
}

var differentTraces = regexp.MustCompile(`two runs of "(.*)" recorded different traces at observation (\d+)`)

func repeatOf(t *testing.T, test repeatedTest) (report repeatReport, err error) {
	r := &pretendRun{property: pretendProperty{Fails: test.How}, tests: [][]event{nil}}
	if test.First.Spin+test.Second.Spin > 0 {
		r.property.Clock = "it waits for its context"
	}
	name, histories := "determinism: fixed history: test", Histories[pretendHistory](Generated[pretendHistory]{
		Arbitrary: r.inOrder(new(int)),
		Runs:      1,
		Fixed:     []FixedHistory[pretendHistory]{{Name: "test"}},
	})
	if test.Before >= 0 {
		var list Enumerated[pretendHistory]
		for i := range test.Before + 1 {
			list.Cases = append(list.Cases, pretendHistory{Test: i})
		}
		name, histories = "determinism", list
	}
	p := r.declare(histories)
	p.Label = func(h pretendHistory) string { return fmt.Sprint("case ", h.Test) }
	p.Resolve = func(h pretendHistory) pretendHistory {
		report.Resolved++
		h.Value = "resolved"
		return h
	}
	drive := func(ctx context.Context, h pretendHistory, observe Observe) error {
		report.Driven++
		if h.Value != "resolved" {
			return errors.New("the driver got a history that was not resolved")
		}
		if h.Test < test.Before {
			observe("price", 4)
			return nil
		}
		now := test.First
		if report.Driven > 2*max(0, test.Before)+1 {
			now = test.Second
		}
		for i, seen := range now.Readings {
			if now.Spin == i+1 {
				<-ctx.Done()
			}
			value := seenValues[seen.Value].make()
			observe(seen.Checkpoint, value)
			switch value := value.(type) { // The runner must keep it as it was when observed.
			case []string:
				clear(value)
			case map[string]int:
				clear(value)
			case basket:
				clear(value.Items)
				clear(value.Prices)
			}
		}
		if now.Spin > len(now.Readings) {
			<-ctx.Done()
		}
		if now.Fails {
			return r.property.fail()
		}
		return ctx.Err()
	}
	p.Driver = drive
	if r.property.Clock != "" {
		p.Driver = func(ctx context.Context, h pretendHistory, observe Observe) error {
			return UseClock(ctx, ClockOptions{}, func(ctx context.Context) error { return drive(ctx, h, observe) })
		}
	}
	units, err := r.units(t, p)
	if err != nil {
		return report, err
	}
	report = repeatReport{}
	report.Says = r.run(t, units, name).On
	if report.Says == "nothing" {
		report.Says = "the same"
	}
	if match := differentTraces.FindStringSubmatch(report.Says); match != nil {
		report.Of, report.Says = match[1], "different at "+match[2]
	}
	return report, nil
}

// repeatSituations are what two runs of one history can differ in.
var repeatSituations = []situation[repeatedTest]{
	runTwice("the runs agree", ran("price", "4"), ran("price", "4")),
	runTwice("only the last value differs", ran("price", "4", "order", "4"), ran("price", "4", "order", "5")),
	runTwice("the second run records less", ran("price", "4", "order", "4"), ran("price", "4")),
	runTwice("the second run records more", ran("price", "4"), ran("price", "4", "order", "4")),
	runTwice("only the name differs", ran("price", "4"), ran("order", "4")),
	runTwice("only the type differs", ran("price", "4"), ran("price", "4.0")),
	runTwice("only the sign of zero differs", ran("price", "minus zero"), ran("price", "zero")),
	runTwice("only the data of an error differs", ran("price", "request 1 failed"), ran("price", "request 2 failed")),
	runTwice("another error has the same data", ran("price", "no tea"), ran("price", "no tea, in another error")),
	runTwice("only the order of a list differs", ran("price", "tea, then milk"), ran("price", "milk, then tea")),
	runTwice("only the order of a map differs", ran("price", "tea 4 and milk 2"), ran("price", "milk 2 and tea 4")),
	runTwice("only a value in a map differs", ran("price", "tea 4 and milk 2"), ran("price", "tea 4 and milk 3")),
	runTwice("only a key in a map differs", ran("price", "tea 4 and milk 2"), ran("price", "tea 4 and oats 2")),
	runTwice("only the second run spins", ran("price", "4"), recordedRun{Readings: ran("price", "4").Readings, Spin: 2}),
	runTwice("only the place of the spin differs", recordedRun{Readings: ran("price", "4").Readings, Spin: 1}, recordedRun{Readings: ran("price", "4").Readings, Spin: 2}),
	runTwice("both runs spin at one place", recordedRun{Readings: ran("price", "4").Readings, Spin: 1}, recordedRun{Readings: ran("price", "4").Readings, Spin: 1}),
	runTwice("what comes after the spin differs", recordedRun{Readings: ran("price", "4").Readings, Spin: 1}, recordedRun{Readings: ran("price", "5").Readings, Spin: 1}),
	runTwice("only the second run fails", ran("price", "4"), recordedRun{Readings: ran("price", "4").Readings, Fails: true}),
}

// ran is a run that records these values, each after its name.
func ran(seen ...string) (run recordedRun) {
	for pair := range slices.Chunk(seen, 2) {
		run.Readings = append(run.Readings, reading{pair[0], pair[1]})
	}
	return run
}

func runTwice(name string, first, second recordedRun) situation[repeatedTest] {
	return situation[repeatedTest]{
		name: name,
		holds: func(test repeatedTest) bool {
			return reflect.DeepEqual(test.First, first) && reflect.DeepEqual(test.Second, second)
		},
		build: func(test repeatedTest) repeatedTest {
			test.First, test.Second = first, second
			return test
		},
	}
}

// A repeatedSource counts the fixed and the built histories of a generated
// source.
type repeatedSource struct{ Fixed, Built int }

// expectedUnits are the determinism units, and the histories that each runs.
func expectedUnits(source repeatedSource) map[string][]string {
	units := make(map[string][]string)
	twice := func(kind string, count int) {
		for i := range count {
			name := fmt.Sprint(kind, i)
			units["determinism: "+name] = []string{name, name}
		}
	}
	twice("fixed history: ", source.Fixed)
	twice("constructed history: ", source.Built)
	twice("generated ", 3)
	return units
}

// unitsOf runs the campaigns at the first seed to learn which histories they
// draw, and then the determinism units.
func unitsOf(t *testing.T, source repeatedSource) (map[string][]string, error) {
	r := &pretendRun{tests: [][]event{nil}}
	histories := Generated[pretendHistory]{
		Arbitrary: gen.Custom(
			func(random *rand.Rand) pretendHistory { return pretendHistory{Value: random.Uint64()} },
			func(pretendHistory) iter.Seq[pretendHistory] { return func(func(pretendHistory) bool) {} },
			func(pretendHistory) bool { return true },
		),
		Runs:       3,
		FixedSeeds: []uint64{1, 2},
	}
	names := make(map[any]string) // by the Value of each history
	for i := range source.Fixed {
		histories.Fixed = append(histories.Fixed, FixedHistory[pretendHistory]{Name: fmt.Sprint(i), History: pretendHistory{Value: i}})
		names[i] = fmt.Sprint("fixed history: ", i)
	}
	for i := range source.Built {
		histories.Constructed = append(histories.Constructed, ConstructedHistory[pretendHistory]{Name: fmt.Sprint(i), Build: func(base pretendHistory) pretendHistory {
			return pretendHistory{Value: fmt.Sprintf("%d from %d", i, base.Value)}
		}})
	}
	p := r.declare(histories)
	var values []any
	p.Model = func(pretendHistory, Trace) Trace { return nil }
	p.Driver = func(_ context.Context, h pretendHistory, _ Observe) error {
		values = append(values, h.Value)
		return nil
	}
	units, err := r.units(t, p)
	if err != nil {
		return nil, err
	}
	run := func(name string) error {
		values = nil
		if b := r.run(t, units, name); b.On != "nothing" {
			return fmt.Errorf("%s: %s", name, b.On)
		}
		return nil
	}
	if err := run("fixed seed 1: generated"); err != nil {
		return nil, err
	}
	for i, value := range values {
		names[value] = fmt.Sprint("generated ", i)
	}
	for i := range source.Built {
		if err := run(fmt.Sprint("fixed seed 1: ", i)); err != nil {
			return nil, err
		}
		names[values[0]] = fmt.Sprint("constructed history: ", i)
	}
	report := make(map[string][]string)
	for _, u := range units {
		if !strings.HasPrefix(u.raw, "determinism") {
			continue
		}
		if err := run(u.raw); err != nil {
			return nil, err
		}
		for _, value := range values {
			report[u.raw] = append(report[u.raw], cmp.Or(names[value], "a history of no name"))
		}
	}
	return report, nil
}

func TestDeterminism(t *testing.T) {
	const authority = "docs/reference.md#histories-and-reach"
	anyRun := gen.Struct(
		gen.Field(func(r *recordedRun) *[]reading { return &r.Readings }, gen.Slice(gen.Struct(
			gen.Field(func(seen *reading) *string { return &seen.Checkpoint }, gen.ConstantFrom("price", "order")),
			gen.Field(func(seen *reading) *string { return &seen.Value }, gen.ConstantFrom(slices.Sorted(maps.Keys(seenValues))...)),
		), 0, 3)),
		gen.Field(func(r *recordedRun) *bool { return &r.Fails }, gen.Bool()),
		gen.Field(func(r *recordedRun) *int { return &r.Spin }, gen.ConstantFrom(0, 0, 0, 0, 1, 2, 4)),
	)
	Run(t,
		Property[repeatedTest, Trace]{
			ID: "runner.determinism",
			Law: Law{
				Statement: "A determinism unit runs its history twice and fails if the trace changes, compared by its data encoding. " +
					"Minus zero is not zero, and the order of a list counts. " +
					"A map is encoded with its keys in sorted order, so every key and value counts, but not their order. " +
					"Where a controlled clock cut the run short counts too. " +
					"Both runs use one plan. A driver's error ends the unit with that error.",
				Authority: authority,
				Limits:    "Up to three values in each run, of a fixed history or of the last of up to four cases. No probe.",
			},
			Owns: []string{"determinism.go#property.determinism", "determinism.go#compareRuns"},
			Histories: Generated[repeatedTest]{
				Arbitrary: gen.Struct(
					gen.Field(func(test *repeatedTest) *recordedRun { return &test.First }, anyRun),
					gen.Field(func(test *repeatedTest) *recordedRun { return &test.Second }, anyRun),
					gen.Field(func(test *repeatedTest) *string { return &test.How }, anyFailure),
					gen.Field(func(test *repeatedTest) *int { return &test.Before }, gen.Integer(-1, 3)),
				),
				FixedSeeds:  []uint64{1},
				Runs:        200,
				States:      statesOf(repeatSituations),
				Constructed: constructedFrom(repeatSituations),
			},
			Reached: reachedIn(repeatSituations),
			Model:   func(test repeatedTest, _ Trace) Trace { return Trace{{"repeat", expectedRepeat(test)}} },
			Driver: func(_ context.Context, test repeatedTest, observe Observe) error {
				report, err := repeatOf(t, test)
				if err == nil {
					observe("repeat", report)
				}
				return err
			},
			Check: Exact[repeatedTest],
			Calibrations: []Calibration[repeatedTest]{
				says("a difference passes", "only the last value differs", "the same"),
				says("a run that records less passes", "the second run records less", "the same"),
				says("a run that records more passes", "the second run records more", "the same"),
				says("the name does not count", "only the name differs", "the same"),
				says("the type does not count", "only the type differs", "the same"),
				says("minus zero is zero", "only the sign of zero differs", "the same"),
				says("only the text of an error counts", "only the data of an error differs", "the same"),
				says("which error it is counts", "another error has the same data", "different at 0"),
				says("the order of a map counts", "only the order of a map differs", "different at 0"),
				says("the values in a map do not count", "only a value in a map differs", "the same"),
				says("the keys of a map do not count", "only a key in a map differs", "the same"),
				says("the second run may fail", "only the second run fails", "the same"),
				says("a spin does not count", "only the second run spins", "the same"),
				says("the place of a spin does not count", "only the place of the spin differs", "the same"),
				says("nothing after a spin counts", "what comes after the spin differs", "the same"),
				{Name: "the driver runs once", History: Constructed("the runs agree"), Law: "repeat", Fault: misreports(func(report *repeatReport) { report.Driven-- })},
			},
		},
		Property[repeatedSource, Trace]{
			ID: "runner.determinism-units",
			Law: Law{
				Statement: "Every fixed, constructed and sampled generated history has its own determinism unit, which runs it twice. " +
					"The constructed ones are built from the first fixed seed, and three are sampled at that seed.",
				Authority: authority,
				Limits:    "Up to three fixed and three constructed histories, and at least one fixed seed.",
			},
			Owns: []string{"generated.go#property.generatedUnits"},
			Histories: Enumerated[repeatedSource]{
				Cases: everySource(),
			},
			Model: func(source repeatedSource, _ Trace) Trace { return Trace{{"units", expectedUnits(source)}} },
			Driver: func(_ context.Context, source repeatedSource, observe Observe) error {
				report, err := unitsOf(t, source)
				if err == nil {
					observe("units", report)
				}
				return err
			},
			Check: Exact[repeatedSource],
			Calibrations: []Calibration[repeatedSource]{
				{Name: "a history runs once", History: At(0), Law: "units", Fault: alwaysReports[repeatedSource](map[string][]string{
					"determinism: generated 0": {"generated 0"}, "determinism: generated 1": {"generated 1"}, "determinism: generated 2": {"generated 2"},
				})},
				{Name: "only sampled histories have a unit", History: At(5), Law: "units", Fault: alwaysReports[repeatedSource](expectedUnits(repeatedSource{}))},
			},
		},
	)
}

func everySource() (sources []repeatedSource) {
	for fixed := range 4 {
		for built := range 4 {
			sources = append(sources, repeatedSource{fixed, built})
		}
	}
	return sources
}

// says is a runner that ran the history as it should and says this of it.
func says(name, history, what string) Calibration[repeatedTest] {
	return Calibration[repeatedTest]{Name: name, History: Constructed(history), Law: "repeat", Fault: misreports(func(report *repeatReport) { report.Says = what })}
}

// misreports is a runner whose right report is changed.
func misreports(change func(*repeatReport)) Fault[repeatedTest] {
	return Corrupt(func(trace Trace, _ repeatedTest) (Trace, bool) {
		report := trace[0].Value.(repeatReport)
		change(&report)
		trace[0].Value = report
		return trace, true
	})
}

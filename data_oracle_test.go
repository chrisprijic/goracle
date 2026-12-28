// A test records what production did, and compares it with an answer. That works
// only for values that can be copied and compared, which goracle calls data: a
// number, text, a list of them, a struct of them. A func is not data, since no
// one can tell whether two funcs are the same.
//
// Say a driver records two payments.
//
//	observe("paid", Payment{4, "tea"})
//	observe("paid", Payment{6, func() {}})
//
// The test fails at once, and says where the func is:
//
//	observation 1 ("paid").Note: a func is not data
//
// A list of cases with such a value does not load. A value that a generator
// draws may be anything, since goracle only has to print it.
//
// The driver takes a value of a known kind, puts it inside of others, and gives
// it to a pretend property. The model walks the same parts to say what is owed.
// The plain Go version is TestDataInPlainGo.
//
// Limits: how data is written and read back, such as a saved token, belongs to
// the tests of internal/data. Which failure comes first when a test has several
// belongs to runner.verdict.
package goracle

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
	"github.com/chrisprijic/goracle/internal/data"
)

// A dataCase is a pretend property that meets some values in one place.
type dataCase struct {
	Place  string
	Values []pretendValue
	// The model owes the leaf Owed in the observation at Wrong, if there is one.
	Wrong int
	Owed  string
	// Changes is what holds each observed value, and changes after that: a name
	// in changing, or "" when nothing does.
	Changes string
	// Unlabelled is a list of cases that are named after their data.
	Unlabelled bool
}

const (
	inObservations = "observations"
	inCases        = "listed cases"
	inFixed        = "a fixed history"
	inBuilt        = "a built history"
	inDrawn        = "a drawn history"
)

// A dataReport is what goracle says about the values.
type dataReport struct {
	Loads bool
	Why   string // why it refuses a value, or ""
	At    string // which value, and where in it
	// Differs is the first observation that is not the one owed.
	Differs string
	// Prints says that the failure of a drawn history has its text.
	Prints bool
}

const pastTheLimit = "past the encoding limit"

// values are those that the property meets. A history holds only the first.
func (c dataCase) values() []pretendValue {
	if c.Place == inObservations || c.Place == inCases {
		return c.Values
	}
	return c.Values[:1]
}

func expectedData(c dataCase) dataReport {
	report := dataReport{Loads: c.Place == inObservations || c.Place == inDrawn}
	if i := c.refused(); i >= 0 {
		v := c.Values[i]
		report.Why, report.At = badLeaves[v.Leaf].why, v.path()
		if v.Leaf == tooDeepLeaf {
			report.Why, report.At = pastTheLimit, "" // It is about the whole value.
		} else if c.Place == inObservations {
			report.At = changing[c.Changes].at + report.At
		}
		report.At = map[string]string{
			inObservations: fmt.Sprintf("observation %d (%q)", i, checkpointOf(i)),
			inCases:        fmt.Sprintf("pretend: case %d", i),
			inFixed:        `pretend: fixed history 0 ("gift"): history`,
			inBuilt:        `pretend: constructed history "gift", base 0 at seed 0: history`,
			inDrawn:        "pretend: history 0 at seed 7: history",
		}[c.Place] + report.At
		return report
	}
	report.Loads = true
	report.Prints = c.Place == inDrawn
	if c.Place == inObservations && c.Wrong < len(c.Values) && c.Owed != c.Values[c.Wrong].Leaf {
		report.Differs = checkpointOf(c.Wrong)
	}
	return report
}

func checkpointOf(i int) string { return fmt.Sprint("paid ", i) }

// observe records each value, and may change it after that.
func (c dataCase) observe(_ context.Context, _ any, observe Observe) error {
	for i, v := range c.Values {
		value, change := changing[c.Changes].hold(v.make())
		observe(checkpointOf(i), value)
		change()
	}
	return nil
}

func (c dataCase) owed(any, Trace) (owed Trace) {
	for i, v := range c.Values {
		if i == c.Wrong {
			v.Leaf = c.Owed
		}
		value, _ := changing[c.Changes].hold(v.make())
		owed = append(owed, Observation{checkpointOf(i), value})
	}
	return owed
}

func dataReportOf(t *testing.T, c dataCase) (report dataReport, err error) {
	first := c.Values[0]
	drawn := Generated[any]{Runs: 1, FixedSeeds: []uint64{7}, Arbitrary: gen.Custom(
		func(*rand.Rand) any { return 4 },
		func(any) iter.Seq[any] { return func(func(any) bool) {} },
		func(any) bool { return true },
	)}
	p := Property[any, Trace]{
		ID: "pretend", Law: Law{Statement: "s", Authority: "a", Limits: "x"}, Owns: []string{"budget.go"},
		Model:  func(any, Trace) Trace { return nil },
		Driver: func(context.Context, any, Observe) error { return nil },
		Check:  Exact[any],
	}
	switch c.Place {
	case inObservations:
		p.Driver, p.Model = c.observe, c.owed
	case inFixed:
		drawn.Fixed = []FixedHistory[any]{{Name: "gift", History: first.make()}}
	case inBuilt:
		drawn.FixedSeeds = nil
		drawn.Constructed = []ConstructedHistory[any]{{Name: "gift", Build: func(any) any { return first.make() }}}
	case inDrawn:
		drawn.Arbitrary = gen.Map(gen.Constant(0), func(int) any { return first.make() })
		p.Check = func(any, Trace, Trace) *Violation { return &Violation{Checkpoint: "paid", Difference: "refused"} }
	}
	p.Histories = drawn
	if c.Place == inCases {
		list, labels := Enumerated[any]{}, 0
		if !c.Unlabelled {
			p.Label = func(any) string { labels++; return fmt.Sprint("case ", labels) }
		}
		for _, v := range c.Values {
			list.Cases = append(list.Cases, v.make())
		}
		p.Histories = list
	}

	compiled, err := p.compile()
	if err != nil {
		return report, err
	}
	config, err := Config{}.Parse(nil)
	if err != nil {
		return report, err
	}
	col := &collection{t: t, config: config}
	var units []unit
	var failure error
	if c.Place == inCases {
		units, failure = compiled.enumeratedUnits(col)
	} else {
		units, failure = compiled.generatedUnits(col)
	}
	if report.Loads = failure == nil; report.Loads {
		state := &unitState{t: t, out: new(strings.Builder), property: "pretend", name: units[0].raw}
		failure = state.run(func(state *unitState) error { return units[0].run(t, state) })
	}

	var nonData *DataError
	var broken *ViolationError
	switch text := fmt.Sprint(failure); {
	case failure == nil:
	case errors.As(failure, &broken) && c.Place == inDrawn:
		shown := badLeaves[first.Leaf].shown
		report.Prints = broken.History != "" && strings.Contains(broken.History, shown)
	case errors.As(failure, &broken):
		report.Differs = broken.Violation.Checkpoint
	case errors.As(failure, &nonData):
		report.Why, report.At = nonData.Reason, before(text, nonData.Reason)
	case errors.Is(failure, data.ErrLimit):
		report.Why, report.At = pastTheLimit, before(text, data.ErrLimit.Error())
	default:
		return report, failure
	}
	return report, nil
}

// before is what the line of text that gives a reason says before it.
func before(text, reason string) string {
	at, _, _ := strings.Cut(text, ": "+reason)
	return at[strings.LastIndex(at, "\n")+1:]
}

var anyDataCase = gen.Struct(
	gen.Field(func(c *dataCase) *string { return &c.Place }, gen.OneOf(
		gen.Weight(3, gen.Constant(inObservations)), gen.Weight(4, gen.ConstantFrom(inCases, inFixed, inBuilt, inDrawn)),
	)),
	gen.Field(func(c *dataCase) *[]pretendValue { return &c.Values }, gen.Slice(anyValue, 1, 3)),
	gen.Field(func(c *dataCase) *int { return &c.Wrong }, gen.Integer(0, 3)),
	gen.Field(func(c *dataCase) *string { return &c.Owed }, anyGoodLeaf),
	gen.Field(func(c *dataCase) *string { return &c.Changes }, gen.ConstantFrom(slices.Sorted(maps.Keys(changing))...)),
	gen.Field(func(c *dataCase) *bool { return &c.Unlabelled }, gen.Bool()),
)

// refused is the index of the value that goracle refuses, or -1.
func (c dataCase) refused() int {
	return slices.IndexFunc(c.values(), func(v pretendValue) bool {
		return v.Leaf == tooDeepLeaf || badLeaves[v.Leaf].why != "" && c.Place != inDrawn
	})
}

var dataSituations = func() []situation[dataCase] {
	paid := pretendValue{Leaf: "an int"}
	in := func(place, name string, holds func(dataCase, dataReport) bool, values ...pretendValue) situation[dataCase] {
		return situation[dataCase]{
			name:  name,
			holds: func(c dataCase) bool { return c.Place == place && holds(c, expectedData(c)) },
			build: func(c dataCase) dataCase { return dataCase{place, values, 3, "nil", c.Changes, c.Unlabelled} },
		}
	}
	refuses := func(leaf string) func(dataCase, dataReport) bool {
		return func(c dataCase, _ dataReport) bool { i := c.refused(); return i >= 0 && c.Values[i].Leaf == leaf }
	}
	unlabelled := in(inCases, "a case without a label is not data", func(c dataCase, r dataReport) bool {
		return c.Unlabelled && !r.Loads && r.Why != pastTheLimit
	}, pretendValue{Leaf: "a func"})
	named := unlabelled.build
	unlabelled.build = func(c dataCase) dataCase { c = named(c); c.Unlabelled = true; return c }
	all := []situation[dataCase]{
		in(inObservations, "a driver observes a value past the encoding limit", refuses(tooDeepLeaf), paid, pretendValue{Leaf: tooDeepLeaf}),
		in(inObservations, "two observations are not data", func(c dataCase, _ dataReport) bool {
			return c.refused() == 0 && c.Values[0].Leaf == "a func" && c.Values[len(c.Values)-1].Leaf == "a channel"
		}, pretendValue{Leaf: "a func"}, pretendValue{Leaf: "a channel"}),
		in(inObservations, "a func inside of other values", func(c dataCase, _ dataReport) bool {
			return c.refused() == 0 && c.Values[0].Leaf == "a func" && len(c.Values[0].In) == 3
		}, pretendValue{[]string{"a map", "a pointer", "a slice"}, "a func"}),
		in(inObservations, "a driver observes fields of a hidden type", func(c dataCase, r dataReport) bool {
			return r == dataReport{Loads: true} && c.Values[0].Leaf == "fields of a hidden type"
		}, pretendValue{Leaf: "fields of a hidden type"}),
		in(inCases, "a second case is not data", func(c dataCase, r dataReport) bool {
			return c.refused() == 1 && r.Why != pastTheLimit
		}, paid, pretendValue{Leaf: "a func"}, pretendValue{Leaf: "a channel"}),
		unlabelled,
		in(inCases, "a case is past the encoding limit", refuses(tooDeepLeaf), pretendValue{Leaf: tooDeepLeaf}),
		in(inCases, "every case is data", func(_ dataCase, r dataReport) bool { return r.Loads }, paid, pretendValue{Leaf: "NaN"}),
		in(inFixed, "a fixed history is not data", func(_ dataCase, r dataReport) bool { return !r.Loads && r.Why != pastTheLimit }, pretendValue{Leaf: "a func"}),
		in(inBuilt, "a built history is not data", func(_ dataCase, r dataReport) bool { return !r.Loads && r.Why != pastTheLimit }, pretendValue{Leaf: "a func"}),
		in(inDrawn, "a drawn history is not data", func(c dataCase, _ dataReport) bool { return badLeaves[c.Values[0].Leaf].why != "" }, pretendValue{Leaf: "a func"}),
		in(inDrawn, "a drawn history is past the encoding limit", refuses(tooDeepLeaf), pretendValue{Leaf: tooDeepLeaf}),
	}
	for _, leaf := range slices.Sorted(maps.Keys(badLeaves)) {
		all = append(all, in(inObservations, "a driver observes "+leaf, refuses(leaf), paid, pretendValue{Leaf: leaf}))
	}
	for _, held := range slices.Sorted(maps.Keys(changing))[1:] {
		changes := in(inObservations, held+" changes after it is observed", func(c dataCase, r dataReport) bool {
			return c.Changes == held && r == dataReport{Loads: true}
		}, paid)
		build := changes.build
		changes.build = func(c dataCase) dataCase { c = build(c); c.Changes = held; return c }
		all = append(all, changes)
	}
	// Each pair looks alike in some way, and is not the same data.
	for _, pair := range [][2]string{{"0", "negative zero"}, {"an int", "an int64"}, {"NaN", "text"}, {"a nil slice", "an empty slice"}, {"an error", "an error of another type"}} {
		all = append(all, situation[dataCase]{
			name: pair[0] + " is not " + pair[1],
			holds: func(c dataCase) bool {
				return expectedData(c).Differs != "" && c.Values[c.Wrong].Leaf == pair[0] && c.Owed == pair[1]
			},
			build: func(c dataCase) dataCase {
				return dataCase{inObservations, []pretendValue{{c.Values[0].In, pair[0]}}, 0, pair[1], c.Changes, c.Unlabelled}
			},
		})
	}
	return all
}()

func TestData(t *testing.T) {
	Run(t, Property[dataCase, Trace]{
		ID: "runner.data",
		Law: Law{
			Statement: "Observations and listed cases are data: booleans, integers, floats with -0, NaN and the infinities, strings, and nil; slices, arrays, maps, structs, pointers and errors of these, except for the few that docs/data.md names. " +
				"A driver that observes anything else fails its history at once, with a DataError that names the observation, the path in it and why that part is not data. The first one decides, and no method of a value is called. " +
				"A listed case, a fixed history or a built one like that does not load, and the failure names its path in the same way. " +
				"A drawn history may be anything, and a failure still prints it. " +
				"A value past the encoding limit fails as that limit, wherever it is. " +
				"What counts is the value as it was when the driver observed it, and two values are equal only when they are the same data.",
			Authority: "docs/reference.md#what-gets-judged",
			Limits:    "Up to three values, each in up to three others, with one part at most that is not data, or a list of them. A built history is the same at each base. Shared values are ten levels deep. How data is encoded and decoded belongs to internal/data.",
		},
		Owns: []string{"window.go#window.observe", "window.go#dataError", "campaign.go#sampleOf", "generated.go#property.takeBack", "enumerated.go#property.enumeratedUnits", "verdict.go#equal", "judge.go#sample.text"},
		Histories: Generated[dataCase]{
			Arbitrary:   anyDataCase,
			FixedSeeds:  []uint64{1},
			Runs:        200,
			States:      statesOf(dataSituations),
			Constructed: constructedFrom(dataSituations),
		},
		Reached: reachedIn(dataSituations),
		Model:   func(c dataCase, _ Trace) Trace { return Trace{{"data", expectedData(c)}} },
		Driver: func(_ context.Context, c dataCase, observe Observe) error {
			report, err := dataReportOf(t, c)
			if err == nil {
				observe("data", report)
			}
			return err
		},
		Check: Exact[dataCase],
		Calibrations: []Calibration[dataCase]{
			dataWrong("a func is data", "a driver observes a func", func(r *dataReport) { *r = dataReport{Loads: true} }),
			dataWrong("the path is lost", "a func inside of other values", func(r *dataReport) { r.At, _, _ = strings.Cut(r.At, ")") }),
			dataWrong("the last observation decides", "two observations are not data", func(r *dataReport) {
				r.Why, r.At = "a channel is not data", `observation 1 ("paid 1")`
			}),
			dataWrong("the limit is taken for something that is not data", "a driver observes a value past the encoding limit", func(r *dataReport) { r.Why = "too deep is not data" }),
			dataWrong("a case that is not data loads", "a second case is not data", func(r *dataReport) { *r = dataReport{Loads: true} }),
			dataWrong("a drawn history must be data", "a drawn history is not data", func(r *dataReport) {
				*r = dataReport{Loads: true, Why: "a func is not data", At: "pretend: history 0 at seed 7: history"}
			}),
			dataWrong("a drawn history is not printed", "a drawn history is not data", func(r *dataReport) { r.Prints = false }),
			dataWrong("a later change counts", "a field changes after it is observed", func(r *dataReport) { r.Differs = checkpointOf(0) }),
			dataWrong("-0 equals 0", "0 is not negative zero", func(r *dataReport) { r.Differs = "" }),
			dataWrong("a nil slice equals an empty one", "a nil slice is not an empty slice", func(r *dataReport) { r.Differs = "" }),
		},
	})
}

// dataWrong is a runner that reports something else.
func dataWrong(name, history string, change func(*dataReport)) Calibration[dataCase] {
	return Calibration[dataCase]{
		Name: name, History: Constructed(history), Law: "data",
		Fault: Corrupt(func(trace Trace, _ dataCase) (Trace, bool) {
			report := trace[0].Value.(dataReport)
			change(&report)
			trace[0].Value = report
			return trace, true
		}),
	}
}

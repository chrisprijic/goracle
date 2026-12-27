// A property with a mistake in it must not run, since it would check less than
// its author thinks. It says one mistake at a time, always in the same order.
//
// Say a budget of $10 has a state "used up", and an example that spends it all.
//
//	Run(t, budget)          // has the units "random seed: spend it all", "random seed: generated", ...
//	Run(t, budgetTypo)      // the example enters "usd up" → names undeclared states usd up
//	Run(t, budgetUnbuilt)   // no example enters "used up" → no constructed history enters used up
//	Run(t, budgetBroken)    // Owns is empty, Ratio is 0.5, and a typo → Owns must be a non-empty list
//
// The driver declares the property to the real runner, and the model reads the
// declaration in the order that the law gives. TestRegistrationInPlainGo
// compares the two without the runner's help.
//
// Limits: what a calibration may ask for belongs to TestCalibrationChoice,
// and the names of cases without a label to TestRegistrationNames.
package goracle

import (
	"context"
	"fmt"
	"iter"
	"math"
	"math/rand/v2"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// A pretendDeclaration is a property as its author wrote it.
type pretendDeclaration struct {
	Unregistered, Taken bool // its ID
	Owns                string
	Ratio               float64
	Probes              string // "none", "both", "only Predict" or "only the probe"
	Required            []string
	Calibrations        int
	// Listed says that the source lists its cases, by these labels. The case
	// at NotData, if there is one, holds a func.
	Listed  bool
	Cases   []string
	NotData int
	// The rest is a generated source.
	Bases, DrawnBases int
	FixedSeeds        []uint64
	Built             []pretendBuilt
	Fixed             []pretendFixed
}

type pretendBuilt struct {
	Name       string
	Enters     []string
	DrawnBases int // 0 leaves it out
	Foreign    bool
}

// A pretendFixed is foreign when the arbitrary cannot take it back.
type pretendFixed struct {
	Name    string
	Foreign bool
}

// A registrationReport is the units of a property that loads, or its mistake
// and the names that the failure gives.
type registrationReport struct {
	Units   []string
	Mistake string
	Names   string
}

func expectedRegistration(d pretendDeclaration) registrationReport {
	switch {
	case d.Unregistered:
		return registrationReport{Mistake: "an unknown ID"}
	case d.Taken:
		return registrationReport{Mistake: "a taken ID"}
	case d.Owns != "a file":
		return registrationReport{Mistake: "it owns nothing"}
	case d.Ratio != 0 && !(1 <= d.Ratio && d.Ratio <= math.MaxFloat64):
		return registrationReport{Mistake: "a bad work ratio"}
	case d.Listed:
		return d.expectedOfList()
	}
	return d.expectedOfGenerated()
}

func (d pretendDeclaration) expectedOfList() (report registrationReport) {
	switch {
	case d.Probes == "both" || d.Probes == "only Predict":
		return registrationReport{Mistake: "Predict on a list"}
	case 0 <= d.NotData && d.NotData < len(d.Cases):
		return registrationReport{Mistake: "a case that is not data", Names: fmt.Sprint(d.NotData)}
	}
	for _, label := range d.Cases {
		if label == "reach" || label == "determinism" {
			return registrationReport{Mistake: "a label that names another unit", Names: label}
		}
	}
	report.Units = slices.Clone(d.Cases)
	if len(d.Required) > 0 {
		report.Units = append(report.Units, "reach")
	}
	for i := range d.Calibrations {
		report.Units = append(report.Units, fmt.Sprint("calibration: planted ", i))
	}
	report.Units = append(report.Units, "determinism")
	return report
}

func (d pretendDeclaration) expectedOfGenerated() (report registrationReport) {
	switch {
	case d.Probes == "only Predict" || d.Probes == "only the probe":
		return registrationReport{Mistake: "half of a probe"}
	case d.Bases < 0:
		return registrationReport{Mistake: "negative Bases"}
	case d.DrawnBases < 0:
		return registrationReport{Mistake: "negative DrawnBases"}
	}
	var entered, built, fixed []string
	for _, b := range d.Built {
		if b.DrawnBases < 0 {
			return registrationReport{Mistake: "a built history's negative DrawnBases", Names: b.Name}
		}
		entered = append(entered, b.Enters...)
		built = append(built, b.Name)
	}
	for _, f := range d.Fixed {
		fixed = append(fixed, f.Name)
	}
	if unbuilt := without(d.Required, entered); len(unbuilt) > 0 {
		return registrationReport{Mistake: "a state that nobody builds", Names: strings.Join(unbuilt, ", ")}
	}
	for _, b := range d.Built {
		if undeclared := without(b.Enters, d.Required); len(undeclared) > 0 {
			return registrationReport{Mistake: "an undeclared state", Names: b.Name + ", " + strings.Join(undeclared, ", ")}
		}
	}
	if slices.Contains(built, "generated") {
		return registrationReport{Mistake: "a built history named generated"}
	}
	if name, ok := repeated(built); ok {
		return registrationReport{Mistake: "two built histories of one name", Names: name}
	}
	if name, ok := repeated(fixed); ok {
		return registrationReport{Mistake: "two fixed histories of one name", Names: name}
	}
	for i, f := range d.Fixed {
		if f.Foreign {
			return registrationReport{Mistake: "a foreign fixed history", Names: fmt.Sprintf("%d, %s", i, f.Name)}
		}
	}
	for _, b := range d.Built {
		if b.Foreign {
			return registrationReport{Mistake: "a foreign built history", Names: b.Name}
		}
	}

	var campaigns []string
	for _, seed := range d.FixedSeeds {
		campaigns = append(campaigns, fmt.Sprint("fixed seed ", seed))
	}
	for _, campaign := range append(campaigns, "random seed") {
		for _, name := range append(built, "generated") {
			report.Units = append(report.Units, campaign+": "+name)
		}
	}
	for _, name := range fixed {
		report.Units = append(report.Units, "fixed history: "+name)
	}
	for i := range d.Calibrations {
		report.Units = append(report.Units, fmt.Sprint("calibration: planted ", i))
	}
	if d.Probes == "both" {
		report.Units = append(report.Units,
			`calibration: probe prices#from cache forced entered (state "from cache")`,
			`calibration: probe prices#from cache forced not entered (state "from cache")`)
	}
	for _, name := range fixed {
		report.Units = append(report.Units, "determinism: fixed history: "+name)
	}
	for _, name := range built {
		report.Units = append(report.Units, "determinism: constructed history: "+name)
	}
	report.Units = append(report.Units, "determinism: generated 0", "determinism: generated 1", "determinism: generated 2")
	return report
}

func without(names, others []string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool { return slices.Contains(others, name) })
}

// repeated is the first name that an earlier one has too.
func repeated(names []string) (string, bool) {
	for i, name := range names {
		if slices.Contains(names[:i], name) {
			return name, true
		}
	}
	return "", false
}

// A mistake is one thing that an author can get wrong.
type mistake struct {
	name string
	// says finds the mistake in a failure, and the names that it gives.
	says *regexp.Regexp
	make func(*pretendDeclaration)
}

// mistakes are in the order that the law gives. Those of a list make the
// source one.
var mistakes = []mistake{
	{"an unknown ID", regexp.MustCompile(`(?m)^unknown oracle property: pretend$`), func(d *pretendDeclaration) { d.Unregistered = true }},
	{"a taken ID", regexp.MustCompile(`(?m)^pretend: "pretend" already runs as the subtest`), func(d *pretendDeclaration) { d.Taken = true }},
	{"it owns nothing", regexp.MustCompile(`(?m)^pretend: Owns must`), func(d *pretendDeclaration) { d.Owns = "nothing" }},
	{"a bad work ratio", regexp.MustCompile(`(?m)^pretend: Work\.Ratio must`), func(d *pretendDeclaration) { d.Ratio = 0.5 }},
	{"Predict on a list", regexp.MustCompile(`(?m)^pretend: Predict needs probe-bound states, which only a generated source`), func(d *pretendDeclaration) { d.Listed, d.Probes = true, "only Predict" }},
	{"a case that is not data", regexp.MustCompile(`(?m)^pretend: case (\d+)\S*: .* is not data`), func(d *pretendDeclaration) { d.Listed, d.NotData = true, 1 }},
	{"a label that names another unit", regexp.MustCompile(`(?m)^pretend: label "(.*?)" names a framework unit`), func(d *pretendDeclaration) { d.Listed, d.Cases[0] = true, "reach" }},
	{"half of a probe", regexp.MustCompile(`(?m)^pretend: a probe-bound state needs Predict`), func(d *pretendDeclaration) { d.Probes = "only the probe" }},
	{"negative Bases", regexp.MustCompile(`(?m)^pretend: Bases must`), func(d *pretendDeclaration) { d.Bases = -1 }},
	{"negative DrawnBases", regexp.MustCompile(`(?m)^pretend: DrawnBases must`), func(d *pretendDeclaration) { d.DrawnBases = -1 }},
	{"a built history's negative DrawnBases", regexp.MustCompile(`(?m)^pretend: constructed history "(.*?)": DrawnBases must`), func(d *pretendDeclaration) { d.Built[1].DrawnBases = -1 }},
	{"a state that nobody builds", regexp.MustCompile(`(?m)^pretend: no constructed history enters (.+)\. A required`), func(d *pretendDeclaration) { d.Built[0].Enters = nil }},
	{"an undeclared state", regexp.MustCompile(`(?m)^pretend: constructed history "(.*?)" names undeclared states (.+)\.$`), func(d *pretendDeclaration) { d.Built[1].Enters = append(d.Built[1].Enters, "usd up") }},
	{"a built history named generated", regexp.MustCompile(`(?m)^pretend: constructed history "generated" has the name of`), func(d *pretendDeclaration) { d.Built[0].Name = "generated" }},
	{"two built histories of one name", regexp.MustCompile(`(?m)^pretend: two constructed histories are named "(.*?)"`), func(d *pretendDeclaration) { d.Built = append(d.Built, d.Built[1]) }},
	{"two fixed histories of one name", regexp.MustCompile(`(?m)^pretend: two fixed histories are named "(.*?)"`), func(d *pretendDeclaration) { d.Fixed[1].Name = d.Fixed[0].Name }},
	{"a foreign fixed history", regexp.MustCompile(`(?m)^pretend: fixed history (\d+) \("(.*?)"\): the arbitrary cannot take it back`), func(d *pretendDeclaration) { d.Fixed[1].Foreign = true }},
	{"a foreign built history", regexp.MustCompile(`(?m)^pretend: constructed history "(.*?)", base 0 at seed \d+: the arbitrary cannot take it back`), func(d *pretendDeclaration) { d.Built[1].Foreign = true }},
}

// corrected has no mistakes. It keeps d's fixed seeds and calibrations.
func (d pretendDeclaration) corrected() pretendDeclaration {
	return pretendDeclaration{
		Owns: "a file", Probes: "none", Required: []string{"refunded", "used up"}, Calibrations: d.Calibrations,
		Cases: []string{"tea", "milk"}, NotData: -1,
		FixedSeeds: d.FixedSeeds,
		Built:      []pretendBuilt{{Name: "refund", Enters: []string{"refunded"}}, {Name: "spend it all", Enters: []string{"used up"}}},
		Fixed:      []pretendFixed{{Name: "4 then 6"}, {Name: "nothing"}},
	}
}

func registrationOf(t *testing.T, d pretendDeclaration) (report registrationReport, err error) {
	r := &pretendRun{tests: [][]event{nil}}
	foreign := pretendHistory{Test: -1}
	var source Histories[pretendHistory]
	if d.Listed {
		var list Enumerated[pretendHistory]
		if len(d.Required) > 0 { // An empty list would declare that there are no states.
			list.States = d.Required
		}
		for i := range d.Cases {
			h := pretendHistory{Test: i}
			if i == d.NotData {
				h.Value = func() {}
			}
			list.Cases = append(list.Cases, h)
		}
		source = list
	} else {
		generated := Generated[pretendHistory]{
			Arbitrary: gen.Custom(
				func(*rand.Rand) pretendHistory { return r.history(0) },
				func(pretendHistory) iter.Seq[pretendHistory] { return func(func(pretendHistory) bool) {} },
				func(h pretendHistory) bool { return h.Test != foreign.Test },
			),
			Runs: 1, Bases: d.Bases, DrawnBases: d.DrawnBases, FixedSeeds: d.FixedSeeds, Measured: []State{{Name: "counted"}},
		}
		for _, state := range d.Required {
			generated.States = append(generated.States, State{Name: state})
		}
		if d.Probes == "both" || d.Probes == "only the probe" {
			generated.Measured = append(generated.Measured, State{Name: tiedStates[0].name, Probe: tiedStates[0].probe})
		}
		for _, b := range d.Built {
			built := ConstructedHistory[pretendHistory]{Name: b.Name, Enters: b.Enters, Build: func(base pretendHistory) pretendHistory {
				if b.Foreign {
					return foreign
				}
				return base
			}}
			if b.DrawnBases != 0 {
				built.DrawnBases = &b.DrawnBases
			}
			generated.Constructed = append(generated.Constructed, built)
		}
		for _, f := range d.Fixed {
			fixed := FixedHistory[pretendHistory]{Name: f.Name, History: r.history(0)}
			if f.Foreign {
				fixed.History = foreign
			}
			generated.Fixed = append(generated.Fixed, fixed)
		}
		source = generated
	}

	p := r.declare(source)
	p.Work.Ratio = d.Ratio
	p.Label = func(h pretendHistory) string { return d.Cases[h.Test] }
	p.Owns = map[string][]string{"a file": {"budget.go"}, "an empty list": {}}[d.Owns]
	if d.Probes == "both" || d.Probes == "only Predict" {
		p.Predict = func(pretendHistory) map[string]bool { return nil }
	}
	for i := range d.Calibrations {
		p.Calibrations = append(p.Calibrations, Calibration[pretendHistory]{Name: fmt.Sprint("planted ", i), Law: "payment law", Fault: Mutant(p.Driver)})
	}
	registry := []string{"another", "pretend"}
	if d.Unregistered {
		registry = registry[:1]
	}
	taken := make(map[string]string)
	if d.Taken {
		taken["pretend"] = "pretend"
	}
	units, problem, err := collected(t, p, registry, taken)
	if problem != nil {
		return mistakeIn(problem), err
	}
	return registrationReport{Units: units}, err
}

// collected are the names of the units that p has under a registry, in a test
// that has taken some IDs, or the problem that p has.
func collected[H any](t *testing.T, p Property[H, Trace], registry []string, taken map[string]string) (units []string, problem, err error) {
	config, err := Config{Registry: registry}.Parse(nil)
	if err != nil {
		return nil, nil, err
	}
	warnedSearch.Store(p.ID, true) // Its calibrations search for a history on purpose.
	reg, problem := p.collect(&collection{t: t, config: config, ids: taken}, reflect.TypeFor[Property[H, Trace]]())
	if problem != nil {
		return nil, problem, nil
	}
	for _, u := range reg.units {
		units = append(units, u.raw)
	}
	return units, nil, nil
}

// mistakeIn reads the one mistake that the failure gives, or the whole text
// when it gives none or several.
func mistakeIn(problem error) registrationReport {
	var found []registrationReport
	for _, m := range mistakes {
		for _, match := range m.says.FindAllStringSubmatch(problem.Error(), -1) {
			found = append(found, registrationReport{Mistake: m.name, Names: strings.Join(match[1:], ", ")})
		}
	}
	if len(found) != 1 {
		return registrationReport{Mistake: problem.Error()}
	}
	return found[0]
}

// declarationSituations are each mistake together with every later one, and a
// source of each kind without a mistake.
func declarationSituations() (all []situation[pretendDeclaration]) {
	for i, m := range mistakes {
		all = append(all, situation[pretendDeclaration]{
			name:  m.name,
			holds: func(d pretendDeclaration) bool { return expectedRegistration(d).Mistake == m.name },
			build: func(d pretendDeclaration) pretendDeclaration {
				d = d.corrected()
				for _, later := range slices.Backward(mistakes[i:]) {
					later.make(&d)
				}
				return d
			},
		})
	}
	for _, listed := range []bool{false, true} {
		all = append(all, situation[pretendDeclaration]{
			name: map[bool]string{false: "a generated source loads", true: "a list loads"}[listed],
			holds: func(d pretendDeclaration) bool {
				return d.Listed == listed && d.Calibrations > 0 && len(d.Cases) > 1 && expectedRegistration(d).Mistake == ""
			},
			build: func(d pretendDeclaration) pretendDeclaration {
				d = d.corrected()
				d.Listed, d.Calibrations = listed, max(d.Calibrations, 1)
				return d
			},
		})
	}
	return all
}

// mostly draws from good far more often than one of the bad values, so that a
// drawn declaration has a few mistakes at most.
func mostly[T any](good gen.Arbitrary[T], bad ...T) gen.Arbitrary[T] {
	return gen.OneOf(append(slices.Repeat([]gen.Arbitrary[T]{good}, 20), gen.ConstantFrom(bad...))...)
}

func anyDeclaration() gen.Arbitrary[pretendDeclaration] {
	states := []string{"refunded", "used up"}
	return gen.Struct(
		gen.Field(func(d *pretendDeclaration) *bool { return &d.Unregistered }, mostly(gen.Constant(false), true)),
		gen.Field(func(d *pretendDeclaration) *bool { return &d.Taken }, mostly(gen.Constant(false), true)),
		gen.Field(func(d *pretendDeclaration) *string { return &d.Owns }, mostly(gen.Constant("a file"), "an empty list", "nothing")),
		gen.Field(func(d *pretendDeclaration) *float64 { return &d.Ratio }, mostly(gen.ConstantFrom(0, 1, 1.5, math.MaxFloat64), -1, 0.5, 0.99, math.Inf(1), math.Inf(-1), math.NaN())),
		gen.Field(func(d *pretendDeclaration) *string { return &d.Probes }, mostly(gen.ConstantFrom("none", "none", "none", "both"), "only Predict", "only the probe")),
		gen.Field(func(d *pretendDeclaration) *[]string { return &d.Required }, gen.Subset(states, 0, 2)),
		gen.Field(func(d *pretendDeclaration) *int { return &d.Calibrations }, gen.Integer(0, 3)),
		gen.Field(func(d *pretendDeclaration) *bool { return &d.Listed }, gen.Bool()),
		gen.Field(func(d *pretendDeclaration) *[]string { return &d.Cases }, gen.UniqueSlice(mostly(gen.ConstantFrom("", "tea", "milk", "generated", "calibration: tea"), "reach", "determinism"), itself[string], 0, 3)),
		gen.Field(func(d *pretendDeclaration) *int { return &d.NotData }, mostly(gen.Constant(-1), 0, 1, 2)),
		gen.Field(func(d *pretendDeclaration) *int { return &d.Bases }, mostly(gen.ConstantFrom(0, 1, 5), -1)),
		gen.Field(func(d *pretendDeclaration) *int { return &d.DrawnBases }, mostly(gen.ConstantFrom(0, 1, 5), -1)),
		gen.Field(func(d *pretendDeclaration) *[]uint64 { return &d.FixedSeeds }, gen.UniqueSlice(gen.ConstantFrom[uint64](0, 1, 7, math.MaxUint64), itself[uint64], 0, 3)),
		gen.Field(func(d *pretendDeclaration) *[]pretendBuilt { return &d.Built }, gen.Slice(gen.Struct(
			gen.Field(func(b *pretendBuilt) *string { return &b.Name }, mostly(gen.ConstantFrom("refund", "spend it all", "nothing", "generated 0", ""), "generated")),
			gen.Field(func(b *pretendBuilt) *[]string { return &b.Enters }, mostly(gen.Subset(states, 0, 2), []string{"counted"}, []string{"used up", "usd up"})),
			gen.Field(func(b *pretendBuilt) *int { return &b.DrawnBases }, mostly(gen.ConstantFrom(0, 2), -1)),
			gen.Field(func(b *pretendBuilt) *bool { return &b.Foreign }, mostly(gen.Constant(false), true)),
		), 0, 3)),
		gen.Field(func(d *pretendDeclaration) *[]pretendFixed { return &d.Fixed }, gen.Slice(gen.Struct(
			gen.Field(func(f *pretendFixed) *string { return &f.Name }, gen.ConstantFrom("4 then 6", "nothing", "refund", "generated")),
			gen.Field(func(f *pretendFixed) *bool { return &f.Foreign }, mostly(gen.Constant(false), true)),
		), 0, 3)),
	)
}

func TestRegistration(t *testing.T) {
	const authority = "docs/reference.md#histories-and-reach"
	situations := declarationSituations()
	Run(t,
		Property[pretendDeclaration, Trace]{
			ID: "runner.registration",
			Law: Law{
				Statement: "A property that loads has exactly these units, in this order. " +
					"For each fixed seed and then for the random seed: one for each constructed history, and one for the generated ones. " +
					"Then one for each fixed history, one for each calibration, and a determinism unit for each fixed history, each constructed one and three generated ones. " +
					"A list has a unit for each case, one for reach when it requires a state, one for each calibration, and one determinism unit. " +
					"A property with a mistake has no units, and its failure says the first mistake alone, in this order: " +
					"an ID that is not registered, an ID that its test has already, no Owns, a work ratio that is not finite or is less than 1, " +
					"Predict on a list, a case that is not data, a label that names a unit of the runner, " +
					"Predict without a state with a probe or such a state without Predict, negative Bases, negative DrawnBases, " +
					"a required state that no constructed history enters, a constructed history that enters an undeclared state, " +
					"a constructed history named generated, two constructed histories of one name, two fixed histories of one name, " +
					"and a fixed or constructed history that the arbitrary cannot take back.",
				Authority: authority,
				Limits:    "Up to three of each kind of history, seed and calibration, and two required states.",
			},
			Owns: []string{
				"register.go#ResolvedProperty.collect", "register.go#collection.declare", "generated.go#property.generatedUnits",
				"generated.go#twice", "enumerated.go#property.enumeratedUnits",
			},
			Histories: Generated[pretendDeclaration]{
				Arbitrary:   anyDeclaration(),
				FixedSeeds:  []uint64{1},
				Runs:        300,
				States:      statesOf(situations),
				Constructed: constructedFrom(situations),
			},
			Reached: reachedIn(situations),
			Model: func(d pretendDeclaration, _ Trace) Trace {
				return Trace{{"registration", expectedRegistration(d)}}
			},
			Driver: func(_ context.Context, d pretendDeclaration, observe Observe) error {
				report, err := registrationOf(t, d)
				if err == nil {
					observe("registration", report)
				}
				return err
			},
			Check: Exact[pretendDeclaration],
			Calibrations: []Calibration[pretendDeclaration]{
				hides("an unknown ID", "a taken ID"),
				hides("it owns nothing", "a bad work ratio"),
				hides("Predict on a list", "a case that is not data"),
				hides("negative DrawnBases", "a built history's negative DrawnBases"),
				hides("a state that nobody builds", "an undeclared state"),
				hides("two built histories of one name", "two fixed histories of one name"),
				hides("two fixed histories of one name", "a foreign fixed history"),
				loadsWith("the last unit is missing", "a generated source loads", func(units []string) []string { return units[:len(units)-1] }),
				loadsWith("the units are in another order", "a generated source loads", func(units []string) []string { return append(units[1:], units[0]) }),
				loadsWith("a list has another unit", "a list loads", func(units []string) []string { return append(units, "determinism: generated 0") }),
			},
		},
	)
}

// hides is a runner that says the later of two mistakes.
func hides(first, later string) Calibration[pretendDeclaration] {
	return Calibration[pretendDeclaration]{
		Name: first + " is hidden", History: Constructed(first), Law: "registration",
		Fault: alwaysReports[pretendDeclaration](registrationReport{Mistake: later}),
	}
}

// loadsWith is a runner that gives a property without a mistake other units.
func loadsWith(name, history string, change func([]string) []string) Calibration[pretendDeclaration] {
	return Calibration[pretendDeclaration]{
		Name: name, History: Constructed(history), Law: "registration",
		Fault: Corrupt(func(trace Trace, _ pretendDeclaration) (Trace, bool) {
			report := trace[0].Value.(registrationReport)
			report.Units = change(report.Units)
			trace[0].Value = report
			return trace, true
		}),
	}
}

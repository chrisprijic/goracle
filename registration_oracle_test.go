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
// Limits: what a calibration may ask for belongs to TestCalibrationChoice, the
// names of cases without a label to TestRegistrationNames, other names that go
// test shows alike to TestRegistrationInGo, and an ID that an earlier Run of
// the same test has to TestChildFixtures.
package goracle

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"testing"
)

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
	case d.TakenBy != "":
		return registrationReport{Mistake: "a taken ID", Names: d.TakenBy}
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
	if len(d.Required) > 0 || d.Counted {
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
		if b.DrawnBases != nil && *b.DrawnBases < 0 {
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
	// A source that declares no states at all lets a history enter any.
	for _, b := range d.Built {
		if undeclared := without(b.Enters, d.Required); len(undeclared) > 0 && (len(d.Required) > 0 || d.Counted || d.Probes == "both") {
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

// mistakes are in the order that the law gives. Those that only a list can
// have make the source a list.
var mistakes = []mistake{
	{"an unknown ID", regexp.MustCompile(`unknown oracle property: `), func(d *pretendDeclaration) { d.Unregistered = true }},
	{"a taken ID", regexp.MustCompile(`"(.*?)" already runs as the subtest`), func(d *pretendDeclaration) { d.TakenBy = "pretend_tea" }},
	{"it owns nothing", regexp.MustCompile(`Owns must`), func(d *pretendDeclaration) { d.Owns = "nothing" }},
	{"a bad work ratio", regexp.MustCompile(`Work\.Ratio must`), func(d *pretendDeclaration) { d.Ratio = 0.5 }},
	{"Predict on a list", regexp.MustCompile(`Predict needs probe-bound states, which only a generated source`), func(d *pretendDeclaration) { d.Listed, d.Probes = true, "only Predict" }},
	{"a case that is not data", regexp.MustCompile(`case (\d+)\S*: .* is not data`), func(d *pretendDeclaration) { d.Listed, d.NotData = true, 1 }},
	{"a label that names another unit", regexp.MustCompile(`label "(.*?)" names a framework unit`), func(d *pretendDeclaration) { d.Listed, d.Cases[0] = true, "reach" }},
	{"half of a probe", regexp.MustCompile(`a probe-bound state needs Predict`), func(d *pretendDeclaration) { d.Probes = "only the probe" }},
	{"negative Bases", regexp.MustCompile(`\bBases must`), func(d *pretendDeclaration) { d.Bases = -1 }},
	{"negative DrawnBases", regexp.MustCompile(`pretend tea: DrawnBases must`), func(d *pretendDeclaration) { d.DrawnBases = -1 }},
	{"a built history's negative DrawnBases", regexp.MustCompile(`constructed history "(.*?)": DrawnBases must`), func(d *pretendDeclaration) {
		for i := range d.spoiledBuilt() {
			d.spoiledBuilt()[i].DrawnBases = new(-1)
		}
	}},
	{"a state that nobody builds", regexp.MustCompile(`no constructed history enters (.+)\. A required`), func(d *pretendDeclaration) { d.Built[0].Enters = nil }},
	{"an undeclared state", regexp.MustCompile(`constructed history "(.*?)" names undeclared states (.+?)\.$`), func(d *pretendDeclaration) {
		for i, b := range d.spoiledBuilt() {
			d.spoiledBuilt()[i].Enters = append(b.Enters, "usd up")
		}
	}},
	{"a built history named generated", regexp.MustCompile(`constructed history "generated" has the name of`), func(d *pretendDeclaration) { d.Built[0].Name = "generated" }},
	{"two built histories of one name", regexp.MustCompile(`two constructed histories are named "(.*?)"`), func(d *pretendDeclaration) { d.Built = append(d.Built, d.Built[1]) }},
	{"two fixed histories of one name", regexp.MustCompile(`two fixed histories are named "(.*?)"`), func(d *pretendDeclaration) { d.Fixed[1].Name = d.Fixed[0].Name }},
	{"a foreign fixed history", regexp.MustCompile(`fixed history (\d+) \("(.*?)"\): the arbitrary cannot take it back`), func(d *pretendDeclaration) {
		for i := range d.spoiledFixed() {
			d.spoiledFixed()[i].Foreign = true
		}
	}},
	{"a foreign built history", regexp.MustCompile(`constructed history "(.*?)", base 0 at seed \d+: the arbitrary cannot take it back`), func(d *pretendDeclaration) {
		for i := range d.spoiledBuilt() {
			d.spoiledBuilt()[i].Foreign = true
		}
	}},
}

// spoiledBuilt and spoiledFixed are the histories that get a mistake: only the
// second one, or both when d has an even number of fixed seeds.
func (d *pretendDeclaration) spoiledBuilt() []pretendBuilt { return d.Built[len(d.FixedSeeds)%2:] }
func (d *pretendDeclaration) spoiledFixed() []pretendFixed { return d.Fixed[len(d.FixedSeeds)%2:] }

// corrected has no mistakes. It keeps d's fixed seeds, calibrations and
// counted state.
func (d pretendDeclaration) corrected() pretendDeclaration {
	return pretendDeclaration{
		Owns: "a file", Probes: "none", Required: []string{"refunded", "used up"}, Counted: d.Counted, Calibrations: d.Calibrations,
		Cases: []string{"tea", "milk"}, NotData: -1,
		FixedSeeds: d.FixedSeeds,
		Built:      []pretendBuilt{{Name: "refund", Enters: []string{"refunded"}}, {Name: "spend it all", Enters: []string{"used up"}}},
		Fixed:      []pretendFixed{{Name: "4 then 6"}, {Name: "nothing"}},
	}
}

// mistakeIn reads the one mistake that the failure gives, or the whole text
// when it gives none or several, or does not start with the property's ID.
func mistakeIn(problem error) registrationReport {
	var found []registrationReport
	for _, m := range mistakes {
		for _, match := range m.says.FindAllStringSubmatch(problem.Error(), -1) {
			found = append(found, registrationReport{Mistake: m.name, Names: strings.Join(match[1:], ", ")})
		}
	}
	aboutIt := strings.HasPrefix(problem.Error(), "pretend tea: ") || problem.Error() == "unknown oracle property: pretend tea"
	if len(found) != 1 || !aboutIt {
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
				listed := d.Listed
				d = d.corrected()
				for _, later := range slices.Backward(mistakes[i:]) {
					later.make(&d)
				}
				// A mistake that either kind of source can have, in either.
				other := d
				if other.Listed = listed; expectedRegistration(other).Mistake == m.name {
					return other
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
					"A list has a unit for each case, one for reach when it declares a state, required or measured, one for each calibration, and one determinism unit. " +
					"A property with a mistake has no units, and its failure says the first mistake alone, in this order: " +
					"an ID that is not registered, an ID that its test has already, no Owns, a work ratio that is not finite or is less than 1, " +
					"Predict on a list, a case that is not data, a label that names a unit of the runner, " +
					"Predict without a state with a probe or such a state without Predict, negative Bases, negative DrawnBases, " +
					"a required state that no constructed history enters, a constructed history that enters an undeclared state, " +
					"a constructed history named generated, two constructed histories of one name, two fixed histories of one name, " +
					"a fixed or constructed history that the arbitrary cannot take back, and, last, two units that go test would show under one name.",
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

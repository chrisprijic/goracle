// A list of cases needs no names, since the runner names each case by its
// data. A rerun picks a case by that name, so two cases must not share one.
//
// go test shows every space in a name as an underscore, so two different cases
// may still end up with one name. Say a shop sells these teas.
//
//	Run(t, teas)   // "green" and "black" → units "green" and "black"
//	Run(t, teas)   // "green tea" and "green_tea" → Give the property a Label that names them apart
//	Run(t, teas)   // "green" and "green" → Remove one of them
//
// The driver declares such a list to the real runner, and the model knows how
// go test shows each case. TestRegistrationInPlainGo compares the two without
// the runner's help.
//
// Limits: TestChildFixtures runs such names through go test itself.
package goracle

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

var manyTeas = strings.Repeat("tea", 1000)

// wordsShown are cases of a list without a label, and how go test shows the
// name of each.
var wordsShown = map[string]string{
	"green tea": "green_tea", "green_tea": "green_tea", "green\u00a0tea": "green_tea", "green\ttea": `green\ttea`, "green/tea": "green/tea", "green%2Ftea": "green%2Ftea",
	"tea": "tea", "tea#01": "tea#01", "Tea": "Tea", "": "", "%empty": "%empty", "reach": "reach",
	manyTeas: "1,000 teas", manyTeas + "!": "1,000 teas!",
}

// A nameReport is how many names the cases have, or what must change.
type nameReport struct {
	Names int
	Fix   string
}

func expectedNames(cases []string) nameReport {
	for i, word := range cases {
		for _, earlier := range cases[:i] {
			switch {
			case word == earlier:
				return nameReport{Fix: "Remove one of them"}
			case wordsShown[word] == wordsShown[earlier]:
				return nameReport{Fix: "Give the property a Label that names them apart"}
			}
		}
	}
	return nameReport{Names: len(cases)}
}

func namesOf(t *testing.T, cases []string) (nameReport, error) {
	units, problem, err := collected(t, Property[string, Trace]{
		ID: "pretend", Owns: []string{"budget.go"}, Histories: Enumerated[string]{Cases: cases},
		Model: func(string, Trace) Trace { return nil }, Driver: func(context.Context, string, Observe) error { return nil }, Check: Exact[string],
	}, nil, map[string]string{})
	if err != nil {
		return nameReport{}, err
	}
	if problem != nil {
		_, fix, _ := strings.Cut(problem.Error(), " both run as the subtest ")
		_, fix, _ = strings.Cut(fix, ". ")
		return nameReport{Fix: cmp.Or(fix, problem.Error())}, nil
	}
	names := make(map[string]bool)
	for _, name := range units[:len(units)-1] { // The last one is the determinism unit.
		names[final(name)] = true
	}
	return nameReport{Names: len(names)}, nil
}

func TestRegistrationNames(t *testing.T) {
	Run(t,
		Property[[]string, Trace]{
			ID: "runner.registration-names",
			Law: Law{
				Statement: "Different cases of a list without a Label have different test names. " +
					"go test shows every space in a name as an underscore. When that gives two cases one name, the property does not load, and its failure asks for a Label. " +
					"The same case twice does not load either.",
				Authority: "docs/reference.md#histories-and-reach",
				Limits:    "Up to three cases, all text.",
			},
			Owns: []string{"register.go#distinct", "names.go#final"},
			Histories: Generated[[]string]{
				Arbitrary:  gen.Slice(gen.ConstantFrom(slices.Sorted(maps.Keys(wordsShown))...), 0, 3),
				FixedSeeds: []uint64{1},
				Runs:       100,
				Fixed: []FixedHistory[[]string]{
					{Name: "two teas", History: []string{"green tea", "green_tea"}},
					{Name: "one tea twice", History: []string{"tea", "tea"}},
					{Name: "two long names", History: []string{manyTeas, manyTeas + "!"}},
					{Name: "three teas", History: []string{"green tea", "green/tea", "tea"}},
				},
			},
			Model: func(cases []string, _ Trace) Trace { return Trace{{"names", expectedNames(cases)}} },
			Driver: func(_ context.Context, cases []string, observe Observe) error {
				report, err := namesOf(t, cases)
				if err == nil {
					observe("names", report)
				}
				return err
			},
			Check: Exact[[]string],
			Calibrations: []Calibration[[]string]{
				{Name: "two cases share a name", History: Fixed("two teas"), Law: "names", Fault: alwaysReports[[]string](nameReport{Names: 1})},
				{Name: "a name that nobody gave must change", History: Fixed("two teas"), Law: "names", Fault: alwaysReports[[]string](nameReport{Fix: "Rename one of them"})},
				{Name: "the same case runs twice", History: Fixed("one tea twice"), Law: "names", Fault: alwaysReports[[]string](nameReport{Names: 1})},
				{Name: "a case is lost", History: Fixed("three teas"), Law: "names", Fault: alwaysReports[[]string](nameReport{Names: 2})},
			},
		},
	)
}

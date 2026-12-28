package goracle

import (
	"maps"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// TestRegistrationInPlainGo checks what TestRegistration and
// TestRegistrationNames do, but compares in plain Go: each three mistakes
// together, each number of units, many drawn declarations, and each three cases.
func TestRegistrationInPlainGo(t *testing.T) {
	compare := func(d pretendDeclaration) {
		t.Helper()
		if got, err := registrationOf(t, d); err != nil || !reflect.DeepEqual(got, expectedRegistration(d)) {
			t.Fatalf("%+v: got %+v (%v), want %+v", d, got, err, expectedRegistration(d))
		}
	}
	for i := range mistakes {
		for j := range mistakes[:i+1] {
			for k := range mistakes[:j+1] {
				for _, seeds := range [][]uint64{{7}, {7, 1}} {
					d := pretendDeclaration{FixedSeeds: seeds, Calibrations: 1}.corrected()
					for _, at := range slices.Compact([]int{i, j, k}) {
						mistakes[at].make(&d)
					}
					compare(d)
				}
			}
		}
	}
	for seeds := range 4 {
		for calibrations := range 3 {
			for built := range 3 {
				for fixed := range 3 {
					d := pretendDeclaration{FixedSeeds: []uint64{7, 1, math.MaxUint64}[:seeds], Calibrations: calibrations}.corrected()
					d.Built, d.Fixed, d.Required = d.Built[:built], d.Fixed[:fixed], d.Required[:built]
					compare(d)
					d.Probes, d.Counted = "both", true
					compare(d)
					d.Probes, d.Listed = "none", true
					compare(d)
				}
			}
		}
	}
	draws, arbitrary := rand.New(rand.NewPCG(1, 2)), anyDeclaration()
	for i := range 3000 {
		compare(arbitrary.Draw(draws, i).Value())
	}

	for cases := range listsOf(3, slices.Collect(maps.Keys(wordsShown))) {
		if got, err := namesOf(t, cases); err != nil || got != expectedNames(cases) {
			t.Fatalf("%.20q: got %+v (%v), want %+v", cases, got, err, expectedNames(cases))
		}
	}
}

// TestRegistrationInGo checks what upstream leaves to TypeScript, or what Go's
// subtest names need.
func TestRegistrationInGo(t *testing.T) {
	source := func(change func(*Generated[int])) Histories[int] {
		g := Generated[int]{Arbitrary: gen.Integer(0, 9), Runs: 1}
		change(&g)
		return g
	}
	build := func(base int) int { return base }
	planted := Calibration[int]{Name: "planted", Law: "law", Fault: alwaysReports[int](1)}
	for _, c := range []struct {
		change func(*Property[int, Trace])
		want   string
	}{
		{func(p *Property[int, Trace]) { p.ID = " " }, `goracle: a property has the blank ID " ", which no replay can select. Give it an ID`},
		{func(p *Property[int, Trace]) { p.Histories = nil }, "p: unknown history source <nil>"},
		{func(p *Property[int, Trace]) { p.Model = nil }, "p: Model is required"},
		{func(p *Property[int, Trace]) { p.Driver = nil }, "p: Driver is required"},
		{func(p *Property[int, Trace]) { p.Check = nil }, "p: Check is required"},
		{func(p *Property[int, Trace]) { p.Calibrations = []Calibration[int]{{Name: "planted"}} }, `p: calibration "planted" has no Fault`},
		{func(p *Property[int, Trace]) { p.Histories = Generated[int]{Runs: 1} }, "p: Generated.Arbitrary is the zero Arbitrary"},
		{func(p *Property[int, Trace]) {
			p.Histories = source(func(g *Generated[int]) { g.Constructed = []ConstructedHistory[int]{{Name: "tea"}} })
		}, `p: constructed history "tea" has no Build`},
		{func(p *Property[int, Trace]) { p.Histories = source(func(g *Generated[int]) { g.Runs = 0 }) }, "p: Runs must be at least 1"},
		{func(p *Property[int, Trace]) {
			p.Histories = source(func(g *Generated[int]) {
				g.DrawnBases, g.Constructed = math.MaxInt, []ConstructedHistory[int]{{Name: "tea", Build: build}}
			})
		}, `p: constructed history "tea": its bases and drawn bases do not fit in an int`},
		{func(p *Property[int, Trace]) {
			p.Histories = source(func(g *Generated[int]) { g.Fixed = []FixedHistory[int]{{Name: "green tea"}, {Name: "green_tea"}} })
		}, `p: units "fixed history: green tea" and "fixed history: green_tea" both run as the subtest fixed_history:_green_tea. Rename one of them`},
		{func(p *Property[int, Trace]) {
			p.Histories = source(func(g *Generated[int]) { g.FixedSeeds = []uint64{7, 1, 7} })
		}, "p: FixedSeeds lists 7 twice. Remove one of them"},
		{func(p *Property[int, Trace]) { p.Calibrations = []Calibration[int]{planted, planted} },
			`p: units "calibration: planted" and "calibration: planted" both run as the subtest calibration:_planted. Rename one of them`},
		{func(p *Property[int, Trace]) {
			p.Histories, p.Label = Enumerated[int]{Cases: []int{1, 2}}, func(int) string { return "tea" }
		}, `p: units "tea" and "tea" both run as the subtest tea. Rename one of them`},
		{func(p *Property[int, Trace]) { p.Histories = Enumerated[int]{Cases: []int{1, 1}} }, `p: units "1" and "1" both run as the subtest 1. Remove one of them`},
	} {
		p := base()
		p.Owns = []string{"budget.go"}
		c.change(&p)
		if _, problem, err := collected(t, p, nil, ""); err != nil || problem == nil || !strings.HasPrefix(problem.Error(), c.want) {
			t.Errorf("got %v (%v), want %s", problem, err, c.want)
		}
	}
}

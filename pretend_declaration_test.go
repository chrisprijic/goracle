package goracle

import (
	"fmt"
	"iter"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// A pretendDeclaration is a property as its author wrote it.
type pretendDeclaration struct {
	Unregistered bool
	TakenBy      string // the ID of an earlier property of the test, or ""
	Owns         string
	Ratio        float64
	Probes       string // "none", "both", "only Predict" or "only the probe"
	Required     []string
	Counted      bool // It also declares the state "counted", which is only measured.
	Calibrations int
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
	DrawnBases *int
	Foreign    bool
}

// A pretendFixed is foreign when the arbitrary cannot take it back.
type pretendFixed struct {
	Name    string
	Foreign bool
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
		if d.Counted {
			list.Measured = []string{"counted"}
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
			Runs: 1, Bases: d.Bases, DrawnBases: d.DrawnBases, FixedSeeds: d.FixedSeeds,
		}
		if d.Counted {
			generated.Measured = []State{{Name: "counted"}}
		}
		for _, state := range d.Required {
			generated.States = append(generated.States, State{Name: state})
		}
		if d.Probes == "both" || d.Probes == "only the probe" {
			generated.Measured = append(generated.Measured, State{Name: tiedStates[0].name, Probe: tiedStates[0].probe})
		}
		for _, b := range d.Built {
			generated.Constructed = append(generated.Constructed, ConstructedHistory[pretendHistory]{
				Name: b.Name, Enters: b.Enters, DrawnBases: b.DrawnBases,
				Build: func(base pretendHistory) pretendHistory {
					if b.Foreign {
						return foreign
					}
					return base
				},
			})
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
	p.ID = "pretend tea"
	registry := []string{p.ID, "pretend_tea"}
	if d.Unregistered {
		registry = registry[1:]
	}
	units, problem, err := collected(t, p, registry, d.TakenBy)
	if problem != nil {
		return mistakeIn(problem), err
	}
	return registrationReport{Units: units}, err
}

// collected are the names of the units that p has under a registry, or the
// problem that p has. Unless earlier is "", the same Run has a property like p
// with that ID before it.
func collected[H any](t *testing.T, p Property[H, Trace], registry []string, earlier string) (units []string, problem, err error) {
	config, err := Config{Registry: registry}.Parse(nil)
	if err != nil {
		return nil, nil, err
	}
	warnedSearch.Store(p.ID, true) // Its calibrations search for a history on purpose.
	col, as := &collection{t: t, config: config, ids: make(map[string]string)}, reflect.TypeFor[Property[H, Trace]]()
	if earlier != "" {
		warnedSearch.Store(earlier, true)
		first := p
		first.ID = earlier
		_, _ = first.collect(col, as) // It may have the same mistakes as p.
	}
	reg, problem := p.collect(col, as)
	if problem != nil {
		return nil, problem, nil
	}
	for _, u := range reg.units {
		units = append(units, u.raw)
	}
	return units, nil, nil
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
		gen.Field(func(d *pretendDeclaration) *string { return &d.TakenBy }, mostly(gen.Constant(""), "pretend tea", "pretend_tea")),
		gen.Field(func(d *pretendDeclaration) *string { return &d.Owns }, mostly(gen.Constant("a file"), "an empty list", "nothing")),
		gen.Field(func(d *pretendDeclaration) *float64 { return &d.Ratio }, mostly(gen.ConstantFrom(0, 1, 1.5, math.MaxFloat64), -1, 0.5, 0.99, math.Inf(1), math.Inf(-1), math.NaN())),
		gen.Field(func(d *pretendDeclaration) *string { return &d.Probes }, mostly(gen.ConstantFrom("none", "none", "none", "both"), "only Predict", "only the probe")),
		gen.Field(func(d *pretendDeclaration) *[]string { return &d.Required }, gen.OneOf(gen.Constant(states), gen.Subset(states, 0, 1))),
		gen.Field(func(d *pretendDeclaration) *bool { return &d.Counted }, gen.Bool()),
		gen.Field(func(d *pretendDeclaration) *int { return &d.Calibrations }, gen.Integer(0, 3)),
		gen.Field(func(d *pretendDeclaration) *bool { return &d.Listed }, gen.Bool()),
		gen.Field(func(d *pretendDeclaration) *[]string { return &d.Cases }, gen.UniqueSlice(mostly(gen.ConstantFrom("", "tea", "milk", "generated", "calibration: tea"), "reach", "determinism"), itself[string], 0, 3)),
		gen.Field(func(d *pretendDeclaration) *int { return &d.NotData }, mostly(gen.Constant(-1), 0, 1, 2)),
		gen.Field(func(d *pretendDeclaration) *int { return &d.Bases }, mostly(gen.ConstantFrom(0, 1, 5), -1)),
		gen.Field(func(d *pretendDeclaration) *int { return &d.DrawnBases }, mostly(gen.ConstantFrom(0, 1, 5), -1)),
		gen.Field(func(d *pretendDeclaration) *[]uint64 { return &d.FixedSeeds }, gen.UniqueSlice(gen.ConstantFrom[uint64](0, 1, 7, math.MaxUint64), itself[uint64], 0, 3)),
		gen.Field(func(d *pretendDeclaration) *[]pretendBuilt { return &d.Built }, gen.Slice(gen.Struct(
			gen.Field(func(b *pretendBuilt) *string { return &b.Name }, mostly(gen.ConstantFrom("refund", "spend it all", "nothing", "generated 0", ""), "generated")),
			gen.Field(func(b *pretendBuilt) *[]string { return &b.Enters }, mostly(gen.OneOf(gen.Constant(states), gen.Subset(states, 0, 1)), []string{"counted"}, []string{"refunded", "usd up"}, []string{"used up", "usd up"})),
			gen.Field(func(b *pretendBuilt) **int { return &b.DrawnBases }, mostly(gen.ConstantFrom(nil, new(0), new(2)), new(-1))),
			gen.Field(func(b *pretendBuilt) *bool { return &b.Foreign }, mostly(gen.Constant(false), true)),
		), 0, 3)),
		gen.Field(func(d *pretendDeclaration) *[]pretendFixed { return &d.Fixed }, gen.Slice(gen.Struct(
			gen.Field(func(f *pretendFixed) *string { return &f.Name }, gen.ConstantFrom("4 then 6", "nothing", "refund", "generated")),
			gen.Field(func(f *pretendFixed) *bool { return &f.Foreign }, mostly(gen.Constant(false), true)),
		), 0, 3)),
	)
}

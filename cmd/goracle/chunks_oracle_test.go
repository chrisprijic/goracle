// This oracle owns the order in which a mutant's runs run the units that
// reached it, chunks.go#baseline.chunks. One test process runs each chunk,
// in order, and the runs stop at the first chunk that kills the mutant.
//
//	// A, B named histories, G a generated unit, D a determinism unit, all fast:
//	b.chunks(row, []string{"A", "B", "G", "D"}) // → [[A B] [G] [D]]
//	// An if-false mutant at a site where B changed a value in either pass:
//	b.chunks(row, []string{"A", "B", "G", "D"}) // → [[B] [A] [G] [D]]
//	// A calibration C judges the oracle, not the code:
//	b.chunks(row, []string{"A", "C"}) // → [[A]]
//	// An authored mutant, or a site that startup reached:
//	b.chunks(row, reached) // → nil: one whole run
//
// Why does B go first? Forcing a condition changes nothing in a unit where
// the condition already took that outcome, and such a unit can run the line
// and pass. A unit where either baseline pass saw the forced condition change
// is the one likeliest to kill, so it runs before the others of its kind, in
// a chunk of its own: within one process Go runs units in their file order,
// which would undo the preference. A nondeterministic unit's record of what
// changed cannot be trusted, so it gets no early turn. The fast units run
// first, by coarse step so that noise in a time orders nothing, and a chunk
// grows until its steps reach those of every chunk before it, so the number
// of processes grows with the logarithm of the time.
//
// The law: for every mutant and baseline, the chunks hold each unit that
// reached the mutant, but its calibrations, exactly once. Named histories
// come first, then generated units, then determinism units; within each
// kind, for if-true and if-false, the units that are not nondeterministic
// and that either pass saw this mutant change come first, in chunks apart
// from the rest. Each group runs by coarse step, ties in run order; a chunk
// closes once its steps reach the larger of one second and the steps of
// every chunk before it, or its group ends. An authored mutant and a site
// that startup reached get one whole run.
//
// The model reads each unit's kind, reach, time and changes from the
// history and finds each chunk's end with prefix sums. The driver renders
// the history as the two instrumented passes that a baseline compares,
// builds the baseline with compareRuns and calls the real planner, then
// names each planned unit by its place in the history. The check compares
// the plan with the model's.
//
// Limits: one test file's units, up to 24, with times from a fixed set of
// edges. What the chunks find when they run, the shared state between
// them, and the store have their own tests.
package main

import (
	"context"
	"fmt"
	"math/bits"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/route"
)

// A chunkHistory is one mutant and the baseline units that the planner
// reads.
type chunkHistory struct {
	Operator string // if-true, if-false, binary-swap, delete-call or authored
	Startup  bool   // the package's startup reached the mutant's site
	Units    []chunkUnit
}

// A chunkUnit is one unit of the baseline, in the order the first pass ran
// it.
type chunkUnit struct {
	Kind     string // named, generated, determinism or calibration
	Spelling int    // which of its kind's raw names it has
	Ms       int    // its time in the first pass
	Reaches  bool   // it reached the mutant's site
	// First and Second are what each pass saw the unit change: this
	// mutant's site, only another site, or none.
	First, Second string
	Stability     string // stable, nondeterministic or failing
	Rank          int    // sorts its test's name apart from the run order
}

// chunkPlan is a plan by the places of its units in the history.
type chunkPlan struct {
	Whole  bool `json:",omitempty"`
	Chunks [][]int
}

// chunkSite is the mutant's site.
const chunkSite = "p.go:3:9"

// chunkSpellings are the raw names a unit of each kind can have, with the
// route it runs on. Some only look like another kind.
var chunkSpellings = map[string][]struct {
	raw string
	on  route.Route
}{
	"named": {{"zero", route.Case}, {"fixed history: slide", route.FixedHistory}, {"fixed seed 7: overflow", route.FixedSeed},
		{"random seed: overflow", route.RandomSeed}, {"determinism2", route.Case}, {"fixed seed 7: generated twice", route.FixedSeed}},
	"generated":   {{"fixed seed 1: generated", route.FixedSeed}, {"fixed seed 20261226: generated", route.FixedSeed}, {"random seed: generated", route.RandomSeed}},
	"determinism": {{"determinism", route.Calibration}, {"determinism: fixed history: slide", route.Calibration}, {"determinism: generated 2", route.Calibration}},
	"calibration": {{"calibration: keep oldest", route.Calibration}, {"reach", route.Calibration}, {"calibration: determinism: twice", route.Calibration}},
}

func (u chunkUnit) spelling() (string, route.Route) {
	all := chunkSpellings[u.Kind]
	s := all[u.Spelling%len(all)]
	return s.raw, s.on
}

// coarseMs is a time's step in ms: 0 under 100 ms, and otherwise 100 ms times
// the largest power of two whose multiple the time reaches.
func coarseMs(ms int) int {
	if ms < 100 {
		return 0
	}
	return 100 << (bits.Len(uint(ms/100)) - 1)
}

func (h chunkHistory) whole() bool { return h.Operator == "authored" || h.Startup }

// early reports whether u runs before the other units of its kind.
func (h chunkHistory) early(u chunkUnit) bool {
	forced := h.Operator == "if-true" || h.Operator == "if-false"
	return forced && u.Stability != "nondeterministic" && (u.First == "this" || u.Second == "this")
}

func expectChunks(h chunkHistory, _ goracle.Trace) goracle.Trace {
	if h.whole() {
		return goracle.Trace{{Checkpoint: "chunks", Value: chunkPlan{Whole: true}}}
	}
	chunks, before := [][]int{}, 0
	for _, kind := range []string{"named", "generated", "determinism"} {
		for _, first := range []bool{true, false} {
			var group []int
			for i, u := range h.Units {
				if u.Reaches && u.Kind == kind && h.early(u) == first {
					group = append(group, i)
				}
			}
			slices.SortStableFunc(group, func(x, y int) int { return coarseMs(h.Units[x].Ms) - coarseMs(h.Units[y].Ms) })
			// sums[i] is the steps of group[:i+1]; a chunk from start ends at
			// the first prefix whose steps since start reach the threshold.
			sums := make([]int, len(group))
			for i, unit := range group {
				sums[i] = coarseMs(h.Units[unit].Ms)
				if i > 0 {
					sums[i] += sums[i-1]
				}
			}
			for start := 0; start < len(group); {
				earlier := 0
				if start > 0 {
					earlier = sums[start-1]
				}
				end := len(group)
				if at := slices.IndexFunc(sums[start:], func(sum int) bool { return sum-earlier >= max(1000, before) }); at >= 0 {
					end = start + at + 1
				}
				chunks = append(chunks, slices.Sorted(slices.Values(group[start:end])))
				before += sums[end-1] - earlier
				start = end
			}
		}
	}
	return goracle.Trace{{Checkpoint: "chunks", Value: chunkPlan{Chunks: chunks}}}
}

// driveChunks renders h as the two instrumented passes. Each unit's test
// name sorts by its rank, not by its place in the run.
func driveChunks(_ context.Context, h chunkHistory, observe goracle.Observe) error {
	changes := map[string]map[string]bool{"this": {chunkSite: true, "p.go:9:9": true}, "other": {"p.go:9:9": true}}
	first := execution{Records: records{}, Times: map[string]time.Duration{}, Startup: map[string]bool{chunkSite: h.Startup}}
	second := execution{Records: records{}}
	place := map[string]int{}
	var reached []string
	for i, u := range h.Units {
		raw, on := u.spelling()
		test := fmt.Sprintf("Test%d_%d/p/%s", u.Rank, i, strings.ReplaceAll(raw, " ", "_"))
		place[test] = i
		recA := evidence.Record{Key: evidence.Key{File: "p_test.go", Test: test, Unit: raw}, Seq: uint64(i + 1), Route: on, Digest: "a", Hits: map[string]bool{chunkSite: u.Reaches}, Infected: changes[u.First]}
		recB := recA
		recB.Infected = changes[u.Second]
		switch u.Stability {
		case "nondeterministic":
			recB.Digest = "b"
		case "failing":
			recA.Kind, recB.Kind = "violation", "violation"
		}
		first.Records[test], second.Records[test] = recA, recB
		first.Times[test] = time.Duration(u.Ms) * time.Millisecond
		if u.Reaches {
			reached = append(reached, test)
		}
	}
	slices.Sort(reached)
	planned := compareRuns(first, second).chunks(result{mutation: mutation{ID: chunkSite, Operator: h.Operator}}, reached)
	plan := chunkPlan{Whole: true}
	if planned != nil {
		plan = chunkPlan{Chunks: make([][]int, len(planned))}
	}
	for i, chunk := range planned {
		for _, test := range chunk {
			plan.Chunks[i] = append(plan.Chunks[i], place[test])
		}
	}
	observe("chunks", plan)
	return nil
}

func chunkUnits(units ...chunkUnit) chunkHistory {
	return chunkHistory{Operator: "if-false", Units: units}
}

// witnessUnit is a fast, stable named unit that reached the site and
// changed nothing, but for the changes given.
func witnessUnit(changes ...func(*chunkUnit)) chunkUnit {
	u := chunkUnit{Kind: "named", Reaches: true, First: "none", Second: "none", Stability: "stable"}
	for _, change := range changes {
		change(&u)
	}
	return u
}

var (
	changesHere       = func(u *chunkUnit) { u.First = "this" }
	changesHereSecond = func(u *chunkUnit) { u.Second = "this" }
	ofKind            = func(k string) func(*chunkUnit) { return func(u *chunkUnit) { u.Kind = k } }
	taking            = func(ms int) func(*chunkUnit) { return func(u *chunkUnit) { u.Ms = ms } }
	spelled           = func(i int) func(*chunkUnit) { return func(u *chunkUnit) { u.Spelling = i } }
)

// chunkWitnesses are the histories that enter each state, by its name.
var chunkWitnesses = []struct {
	state   string
	history chunkHistory
}{
	{"a later changed unit gets its own chunk", chunkUnits(witnessUnit(), witnessUnit(changesHere))},
	{"only the second pass saw the change", chunkUnits(witnessUnit(), witnessUnit(changesHereSecond))},
	{"another site's change gives no early turn", chunkUnits(witnessUnit(func(u *chunkUnit) { u.First = "other" }), witnessUnit())},
	{"a nondeterministic changed unit waits", chunkUnits(witnessUnit(changesHere, func(u *chunkUnit) { u.Stability = "nondeterministic" }), witnessUnit(changesHereSecond))},
	{"a failing changed unit still goes first", chunkUnits(witnessUnit(), witnessUnit(changesHere, func(u *chunkUnit) { u.Stability = "failing" }))},
	{"no unit goes early", chunkUnits(witnessUnit(), witnessUnit(func(u *chunkUnit) { u.Second = "other" }))},
	{"every unit goes early", chunkUnits(witnessUnit(changesHere), witnessUnit(changesHereSecond))},
	{"named units precede an early generated unit", chunkUnits(witnessUnit(ofKind("generated"), changesHere), witnessUnit())},
	{"determinism comes last and calibrations stay out", chunkUnits(witnessUnit(ofKind("determinism"), changesHere), witnessUnit(ofKind("calibration"), changesHere), witnessUnit(ofKind("generated")), witnessUnit())},
	{"an enumerated determinism unit comes last", chunkUnits(witnessUnit(), witnessUnit(ofKind("determinism"), changesHere), witnessUnit(changesHere))},
	{"steps tie in run order", chunkUnits(witnessUnit(taking(99), changesHere), witnessUnit(taking(1), changesHere), witnessUnit(taking(100)))},
	{"thresholds carry across groups", chunkUnits(witnessUnit(taking(2500), changesHere), witnessUnit(taking(1000)), witnessUnit(taking(1000)), witnessUnit(taking(1000)), witnessUnit(ofKind("generated"), taking(2500), changesHere))},
	{"a changed unit that did not reach never runs", chunkUnits(witnessUnit(changesHere, func(u *chunkUnit) { u.Reaches = false }), witnessUnit())},
	{"startup reach runs the mutant whole", chunkHistory{Operator: "if-false", Startup: true, Units: []chunkUnit{witnessUnit(), witnessUnit(changesHere)}}},
	{"an authored mutant runs whole", chunkHistory{Operator: "authored", Units: []chunkUnit{witnessUnit(), witnessUnit(changesHere)}}},
	{"an unforced mutant keeps the plain order", chunkHistory{Operator: "binary-swap", Units: []chunkUnit{witnessUnit(), witnessUnit(changesHere)}}},
	{"if-true reads the same changes", chunkHistory{Operator: "if-true", Units: []chunkUnit{witnessUnit(), witnessUnit(changesHereSecond)}}},
	{"no unit reached", chunkUnits(witnessUnit(func(u *chunkUnit) { u.Reaches = false }))},
	{"only calibrations reached", chunkUnits(witnessUnit(ofKind("calibration"), changesHere), witnessUnit(ofKind("calibration"), spelled(2)))},
	{"a name like another kind's keeps its own", chunkUnits(witnessUnit(spelled(4)), witnessUnit(spelled(5)), witnessUnit(ofKind("generated")), witnessUnit(ofKind("calibration"), spelled(2)))},
}

// reachedChunks names the states h entered, each read from the history.
func reachedChunks(h chunkHistory, _, _ goracle.Trace) []string {
	if h.Operator == "authored" {
		return []string{"an authored mutant runs whole"}
	}
	if h.Startup {
		return []string{"startup reach runs the mutant whole"}
	}
	var reaching, judged []chunkUnit
	for _, u := range h.Units {
		if u.Reaches {
			reaching = append(reaching, u)
			if u.Kind != "calibration" {
				judged = append(judged, u)
			}
		}
	}
	this := func(u chunkUnit) bool { return u.First == "this" || u.Second == "this" }
	of := func(kind string, early bool) func(chunkUnit) bool {
		return func(u chunkUnit) bool { return u.Kind == kind && h.early(u) == early }
	}
	earlySteps := 0
	for _, u := range judged {
		if of("named", true)(u) {
			earlySteps += coarseMs(u.Ms)
		}
	}
	tie := false
	for i, x := range judged {
		for _, y := range judged[i+1:] {
			tie = tie || x.Kind == y.Kind && h.early(x) == h.early(y) && x.Ms > y.Ms && coarseMs(x.Ms) == coarseMs(y.Ms)
		}
	}
	lateNamed := slices.IndexFunc(judged, of("named", false))
	forced := h.Operator == "if-true" || h.Operator == "if-false"
	var states []string
	for state, entered := range map[string]bool{
		"a later changed unit gets its own chunk":          lateNamed >= 0 && slices.ContainsFunc(judged[lateNamed:], of("named", true)),
		"only the second pass saw the change":              slices.ContainsFunc(judged, func(u chunkUnit) bool { return h.early(u) && u.First != "this" }),
		"another site's change gives no early turn":        slices.ContainsFunc(judged, func(u chunkUnit) bool { return !this(u) && (u.First == "other" || u.Second == "other") }),
		"a nondeterministic changed unit waits":            forced && slices.ContainsFunc(judged, func(u chunkUnit) bool { return this(u) && u.Stability == "nondeterministic" }),
		"a failing changed unit still goes first":          slices.ContainsFunc(judged, func(u chunkUnit) bool { return h.early(u) && u.Stability == "failing" }),
		"no unit goes early":                               forced && len(judged) > 0 && !slices.ContainsFunc(judged, h.early),
		"every unit goes early":                            len(judged) > 0 && !slices.ContainsFunc(judged, func(u chunkUnit) bool { return !h.early(u) }),
		"named units precede an early generated unit":      lateNamed >= 0 && slices.ContainsFunc(judged, of("generated", true)),
		"determinism comes last and calibrations stay out": len(judged) < len(reaching) && slices.ContainsFunc(judged, func(u chunkUnit) bool { return u.Kind == "determinism" }) && slices.ContainsFunc(judged, func(u chunkUnit) bool { return u.Kind != "determinism" }),
		"an enumerated determinism unit comes last":        slices.ContainsFunc(judged, func(u chunkUnit) bool { raw, _ := u.spelling(); return raw == "determinism" }) && slices.ContainsFunc(judged, func(u chunkUnit) bool { return u.Kind == "named" }),
		"steps tie in run order":                           tie,
		"thresholds carry across groups":                   earlySteps >= 1000 && lateNamed >= 0,
		"a changed unit that did not reach never runs":     slices.ContainsFunc(h.Units, func(u chunkUnit) bool { return !u.Reaches && this(u) }),
		"an unforced mutant keeps the plain order":         !forced && slices.ContainsFunc(judged, this),
		"if-true reads the same changes":                   h.Operator == "if-true" && slices.ContainsFunc(judged, h.early),
		"no unit reached":                                  len(reaching) == 0,
		"only calibrations reached":                        len(reaching) > 0 && len(judged) == 0,
		"a name like another kind's keeps its own": slices.ContainsFunc(reaching, func(u chunkUnit) bool {
			raw, _ := u.spelling()
			return u.Kind == "named" && (strings.Contains(raw, "generated") || strings.HasPrefix(raw, "determinism")) || u.Kind == "calibration" && strings.Contains(raw, "determinism")
		}),
	} {
		if entered {
			states = append(states, state)
		}
	}
	slices.Sort(states)
	return states
}

var chunkUnitArbitrary = gen.Struct(
	gen.Field(func(u *chunkUnit) *string { return &u.Kind }, gen.ConstantFrom("named", "generated", "determinism", "calibration")),
	gen.Field(func(u *chunkUnit) *int { return &u.Spelling }, gen.Integer(0, 5)),
	gen.Field(func(u *chunkUnit) *int { return &u.Ms }, gen.ConstantFrom(0, 1, 99, 100, 199, 200, 400, 800, 1000, 2500)),
	gen.Field(func(u *chunkUnit) *bool { return &u.Reaches }, gen.Bool()),
	gen.Field(func(u *chunkUnit) *string { return &u.First }, gen.ConstantFrom("this", "other", "none")),
	gen.Field(func(u *chunkUnit) *string { return &u.Second }, gen.ConstantFrom("this", "other", "none")),
	gen.Field(func(u *chunkUnit) *string { return &u.Stability }, gen.ConstantFrom("stable", "nondeterministic", "failing")),
	gen.Field(func(u *chunkUnit) *int { return &u.Rank }, gen.Integer(0, 9)),
)

func chunkConstructions() (states []goracle.State, built []goracle.ConstructedHistory[chunkHistory]) {
	for _, w := range chunkWitnesses {
		states = append(states, goracle.State{Name: w.state})
		built = append(built, goracle.ConstructedHistory[chunkHistory]{Name: w.state, Enters: []string{w.state}, Build: func(chunkHistory) chunkHistory { return w.history }})
	}
	return states, built
}

// wrongChunks replaces the plan of a history with plan.
func wrongChunks(plan chunkPlan) goracle.Fault[chunkHistory] {
	return goracle.Corrupt(func(tr goracle.Trace, _ chunkHistory) (goracle.Trace, bool) {
		tr[0].Value = plan
		return tr, true
	})
}

var chunkStates, chunkBuilt = chunkConstructions()

var chunkOrder = goracle.Property[chunkHistory, goracle.Trace]{
	ID: "chunk-order",
	Law: goracle.Law{
		Statement: "For every mutant and baseline, the chunks hold each unit that reached the mutant, but its calibrations, exactly once: named, then generated, then determinism units; within each kind, for if-true and if-false, the units that are not nondeterministic and that either pass saw this mutant change come first in chunks of their own; each group runs by coarse step, ties in run order, and a chunk closes once its steps reach the larger of one second and the steps of every chunk before it. An authored mutant and a site that startup reached get one whole run.",
		Authority: "docs/gaps.md, How a result is decided: the order of a mutant's runs.",
		Limits:    "One test file's units, up to 24, with times from a fixed set of edges. What the chunks find when they run, the state they share, and the store are out of scope.",
	},
	Owns: []string{"chunks.go#baseline.chunks"},
	Histories: goracle.Generated[chunkHistory]{
		Arbitrary: gen.Struct(
			gen.Field(func(h *chunkHistory) *string { return &h.Operator }, gen.ConstantFrom("if-true", "if-false", "binary-swap", "delete-call", "authored")),
			gen.Field(func(h *chunkHistory) *bool { return &h.Startup }, gen.Bool()),
			gen.Field(func(h *chunkHistory) *[]chunkUnit { return &h.Units }, gen.Slice(chunkUnitArbitrary, 0, 24)),
		),
		Runs:        200,
		FixedSeeds:  []uint64{20261226},
		States:      chunkStates,
		Constructed: chunkBuilt,
	},
	Model:   expectChunks,
	Driver:  driveChunks,
	Check:   goracle.Exact[chunkHistory],
	Reached: reachedChunks,
	Calibrations: []goracle.Calibration[chunkHistory]{
		{Name: "the units that wait are dropped", History: goracle.Constructed("a later changed unit gets its own chunk"), Law: "chunks", Fault: wrongChunks(chunkPlan{Chunks: [][]int{{1}}})},
		{Name: "the early units share a chunk with the rest", History: goracle.Constructed("a later changed unit gets its own chunk"), Law: "chunks", Fault: wrongChunks(chunkPlan{Chunks: [][]int{{0, 1}}})},
		{Name: "the second pass is not read", History: goracle.Constructed("only the second pass saw the change"), Law: "chunks", Fault: wrongChunks(chunkPlan{Chunks: [][]int{{0, 1}}})},
		{Name: "a calibration runs", History: goracle.Constructed("determinism comes last and calibrations stay out"), Law: "chunks", Fault: wrongChunks(chunkPlan{Chunks: [][]int{{3}, {2}, {0, 1}}})},
	},
}

func TestChunkOrder(t *testing.T) { goracle.Run(t, chunkOrder) }

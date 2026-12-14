// This oracle owns which histories each campaign unit runs and counts: the
// generated stream of a seed, the bases of a construction, the drawn bases
// from the run's random seed, and the evidence counts.
// It owns units.go#Property.units, campaign.go#campaign.generate and
// campaign.go#Property.draw.
//
//	Property{Runs: 3}                          // → fixed seed S: generated runs 3 histories
//	Property{Bases: 2, DrawnBases: 1}          // → fixed seed S: c runs 2 bases from S, then 1 from the random seed
//	ORACLE_RUNS_MULTIPLIER=3                   // → generated units run 9; constructed units keep their bases
//	random seed: c                             // → runs the fixed unit's drawn base at the same index
//	appending a construction                   // → leaves every other unit's histories unchanged
//
// Why does the fixed unit's third history change between two runs when its
// first two never do? Its drawn base comes from the run's random seed, not
// the fixed one: the reference says DrawnBases adds draws from the fresh
// seed, and that streams depend on the seed and construction name.
//
// The mechanism: the stream, one per seed and construction name; the bases,
// Bases draws (five by default) built through the construction; the drawn
// bases, taken from the random seed's stream at the same indices.
//
// Law units (upstream units): for every spec whose histories pass, a
// generated unit runs Runs member histories, a constructed unit runs Bases
// (five by default) plus DrawnBases built histories, the fixed units of a
// seed run the same histories in every process apart from drawn bases, and a
// drawn base equals the random unit's history at the same index. Law
// constructed independence: appending a construction keeps the histories of
// the generated units and of every other construction. Law campaign budget:
// a passing unit's evidence counts Runs times the multiplier, or Bases plus
// DrawnBases, self-checks count nothing, and the property's log line sums the
// campaign units.
//
// The driver runs child processes and reads the synthetic driver's SELFLOG
// lines and evidence records. The model predicts names and counts; Check
// adds the relations between units and processes.
//
// Limits: the alphabet {0,1,2} never fails, so only passing units are
// counted; upstream's seed+k derivation is replaced by name-keyed streams.
package goracle_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

type unitRun struct {
	Unit      string
	Histories int
	Ran       [][]int
}

func bases(s synthSpec, b synthBuild) (fixed, drawn int) {
	fixed = s.Bases
	if fixed == 0 {
		fixed = 5
	}
	drawn = s.Drawn
	if b.Drawn != nil {
		drawn = *b.Drawn
	}
	return fixed, drawn
}

// expectCounts predicts each campaign unit's count under multiplier m.
func expectCounts(s synthSpec, m int) []unitRun {
	var out []unitRun
	for _, name := range unitNames(s) {
		u := unitRun{Unit: name}
		if _, cname, ok := strings.Cut(name, ": "); ok && (strings.HasPrefix(name, "fixed seed ") || strings.HasPrefix(name, "random seed: ")) {
			u.Histories = s.Runs * m
			for _, b := range s.Constructed {
				if b.Name == cname {
					f, d := bases(s, b)
					u.Histories = f + d
				}
			}
		} else if strings.HasPrefix(name, "fixed history: ") || strings.HasPrefix(name, "case: ") {
			u.Histories = 1
		}
		out = append(out, u)
	}
	return out
}

func observeUnits(run childRun, id string) []unitRun {
	var out []unitRun
	for _, t := range run.units(id) {
		u := unitRun{Unit: t.Name, Ran: t.Ran}
		if t.Record != nil {
			u.Unit, u.Histories = t.Record.Unit, t.Record.Histories
		}
		out = append(out, u)
	}
	return out
}

// unitsHistory is one spec run twice, under two chosen random seeds.
type unitsHistory struct{ Spec synthSpec }

func driveUnits(h unitsHistory, r *goracle.Recorder[[]unitRun]) error {
	for i, env := range []map[string]string{{"ORACLE_SEED": "98"}, {"ORACLE_SEED": "99"}} {
		run, err := runChild(childSuite{Specs: []synthSpec{h.Spec}, Env: env})
		if err != nil {
			return err
		}
		units := observeUnits(run, h.Spec.ID)
		for _, u := range units {
			for _, b := range h.Spec.Constructed {
				if f, d := bases(h.Spec, b); d > 0 && strings.HasSuffix(u.Unit, ": "+b.Name) && len(u.Ran) > f {
					r.Reach("drawn-bases")
				}
			}
		}
		r.Observe(fmt.Sprintf("run %d", i), units)
	}
	return nil
}

func member(h []int, alphabet []int) bool {
	return len(h) >= 1 && len(h) <= 3 && !slices.ContainsFunc(h, func(v int) bool { return !slices.Contains(alphabet, v) })
}

// checkUnits compares names and counts with the model, then the relations:
// every logged history is a member or a built member, fixed units agree
// across runs before their drawn bases, and drawn bases follow the random unit.
func checkUnits(h unitsHistory, got, want goracle.Trace[[]unitRun]) *goracle.Violation {
	s := h.Spec
	runs := map[string]map[string][][]int{}
	for i, o := range got[:min(len(got), len(want))] {
		runs[o.Checkpoint] = map[string][][]int{}
		var counts []unitRun
		for _, u := range o.Value {
			n := len(u.Ran)
			if strings.HasPrefix(u.Unit, "calibration: ") {
				n = 0
			}
			counts = append(counts, unitRun{Unit: u.Unit, Histories: n})
			runs[o.Checkpoint][u.Unit] = u.Ran
			for _, ran := range u.Ran {
				ok := member(ran, s.Alphabet)
				for _, c := range s.Cases {
					if u.Unit == "fixed history: "+c.Name {
						ok = slices.Equal(ran, c.Items)
					}
				}
				for _, b := range s.Constructed {
					if strings.HasSuffix(u.Unit, ": "+b.Name) {
						ok = len(ran) >= 2 && ran[0] == b.Prefix[0] && member(ran[1:], s.Alphabet)
					}
				}
				if !ok && !strings.HasPrefix(u.Unit, "calibration: ") {
					return &goracle.Violation{Law: "units", Checkpoint: o.Checkpoint, Difference: fmt.Sprintf("%s ran %v outside its language", u.Unit, ran)}
				}
			}
		}
		if v := goracle.Differs(o.Checkpoint, "units", counts, want[i].Value); v != nil {
			return v
		}
	}
	if len(got) != len(want) {
		return &goracle.Violation{Law: "units", Checkpoint: "runs", Difference: fmt.Sprintf("%d child runs, want %d", len(got), len(want))}
	}
	for cp, units := range runs {
		for _, b := range s.Constructed {
			f, d := bases(s, b)
			random := units["random seed: "+b.Name]
			for _, seed := range s.Seeds {
				name := fmt.Sprintf("fixed seed %d: %s", seed, b.Name)
				fixed := units[name]
				for i := f; i < f+d && i < len(fixed) && i < len(random); i++ {
					if !slices.Equal(fixed[i], random[i]) {
						return &goracle.Violation{Law: "units", Checkpoint: cp, Difference: fmt.Sprintf("%s drawn base %d is %v, random unit ran %v", name, i, fixed[i], random[i])}
					}
				}
				if other := runs["run 1"][name]; cp == "run 0" && len(other) >= f && len(fixed) >= f && !slices.EqualFunc(fixed[:f], other[:f], slices.Equal) {
					return &goracle.Violation{Law: "units", Checkpoint: "run 1", Difference: fmt.Sprintf("%s bases changed between runs: %v then %v", name, fixed[:f], other[:f])}
				}
			}
		}
		for _, seed := range s.Seeds {
			name := fmt.Sprintf("fixed seed %d: generated", seed)
			if cp == "run 0" && !slices.EqualFunc(units[name], runs["run 1"][name], slices.Equal) {
				return &goracle.Violation{Law: "units", Checkpoint: "run 1", Difference: name + " changed between runs"}
			}
		}
	}
	return nil
}

func expectUnits(h unitsHistory) goracle.Trace[[]unitRun] {
	want := expectCounts(h.Spec, 1)
	return goracle.Trace[[]unitRun]{{Checkpoint: "run 0", Value: want}, {Checkpoint: "run 1", Value: want}}
}

func genUnits(t *goracle.Tape) unitsHistory {
	s := genSpec(t, "u", []int{0, 1, 2})
	s = generatedOf(s)
	if len(s.Seeds) == 0 {
		s.Seeds = []uint64{3}
	}
	return unitsHistory{s}
}

func withDrawn(h unitsHistory) unitsHistory {
	h.Spec.Constructed = append(slices.Clone(h.Spec.Constructed), synthBuild{Name: "drawn", Prefix: []int{1}, Drawn: new(2)})
	return h
}

var unitsLaw = goracle.Property[unitsHistory, []unitRun]{
	ID: "self.units",
	Law: goracle.Law{Name: "units",
		Statement: "A passing generated unit runs Runs member histories; a constructed unit runs Bases plus DrawnBases built histories; fixed units repeat across processes before their drawn bases; a drawn base equals the random unit's history at its index.",
		Authority: "docs/reference.md Histories and reach (Bases, DrawnBases, streams by seed and construction name); upstream law units",
		Limits:    "Passing alphabet only; the order of a failing unit's shrinks is judged by self.shrink."},
	Owns: []string{"units.go#Property.units", "campaign.go#campaign.generate", "campaign.go#Property.draw"},
	Cases: []goracle.Case[unitsHistory]{
		{Name: "default bases", History: unitsHistory{synthSpec{ID: "d", Generated: true, Alphabet: []int{0, 1, 2}, Runs: 2, Seeds: []uint64{1},
			Constructed: []synthBuild{{Name: "c", Prefix: []int{2}}}}}},
		{Name: "declared and drawn bases", Enters: []string{"drawn-bases"}, History: unitsHistory{synthSpec{ID: "b", Generated: true, Alphabet: []int{0, 1, 2}, Runs: 1, Seeds: []uint64{1, 7},
			Bases: 2, Drawn: 1, Constructed: []synthBuild{{Name: "c", Prefix: []int{0}}, {Name: "own", Prefix: []int{1}, Drawn: new(2)}}}}},
	},
	Generate: genUnits, Runs: 8, Seeds: []uint64{1},
	States:      []string{"drawn-bases"},
	Constructed: []goracle.Construction[unitsHistory]{{Name: "own drawn bases", Build: withDrawn, Enters: []string{"drawn-bases"}}},
	Model:       expectUnits, Driver: driveUnits, Check: checkUnits,
	Calibrations: []goracle.Calibration[unitsHistory, []unitRun]{
		{Name: "one base short", Case: "default bases", Law: "units", Corrupt: func(tr goracle.Trace[[]unitRun]) goracle.Trace[[]unitRun] {
			u := &tr[0].Value[0]
			u.Ran = u.Ran[1:]
			return tr
		}},
		{Name: "drawn base from the fixed seed", Case: "declared and drawn bases", Law: "units", Corrupt: func(tr goracle.Trace[[]unitRun]) goracle.Trace[[]unitRun] {
			for i, u := range tr[0].Value {
				if u.Unit == "fixed seed 1: c" {
					tr[0].Value[i].Ran[2] = []int{0, 9}
				}
			}
			return tr
		}},
	},
}

func TestSelfUnits(t *testing.T) { t.Parallel(); unitsLaw.Run(t) }

// independence runs a spec beside the same spec with one construction appended.
func driveIndependence(h unitsHistory, r *goracle.Recorder[[]unitRun]) error {
	long := h.Spec
	long.ID += "-appended"
	long.Constructed = append(slices.Clone(long.Constructed), synthBuild{Name: "appended", Prefix: []int{2}})
	run, err := runChild(childSuite{Specs: []synthSpec{h.Spec, long}, Env: map[string]string{"ORACLE_SEED": "11"}})
	if err != nil {
		return err
	}
	r.Observe("original", observeUnits(run, h.Spec.ID))
	r.Observe("appended", observeUnits(run, long.ID))
	return nil
}

var independence = goracle.Property[unitsHistory, []unitRun]{
	ID: "self.constructed-independence",
	Law: goracle.Law{Name: "constructed independence",
		Statement: "Appending a construction keeps the histories of every generated unit and of every other construction, at each fixed seed and at a chosen random seed, and the appended unit runs.",
		Authority: "docs/reference.md (streams depend on the seed and construction name); upstream law constructed independence",
		Limits:    "One appended construction; both properties share one process and seed."},
	Owns: []string{"campaign.go#campaign.generate", "campaign.go#stream", "units.go#Property.units"},
	Cases: []goracle.Case[unitsHistory]{
		{Name: "appended to empty list", History: unitsHistory{synthSpec{ID: "a", Generated: true, Alphabet: []int{0, 1, 2}, Runs: 3, Seeds: []uint64{1}}}},
		{Name: "appended to listed", History: unitsHistory{synthSpec{ID: "l", Generated: true, Alphabet: []int{0, 1, 2}, Runs: 2, Seeds: []uint64{1}, Bases: 2,
			Constructed: []synthBuild{{Name: "c", Prefix: []int{0}}}}}},
	},
	Generate: genUnits, Runs: 8, Seeds: []uint64{1},
	Driver: driveIndependence,
	Relation: func(h unitsHistory, original, appended goracle.Observation[[]unitRun]) *goracle.Violation {
		long := map[string][][]int{}
		for _, u := range appended.Value {
			long[u.Unit] = u.Ran
		}
		if len(long["random seed: appended"]) == 0 {
			return &goracle.Violation{Law: "constructed independence", Checkpoint: "appended", Difference: "the appended unit ran nothing"}
		}
		for _, u := range original.Value {
			if !strings.HasPrefix(u.Unit, "calibration: ") && !slices.EqualFunc(u.Ran, long[u.Unit], slices.Equal) {
				return &goracle.Violation{Law: "constructed independence", Checkpoint: "appended", Difference: fmt.Sprintf("%s ran %v, then %v after the append", u.Unit, u.Ran, long[u.Unit])}
			}
		}
		return nil
	},
	Calibrations: []goracle.Calibration[unitsHistory, []unitRun]{{Name: "generated stream moved", Case: "appended to listed", Law: "constructed independence",
		Corrupt: func(tr goracle.Trace[[]unitRun]) goracle.Trace[[]unitRun] {
			for i, u := range tr[1].Value {
				if strings.HasSuffix(u.Unit, ": generated") {
					tr[1].Value[i].Ran = slices.Concat(u.Ran[1:], u.Ran[:1])
					tr[1].Value[i].Ran[0] = []int{9}
				}
			}
			return tr
		}}},
}

func TestSelfConstructedIndependence(t *testing.T) { t.Parallel(); independence.Run(t) }

// budgetHistory is one spec run with a multiplier.
type budgetHistory struct {
	Spec       synthSpec
	Multiplier int
}

type budgetObs struct {
	Units []unitRun
	Total string
}

func driveBudget(h budgetHistory, r *goracle.Recorder[budgetObs]) error {
	env := map[string]string{"ORACLE_RUNS_MULTIPLIER": strconv.Itoa(h.Multiplier)}
	run, err := runChild(childSuite{Specs: []synthSpec{h.Spec}, Env: env})
	if err != nil {
		return err
	}
	obs := budgetObs{}
	for _, u := range observeUnits(run, h.Spec.ID) {
		obs.Units = append(obs.Units, unitRun{Unit: u.Unit, Histories: u.Histories})
	}
	if p := run.test("TestSelfRegistration/" + h.Spec.ID); p != nil && len(p.Output) > 0 {
		obs.Total, _, _ = strings.Cut(p.Output[len(p.Output)-1], " histories")
		_, obs.Total, _ = strings.Cut(obs.Total, ": ")
	}
	r.Observe("budget", obs)
	return nil
}

func expectBudget(h budgetHistory) goracle.Trace[budgetObs] {
	units := expectCounts(h.Spec, h.Multiplier)
	total := 0
	for i, u := range units {
		if strings.HasPrefix(u.Unit, "calibration: ") || u.Unit == "reach" {
			units[i].Histories = 0
		}
		total += units[i].Histories
	}
	return goracle.Trace[budgetObs]{{Checkpoint: "budget", Value: budgetObs{Units: units, Total: strconv.Itoa(total)}}}
}

var budget = goracle.Property[budgetHistory, budgetObs]{
	ID: "self.campaign-budget",
	Law: goracle.Law{Name: "campaign budget",
		Statement: "A passing unit's evidence counts Runs times the multiplier for a generated stream, Bases plus DrawnBases for a construction, one per fixed history, nothing for a self-check, and the property's log line sums the campaign units.",
		Authority: "docs/reference.md (Calibrations and determinism checks add nothing to the campaign count; ORACLE_RUNS_MULTIPLIER); upstream law campaign budget",
		Limits:    "Passing alphabet; failing, shrinking and timed-out units owe no count."},
	Owns: []string{"run.go#Property.Run", "campaign.go#campaign.inspect", "config.go#RunConfig.Runs"},
	Cases: []goracle.Case[budgetHistory]{
		{Name: "multiplied stream, plain bases", History: budgetHistory{Multiplier: 3, Spec: synthSpec{ID: "m", Generated: true, Alphabet: []int{0, 1, 2}, Runs: 2, Seeds: []uint64{1},
			Bases: 1, Drawn: 1, Cases: []synthCase{{Name: "f", Items: []int{0}}}, Constructed: []synthBuild{{Name: "c", Prefix: []int{1}}}}}},
		{Name: "enumerated reach", History: budgetHistory{Multiplier: 2, Spec: synthSpec{ID: "e", Measured: []string{"saw-0"}, Cases: []synthCase{{Items: []int{0}}, {Items: []int{1}}}}}},
	},
	Generate: func(t *goracle.Tape) budgetHistory {
		return budgetHistory{genSpec(t, "b", []int{0, 1, 2}), 1 + t.Intn(3)}
	},
	Runs: 8, Seeds: []uint64{1},
	Model: expectBudget, Driver: driveBudget,
	Check: func(_ budgetHistory, got, want goracle.Trace[budgetObs]) *goracle.Violation {
		v := goracle.Exact(got, want)
		if v != nil {
			v.Law = "campaign budget"
		}
		return v
	},
	Calibrations: []goracle.Calibration[budgetHistory, budgetObs]{{Name: "multiplied bases", Case: "multiplied stream, plain bases", Law: "campaign budget",
		Corrupt: func(tr goracle.Trace[budgetObs]) goracle.Trace[budgetObs] {
			for i, u := range tr[0].Value.Units {
				if strings.HasSuffix(u.Unit, ": c") {
					tr[0].Value.Units[i].Histories *= 3
				}
			}
			return tr
		}}},
}

func TestSelfCampaignBudget(t *testing.T) { t.Parallel(); budget.Run(t) }

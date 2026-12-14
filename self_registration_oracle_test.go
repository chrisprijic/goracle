// This oracle owns what Property.Run registers: the unit tests of a property
// and their names, the declarations that fail its load, and the route each
// unit records. It owns run.go#Property.Run, units.go#Property.units,
// validate.go#Property.validate and run.go#registerProperty.
//
//	Property{Generate, Seeds: {1}, Constructed: {c}}.Run(t) // → fixed seed 1: c, fixed seed 1: generated, random seed: c, random seed: generated, then calibration units
//	Property{Cases: {[0], [1 5]}}.Run(t)                  // → case: [0], case: [1,5], calibration: determinism
//	Property{Owns: nil}.Run(t)                             // → fails to load, registers no unit
//	Property{ID: "x"}.Run(t) twice in one file             // → the second fails: duplicate oracle property
//	ORACLE_SEED=5 go test                                  // → random units record route fixed seed
//
// Why does an enumerated history with no name still get a stable name? The
// reference names an unnamed enumerated case by its displayed history, so
// the name is the data, the same on every machine and in every directory.
//
// The mechanism has three parts. The grammar: one unit per fixed history,
// per construction and generated stream of each fixed seed, the same for the
// random seed, one per calibration and probe control, then determinism
// checks. The load: a declaration that breaks a rule fails the property's
// registration before any unit runs. The route: each unit records the
// campaign that ran it.
//
// Law registration (upstream registration): for every synthetic spec, Run
// registers exactly the grammar's units in order, or, when the declaration
// breaks a rule (no Owns, a WorkRatio below one, an unregistered ID, a
// required state without a construction, an undeclared state, a construction
// named generated, a duplicate history name, a negative size, nonpositive
// Runs, campaign options without Generate, an unknown calibration case), fails
// to load with one of those errors and registers nothing; a second
// registration of an ID in one file fails as a duplicate after the first ran.
// Law names (upstream names): the same declaration registers the same unit
// names from any working and temp directory, and distinct unnamed histories
// get distinct names. Law route (upstream route): fixed and enumerated units
// record fixed history, case or fixed seed, random units random seed unless
// a seed the caller chose reseeds them, self-checks calibration, and every
// unit that judges production records the property's WorkRatio in hundredths.
//
// The model is unitNames and a list of declaration faults, independent of
// validate. The driver runs each suite in a child go test and reads the
// evidence records; a load error is classified by the words of its message.
//
// Limits: upstream orders load errors; goracle documents no order, so a spec
// with several faults may fail with any of them. Calibration units also carry
// the ratio; the law judges only units that judge production.
package goracle_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

// regHistory is one child run: its specs, the faults injected into each,
// and an optional registry that excludes the first spec.
type regHistory struct {
	Specs    []synthSpec
	Faults   [][]string
	Registry []string
}

type regUnits struct {
	ID    string
	Units []string
}

type regObs struct {
	Load       string
	Properties []regUnits
}

var loadWords = [][2]string{
	{"pair", "probe-bound states require Predict"}, {"registry", "unknown oracle property"}, {"duplicate", "duplicate oracle property"},
	{"owns", "non-empty Owns"}, {"work", "WorkRatio"}, {"bases", "negative"},
	{"runs", "Runs must be positive"}, {"campaign", "campaign options require Generate"},
	{"required", "no construction declares required state"}, {"undeclared", "names undeclared state"},
	{"reserved", "generated is reserved"}, {"history", "duplicate history"},
	{"calibration", "names unknown history"}, {"calibration", "invalid difference constraint"},
}

func classify(lines []string) string {
	text := strings.Join(lines, "\n")
	for _, w := range loadWords {
		if strings.Contains(text, w[1]) {
			return w[0]
		}
	}
	return text
}

// generatedOf turns a spec into a generated one whose fixed histories are named.
func generatedOf(s synthSpec) synthSpec {
	s.Generated, s.Runs = true, max(s.Runs, 1)
	s.Cases = slices.Clone(s.Cases)
	for i := range s.Cases {
		s.Cases[i].Name = cmpOr(s.Cases[i].Name, "g"+caseName(s.Cases[i]))
	}
	return s
}

// inject applies one declaration fault to a loadable spec.
func inject(s synthSpec, fault string) synthSpec {
	switch fault {
	case "owns":
		s.NoOwns = true
	case "work":
		s.Work = 0.5
	case "duplicate":
		s.Twice = true
	case "bases":
		s.Bases = -1
	case "runs":
		s = generatedOf(s)
		s.Runs = 0
	case "campaign":
		s.Generated, s.Runs, s.Seeds = false, 0, []uint64{1}
		s.Constructed, s.Bases, s.Drawn = nil, 0, 0
		s.Cases = append(s.Cases, synthCase{Name: "only", Items: []int{0}})
	case "required":
		s = generatedOf(s)
		s.States = []string{"saw-9"}
	case "undeclared":
		s = generatedOf(s)
		s.Constructed = append(s.Constructed, synthBuild{Name: "u", Prefix: []int{0}, Enters: []string{"saw-9"}})
	case "reserved":
		s = generatedOf(s)
		s.Constructed = append(s.Constructed, synthBuild{Name: "generated", Prefix: []int{0}})
	case "history":
		s.Cases = append(s.Cases, synthCase{Name: "twin", Items: []int{0}}, synthCase{Name: "twin", Items: []int{1}})
	case "calibration":
		s.Calibrations = append(s.Calibrations, synthCal{Name: "lost", Case: "nope", Law: "three", Fault: "first"})
	}
	return s
}

// expectRegistration walks the specs as Run registers them: a spec with a
// declaration fault ends the run unregistered; a duplicate ends it after its units.
func expectRegistration(h regHistory) (regObs, []string) {
	var obs regObs
	for i, s := range h.Specs {
		var faults []string
		if i == 0 && h.Registry != nil {
			return obs, []string{"registry"}
		}
		for _, f := range h.Faults[i] {
			if f != "duplicate" {
				faults = append(faults, f)
			}
		}
		if len(faults) > 0 {
			return obs, faults
		}
		obs.Properties = append(obs.Properties, regUnits{s.ID, unitNames(s)})
		if s.Twice {
			return obs, []string{"duplicate"}
		}
	}
	return obs, nil
}

func driveRegistration(h regHistory, r *goracle.Recorder[regObs]) error {
	run, err := runChild(childSuite{Specs: h.Specs, Registry: h.Registry})
	if err != nil {
		return err
	}
	var obs regObs
	for _, s := range h.Specs {
		if run.test("TestSelfRegistration/"+s.ID) != nil {
			obs.Properties = append(obs.Properties, regUnits{s.ID, run.unitList(s.ID)})
		}
	}
	if top := run.test("TestSelfRegistration"); top != nil && len(top.Output) > 0 {
		obs.Load = classify(top.Output)
	}
	r.Observe("registration", obs)
	return nil
}

func genRegistration(t *goracle.Tape) regHistory {
	faults := []string{"", "owns", "work", "duplicate", "bases", "runs", "campaign", "required", "undeclared", "reserved", "history", "calibration"}
	var h regHistory
	for i := range 1 + t.Intn(2) {
		s := genSpec(t, []string{"p", "q"}[i], []int{0, 1, 2})
		f := faults[t.Intn(len(faults))]
		s = inject(s, f)
		h.Specs = append(h.Specs, s)
		h.Faults = append(h.Faults, slices.DeleteFunc([]string{f}, func(x string) bool { return x == "" }))
	}
	return h
}

var fullGrammar = regHistory{Specs: []synthSpec{{ID: "g", Generated: true, Runs: 2, Seeds: []uint64{1, 7}, Bases: 1,
	Cases:       []synthCase{{Name: "f", Items: []int{0}}},
	Constructed: []synthBuild{{Name: "c", Prefix: []int{1}}},
	Measured:    []string{"saw-0"}, Probe: "agree", Reaches: []int{0},
	Calibrations: []synthCal{{Name: "k", Case: "f", Law: "three", Fault: "first"}},
}}, Faults: [][]string{nil}}

var registration = goracle.Property[regHistory, regObs]{
	ID: "self.registration",
	Law: goracle.Law{Name: "registration",
		Statement: "Run registers exactly the grammar's units in order, or fails to load with one of the declaration's errors and registers nothing; a second registration of an ID in one file fails as a duplicate.",
		Authority: "docs/reference.md What gets judged and Histories and reach; upstream oracle-property-self-oracle.test.ts law registration",
		Limits:    "No load-error order: goracle documents none. Both missing halves of a probe and prediction pair are exercised separately."},
	Owns: []string{"run.go#Property.Run", "units.go#Property.units", "validate.go#Property.validate", "run.go#registerProperty"},
	Cases: []goracle.Case[regHistory]{
		{Name: "generated full grammar", History: fullGrammar},
		{Name: "enumerated named and displayed", History: regHistory{Specs: []synthSpec{{ID: "e", Measured: []string{"saw-0"},
			Cases: []synthCase{{Name: "a", Items: []int{0}}, {Items: []int{1, 2}}}}}, Faults: [][]string{nil}}},
		{Name: "missing prediction", History: regHistory{Specs: []synthSpec{{ID: "p", Generated: true, Runs: 2, Probe: "no prediction", Measured: []string{"saw-0"}}}, Faults: [][]string{{"pair"}}}},
		{Name: "missing binding", History: regHistory{Specs: []synthSpec{{ID: "p", Generated: true, Runs: 2, Probe: "no binding", Measured: []string{"saw-0"}}}, Faults: [][]string{{"pair"}}}},
		{Name: "missing owns", History: regHistory{Specs: []synthSpec{inject(fullGrammar.Specs[0], "owns")}, Faults: [][]string{{"owns"}}}},
		{Name: "unregistered id", History: regHistory{Specs: fullGrammar.Specs, Faults: [][]string{nil}, Registry: []string{"other"}}},
		{Name: "duplicate after units", History: regHistory{Specs: []synthSpec{inject(fullGrammar.Specs[0], "duplicate")}, Faults: [][]string{{"duplicate"}}}},
		{Name: "second spec fails", History: regHistory{Specs: []synthSpec{fullGrammar.Specs[0], inject(synthSpec{ID: "h", Cases: []synthCase{{Name: "a", Items: []int{0}}}}, "work")}, Faults: [][]string{nil, {"work"}}}},
		{Name: "two faults", History: regHistory{Specs: []synthSpec{inject(inject(fullGrammar.Specs[0], "reserved"), "owns")}, Faults: [][]string{{"reserved", "owns"}}}},
	},
	Generate: genRegistration, Runs: 12, Seeds: []uint64{1},
	// The model names the allowed load errors joined by "|"; Check accepts
	// any one of them, since goracle documents no order among them.
	Model: func(h regHistory) goracle.Trace[regObs] {
		want, faults := expectRegistration(h)
		want.Load = strings.Join(faults, "|")
		return goracle.Trace[regObs]{{Checkpoint: "registration", Value: want}}
	},
	Driver: driveRegistration,
	Check: func(_ regHistory, got, want goracle.Trace[regObs]) *goracle.Violation {
		if len(got) == 1 && len(want) == 1 && slices.Contains(strings.Split(want[0].Value.Load, "|"), got[0].Value.Load) {
			got[0].Value.Load = want[0].Value.Load
		}
		return goracle.Exact(got, want)
	},
	Calibrations: []goracle.Calibration[regHistory, regObs]{
		{Name: "lost unit", Case: "generated full grammar", Law: "registration", Corrupt: func(tr goracle.Trace[regObs]) goracle.Trace[regObs] {
			p := &tr[0].Value.Properties[0]
			p.Units = p.Units[:len(p.Units)-1]
			return tr
		}},
		{Name: "loaded without owns", Case: "missing owns", Law: "registration", Corrupt: func(tr goracle.Trace[regObs]) goracle.Trace[regObs] {
			tr[0].Value.Load = ""
			return tr
		}},
	},
}

// namesHistory runs one spec from two directories.
type namesHistory struct{ Spec synthSpec }

func driveNames(h namesHistory, r *goracle.Recorder[[]string]) error {
	for _, place := range []string{"first", "second"} {
		dir, err := os.MkdirTemp("", "goracle-names-"+place+"-")
		if err != nil {
			return err
		}
		run, err := runChild(childSuite{Specs: []synthSpec{h.Spec}, Cwd: dir})
		os.RemoveAll(dir)
		if err != nil {
			return err
		}
		r.Observe(place+" directory", run.unitList(h.Spec.ID))
	}
	return nil
}

var names = goracle.Property[namesHistory, []string]{
	ID: "self.names",
	Law: goracle.Law{Name: "names",
		Statement: "A declaration registers the same unit names from any working and temp directory, and distinct unnamed enumerated histories get distinct names from their data display.",
		Authority: "docs/reference.md Histories and reach (unnamed enumerated cases use the displayed history); upstream law names",
		Limits:    "Histories are integer lists, so an error value in a history is not drawn."},
	Owns: []string{"run.go#Property.Run", "units.go#Property.units"},
	Cases: []goracle.Case[namesHistory]{
		{Name: "displayed histories", History: namesHistory{synthSpec{ID: "d", Cases: []synthCase{{Items: []int{0}}, {Items: []int{0, 1}}, {Items: []int{1}}}}}},
		{Name: "space and underscore", History: namesHistory{synthSpec{ID: "s", Cases: []synthCase{{Name: "a b", Items: []int{0}}, {Name: "a_b", Items: []int{1}}}}}},
	},
	Generate: func(t *goracle.Tape) namesHistory { return namesHistory{genSpec(t, "n", []int{0, 1, 2})} }, Runs: 6, Seeds: []uint64{1},
	Model: func(h namesHistory) goracle.Trace[[]string] {
		u := unitNames(h.Spec)
		return goracle.Trace[[]string]{{Checkpoint: "first directory", Value: u}, {Checkpoint: "second directory", Value: u}}
	},
	Driver: driveNames,
	Check: func(_ namesHistory, got, want goracle.Trace[[]string]) *goracle.Violation {
		v := goracle.Exact(got, want)
		if v != nil {
			v.Law = "names"
		}
		return v
	},
	Calibrations: []goracle.Calibration[namesHistory, []string]{{Name: "path in a name", Case: "displayed histories", Law: "names",
		Corrupt: func(tr goracle.Trace[[]string]) goracle.Trace[[]string] {
			tr[1].Value[0] += " /tmp/x"
			return tr
		}}},
}

func TestSelfNames(t *testing.T) { t.Parallel(); names.Run(t) }

// routeHistory is one spec under an optional chosen or drawn seed.
type routeHistory struct {
	Spec          synthSpec
	Seeded, Drawn bool
}

type routeObs struct {
	Unit, Route string
	Ratio       uint64
}

func expectRoute(h routeHistory) goracle.Trace[routeObs] {
	var want goracle.Trace[routeObs]
	for _, u := range unitNames(h.Spec) {
		o := routeObs{Unit: u, Route: "calibration"}
		switch {
		case strings.HasPrefix(u, "case: "):
			o.Route = "case"
		case strings.HasPrefix(u, "fixed history: "):
			o.Route = "fixed history"
		case strings.HasPrefix(u, "fixed seed "):
			o.Route = "fixed seed"
		case strings.HasPrefix(u, "random seed: ") && h.Seeded && !h.Drawn:
			// A seed the caller chose makes the random stream reproducible.
			o.Route = "fixed seed"
		case strings.HasPrefix(u, "random seed: "):
			o.Route = "random seed"
		}
		if o.Route != "calibration" {
			o.Ratio = uint64(h.Spec.Work*100 + 0.5)
		}
		want = append(want, goracle.Observation[routeObs]{Checkpoint: "route", Value: o})
	}
	return want
}

func driveRoute(h routeHistory, r *goracle.Recorder[routeObs]) error {
	env := map[string]string{}
	if h.Seeded {
		env["ORACLE_SEED"] = "5"
	}
	if h.Drawn {
		env["ORACLE_DRAWN_SEED"] = "true"
	}
	run, err := runChild(childSuite{Specs: []synthSpec{h.Spec}, Env: env})
	if err != nil {
		return err
	}
	for _, u := range run.units(h.Spec.ID) {
		o := routeObs{Unit: u.Name}
		if u.Record != nil {
			o = routeObs{Unit: u.Record.Unit, Route: u.Record.Route}
			if o.Route != "calibration" {
				o.Ratio = u.Record.Ratio
			}
		}
		r.Observe("route", o)
	}
	return nil
}

var routes = goracle.Property[routeHistory, routeObs]{
	ID: "self.route",
	Law: goracle.Law{Name: "route",
		Statement: "Each unit records its campaign's route: case, fixed history, fixed seed, random seed unless a chosen seed reseeds it, or calibration for self-checks, and every production-judging unit records WorkRatio in hundredths.",
		Authority: "docs/gaps.md How a result is decided and --seed; route.go constants; upstream law route",
		Limits:    "Path replay routes are judged by self.replay. Calibration units' ratio is not judged."},
	Owns: []string{"run.go#Property.Run", "units.go#Property.units", "config.go#configFor"},
	Cases: []goracle.Case[routeHistory]{
		{Name: "seedless generated", History: routeHistory{Spec: fullGrammar.Specs[0]}},
		{Name: "chosen seed", History: routeHistory{Spec: fullGrammar.Specs[0], Seeded: true}},
		{Name: "drawn seed", History: routeHistory{Spec: fullGrammar.Specs[0], Seeded: true, Drawn: true}},
		{Name: "enumerated with bound", History: routeHistory{Spec: synthSpec{ID: "e", Work: 1.25, Measured: []string{"saw-0"}, Cases: []synthCase{{Name: "a", Items: []int{0}}}}}},
	},
	Generate: func(t *goracle.Tape) routeHistory {
		s := genSpec(t, "r", []int{0, 1, 2})
		s.Work = []float64{0, 1, 2.5}[t.Intn(3)]
		return routeHistory{Spec: s, Seeded: t.Bool(), Drawn: t.Bool()}
	},
	Runs: 8, Seeds: []uint64{1},
	Model: expectRoute, Driver: driveRoute,
	Check: func(_ routeHistory, got, want goracle.Trace[routeObs]) *goracle.Violation {
		v := goracle.Exact(got, want)
		if v != nil {
			v.Law = "route"
		}
		return v
	},
	Calibrations: []goracle.Calibration[routeHistory, routeObs]{{Name: "random kept fixed", Case: "drawn seed", Law: "route",
		Corrupt: func(tr goracle.Trace[routeObs]) goracle.Trace[routeObs] {
			for i := range tr {
				if tr[i].Value.Route == "random seed" {
					tr[i].Value.Route = "fixed seed"
				}
			}
			return tr
		}}},
}

func TestSelfRoute(t *testing.T) { t.Parallel(); routes.Run(t) }

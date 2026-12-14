// This oracle owns the seed line a run logs: each random unit prints
// ORACLE_SEED with the seed it ran, so a replay can rerun it. It owns
// run.go#Property.Run and units.go#Property.units.
//
//	go test                            // → random seed: generated logs ORACLE_SEED=R, R its record's seed
//	ORACLE_SEED=42 go test             // → logs ORACLE_SEED=42
//	ORACLE_SEED=R go test              // → the random units rerun R's histories
//	fixed seed 1: generated            // → logs no seed
//
// Why does a fixed-seed unit that draws bases from the random seed log
// nothing? Its name already says which seed it is; only units named random
// seed print the line, and every one of them prints the same seed.
//
// The mechanism: the run seed, chosen by ORACLE_SEED or drawn once per
// process; the log line, one per random unit; the record seed in the
// evidence, which must agree with the line.
//
// Law seed-log (upstream seed-log and host RNG scope): every random unit logs
// ORACLE_SEED exactly once with the seed its record names; a chosen seed or a
// seed the gap checker drew (ORACLE_DRAWN_SEED) is the logged one; a seedless
// process logs one seed in all its random units; no other unit logs a seed;
// rerunning with a logged seed reruns the random units' histories.
//
// The driver runs five child processes per history and renames a seedless
// process's seed by first appearance, so the trace repeats. The check
// compares the log lines with the model and the drawn and replayed lanes'
// histories with each other.
//
// Limits: goracle logs the seed in each random unit, where upstream logs it
// once per property, in the first unit that uses it. Host randomness cannot
// be replaced globally in Go. Replay verifies its observable result.
package goracle_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

// seedObs is one unit's ORACLE_SEED log lines, record seed and histories.
type seedObs struct {
	Unit           string
	Logged         []string
	Ran            [][]int
	ReplayMismatch bool
}

// seedLanes are the child runs of one history: a seed the checker drew, a
// rerun with the seed that run logged, a seed the caller chose, and a
// process whose logged seed must reproduce its observed histories.
var seedLanes = []struct{ Name, Env string }{
	{"drawn", "ORACLE_SEED=77 ORACLE_DRAWN_SEED=true"}, {"replayed", "ORACLE_SEED="}, {"chosen", "ORACLE_SEED=42"}, {"seedless", ""},
}

func driveSeedLog(h unitsHistory, r *goracle.Recorder[[]seedObs]) error {
	logged := ""
	for _, lane := range seedLanes {
		env := map[string]string{}
		for _, kv := range strings.Fields(lane.Env) {
			k, v, _ := strings.Cut(kv, "=")
			env[k] = cmpOr(v, logged)
		}
		run, err := runChild(childSuite{Specs: []synthSpec{h.Spec}, Env: env})
		if err != nil {
			return err
		}
		var obs []seedObs
		var seedless string
		// A seedless process draws its own seed, so the driver renames each
		// distinct seed by first appearance to keep the trace repeatable.
		renamed := map[string]string{}
		rename := func(seed string) string {
			if lane.Name != "seedless" {
				return seed
			}
			if renamed[seed] == "" {
				renamed[seed] = fmt.Sprintf("seed#%d", len(renamed)+1)
			}
			return renamed[seed]
		}
		for _, t := range run.units(h.Spec.ID) {
			o := seedObs{Unit: t.Name}
			if lane.Name != "seedless" {
				o.Ran = t.Ran
			}
			if t.Record != nil {
				o.Unit = t.Record.Unit
			}
			for _, line := range t.Output {
				if _, seed, ok := strings.Cut(line, "ORACLE_SEED="); ok {
					o.Logged = append(o.Logged, rename(seed))
					// The seed a random unit logs is the one its record names.
					if t.Record != nil && seed != strconv.FormatUint(t.Record.Seed, 10) {
						o.Logged = append(o.Logged, "record seed "+rename(strconv.FormatUint(t.Record.Seed, 10)))
					}
					if lane.Name == "seedless" && seedless == "" {
						seedless = seed
					}
					if lane.Name == "drawn" {
						logged = cmpOr(logged, seed)
					}
				}
			}
			obs = append(obs, o)
		}
		if lane.Name == "seedless" {
			if seedless == "" {
				return fmt.Errorf("seedless run printed no seed")
			}
			repeat, err := runChild(childSuite{Specs: []synthSpec{h.Spec}, Env: map[string]string{"ORACLE_SEED": seedless}})
			if err != nil {
				return err
			}
			replayed := map[string][][]int{}
			for _, test := range repeat.units(h.Spec.ID) {
				if test.Record != nil && test.Status == "PASS" && test.Record.Kind == "" {
					replayed[test.Record.Unit] = test.Ran
				}
			}
			for i, test := range run.units(h.Spec.ID) {
				unit := obs[i].Unit
				if strings.HasPrefix(unit, "random seed: ") {
					obs[i].ReplayMismatch = test.Status != "PASS" || test.Record == nil || len(test.Ran) == 0 || !slices.EqualFunc(test.Ran, replayed[unit], slices.Equal)
				}
			}
		}
		r.Observe(lane.Name, obs)
	}
	return nil
}

func expectSeedLog(h unitsHistory) goracle.Trace[[]seedObs] {
	var want goracle.Trace[[]seedObs]
	for _, lane := range seedLanes {
		var obs []seedObs
		for _, name := range unitNames(h.Spec) {
			o := seedObs{Unit: name}
			if strings.HasPrefix(name, "random seed: ") {
				o.Logged = []string{map[string]string{"drawn": "77", "replayed": "77", "chosen": "42", "seedless": "seed#1"}[lane.Name]}
			}
			obs = append(obs, o)
		}
		want = append(want, goracle.Observation[[]seedObs]{Checkpoint: lane.Name, Value: obs})
	}
	return want
}

// checkSeedLog compares the log lines with the model, then requires the
// replayed run to rerun the drawn run's random histories.
func checkSeedLog(_ unitsHistory, got, want goracle.Trace[[]seedObs]) *goracle.Violation {
	ran := map[string]map[string][][]int{}
	norm := goracle.Trace[[]seedObs]{}
	for _, o := range got {
		ran[o.Checkpoint] = map[string][][]int{}
		var units []seedObs
		for _, u := range o.Value {
			ran[o.Checkpoint][u.Unit] = u.Ran
			units = append(units, seedObs{Unit: u.Unit, Logged: u.Logged, ReplayMismatch: u.ReplayMismatch})
		}
		norm = append(norm, goracle.Observation[[]seedObs]{Checkpoint: o.Checkpoint, Value: units})
	}
	if v := goracle.Exact(norm, want); v != nil {
		v.Law = "seed-log"
		return v
	}
	for unit, histories := range ran["drawn"] {
		if strings.HasPrefix(unit, "random seed: ") && !slices.EqualFunc(histories, ran["replayed"][unit], slices.Equal) {
			return &goracle.Violation{Law: "seed-log", Checkpoint: "replayed", Difference: fmt.Sprintf("%s ran %v, replayed %v", unit, histories, ran["replayed"][unit])}
		}
	}
	return nil
}

var seedLog = goracle.Property[unitsHistory, []seedObs]{
	ID: "self.seed-log",
	Law: goracle.Law{Name: "seed-log",
		Statement: "Every random unit logs ORACLE_SEED once with the seed its record names, a chosen or checker-drawn seed is the logged one, a seedless process logs one seed, no other unit logs a seed, and rerunning with a logged seed reruns the random units' histories.",
		Authority: "docs/reference.md (ORACLE_SEED: integer seed for the fresh campaign); docs/lint.md (Property.Run adds a fresh seed of its own and logs it); upstream law seed-log",
		Limits:    "goracle logs the seed in each random unit, where upstream logs once per property. The global JavaScript RNG wrapper has no Go equivalent. Check all random histories against a replay of the logged host seed."},
	Owns: []string{"run.go#Property.Run", "units.go#Property.units"},
	Cases: []goracle.Case[unitsHistory]{
		{Name: "random constructions", History: unitsHistory{synthSpec{ID: "s", Generated: true, Alphabet: []int{0, 1, 2}, Runs: 2, Seeds: []uint64{1}, Bases: 1, Drawn: 1,
			Constructed: []synthBuild{{Name: "c", Prefix: []int{0}}}}}},
	},
	Generate: genUnits, Runs: 6, Seeds: []uint64{1},
	Model: expectSeedLog, Driver: driveSeedLog, Check: checkSeedLog,
	Calibrations: []goracle.Calibration[unitsHistory, []seedObs]{
		{Name: "seedless replay diverges", Case: "random constructions", Law: "seed-log", Corrupt: func(tr goracle.Trace[[]seedObs]) goracle.Trace[[]seedObs] {
			for i, u := range tr[3].Value {
				if strings.HasPrefix(u.Unit, "random seed: ") {
					tr[3].Value[i].ReplayMismatch = true
					break
				}
			}
			return tr
		}},
		{Name: "fixed unit logs", Case: "random constructions", Law: "seed-log",
			Corrupt: func(tr goracle.Trace[[]seedObs]) goracle.Trace[[]seedObs] {
				tr[3].Value[0].Logged = []string{"1"}
				return tr
			}}},
}

func TestSelfSeedLog(t *testing.T) { t.Parallel(); seedLog.Run(t) }

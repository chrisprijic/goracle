// This oracle owns how a failure is replayed: the replay command a failing
// unit prints, what that command and a path replay run, and how the replay
// environment fails a load. It owns run.go#Property.Run,
// run.go#example.describe, units.go#Property.units and config.go#Config.Parse.
//
//	failing unit                                      // → prints counterexample and "replay: go run .../cmd/goracle replay -case TOKEN"
//	ORACLE_REPLAY=TOKEN go test -run PATTERN          // → runs only that unit, from the counterexample, and fails the same way
//	ORACLE_SEED=R ORACLE_PATH=P ORACLE_PROPERTY=id ORACLE_UNIT='random seed: generated' // → runs one history, route fixed history
//	ORACLE_PATH=0 alone                               // → every property fails to load: PATH requires SEED
//	ORACLE_PATH of a generated property without UNIT  // → that property fails to load
//
// Why does the replay token carry the history and not just the seed? A seed
// replays a stream only while the generator and the shrinker stay the same.
// The token holds the counterexample itself, so it reruns the same history
// after either changes; the seed and path are the second route.
//
// The mechanism: the token, the witness of test, file, unit and history; the
// pattern, each level of the test name anchored and quoted; the selection,
// one unit chosen by PROPERTY, PATH and UNIT, the rest standing aside.
//
// Law replay (upstream replay): every failing campaign or fixed unit prints
// a counterexample and a replay command; run as the command runs it, the
// token runs exactly that unit, once, from the counterexample, on route fixed
// history, and fails with the same kind, law and checkpoint; a path replay of
// a failing random unit at its seed and path runs only that unit, one
// history, and reports the same counterexample. Law rerun (upstream rerun):
// the printed command is shell-safe text, and its pattern selects only that
// test when the name holds shell characters, extends another unit's name,
// or sits inside another suite. Law replay-config (upstream replay-config): a
// malformed replay environment fails the load with one of its errors, a
// custom prefix replaces ORACLE, and a selection that names no unit, a
// generated PATH without UNIT, or a UNIT on an enumerated property fails
// that property's load after its declaration errors.
//
// The driver runs the failing suite, then reruns the child exactly as
// goracle replay does: ORACLE_REPLAY, ORACLE_TARGET_FILE and the anchored
// pattern of the token's test. The model is judged for the verdicts.
//
// Limits: cmd/goracle replay itself is outside this oracle; the child runs
// the runtime half of it. A fixed unit whose failure is a drawn base replays
// by token only: its record names the fixed seed. Env errors are judged as an
// allowed set, without upstream's order.
package goracle_test

import (
	"encoding/base64"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

type replayHistory struct {
	Spec synthSpec
	Nest string
}

type replayObs struct {
	Unit, Kind, Law, Checkpoint, Example string
	Command                              string
	Ran                                  []string
	Histories                            int
}

var shellSafe = regexp.MustCompile(`^go run github\.com/chrisprijic/goracle/cmd/goracle replay -case [A-Za-z0-9_-]+$`)

// replayOf reruns one record the way goracle replay -case does.
func replayOf(h replayHistory, rec *childRecord) (childRun, error) {
	b, err := base64.RawURLEncoding.DecodeString(rec.Token)
	var w struct{ Test, File string }
	if err == nil {
		err = json.Unmarshal(b, &w)
	}
	if err != nil {
		return childRun{}, err
	}
	pattern := strings.Split(w.Test, "/")
	for i, part := range pattern {
		pattern[i] = "^" + regexp.QuoteMeta(part) + "$"
	}
	return runChild(childSuite{Specs: []synthSpec{h.Spec}, Nest: h.Nest, Run: strings.Join(pattern, "/"),
		Env: map[string]string{"ORACLE_REPLAY": rec.Token, "ORACLE_TARGET_FILE": w.File}})
}

func driveReplay(h replayHistory, r *goracle.Recorder[replayObs]) error {
	run, err := runChild(childSuite{Specs: []synthSpec{h.Spec}, Nest: h.Nest, Env: map[string]string{"ORACLE_SEED": "5"}})
	if err != nil {
		return err
	}
	for _, t := range run.units(h.Spec.ID) {
		rec := t.Record
		if rec == nil || rec.Kind == "" || rec.Route == "calibration" {
			continue
		}
		o := replayObs{Unit: rec.Unit, Kind: rec.Kind, Law: rec.Law, Checkpoint: rec.Checkpoint, Example: rec.History}
		for _, line := range t.Output {
			if cmd, ok := strings.CutPrefix(line, "replay: "); ok {
				o.Command = "unsafe: " + cmd
				if shellSafe.MatchString(cmd) {
					o.Command = "shell-safe"
				}
			}
		}
		r.Observe("failure", o)
		again, err := replayOf(h, rec)
		if err != nil {
			return err
		}
		r.Observe("token replay", observeReplay(again, h.Spec.ID))
		if strings.HasPrefix(rec.Unit, "random seed: ") {
			again, err = runChild(childSuite{Specs: []synthSpec{h.Spec}, Nest: h.Nest, Env: map[string]string{
				"ORACLE_SEED": "5", "ORACLE_PATH": rec.Path, "ORACLE_PROPERTY": h.Spec.ID, "ORACLE_UNIT": rec.Unit}})
			if err != nil {
				return err
			}
			r.Observe("path replay", observeReplay(again, h.Spec.ID))
		}
	}
	return nil
}

// observeReplay records which units ran and, for a lone one, its verdict.
func observeReplay(run childRun, id string) replayObs {
	var o replayObs
	for _, t := range run.units(id) {
		if t.Record != nil {
			o.Ran = append(o.Ran, t.Record.Unit+" via "+t.Record.Route)
			o.Unit, o.Kind, o.Law, o.Checkpoint, o.Example = t.Record.Unit, t.Record.Kind, t.Record.Law, t.Record.Checkpoint, t.Record.History
			o.Histories = t.Record.Histories
		}
	}
	return o
}

// expectReplay: every failure prints a shell-safe command; each replay runs
// that unit alone, once, on route fixed history, from the counterexample.
func expectReplay(h replayHistory, tr goracle.Trace[replayObs]) goracle.Trace[replayObs] {
	var want goracle.Trace[replayObs]
	var failure replayObs
	for _, o := range tr {
		w := o.Value
		if o.Checkpoint == "failure" {
			var cex []int
			_ = json.Unmarshal([]byte(w.Example), &cex)
			v := judged(h.Spec, cex, nil)
			w.Kind, w.Law, w.Checkpoint, w.Command = v.Kind, v.Law, v.Checkpoint, "shell-safe"
			failure = w
		} else {
			w = failure
			w.Command, w.Ran = "", []string{failure.Unit + " via fixed history"}
			// A history counts when it was judged: it passed or violated a law.
			if w.Kind == "violation" {
				w.Histories = 1
			}
		}
		want = append(want, goracle.Observation[replayObs]{Checkpoint: o.Checkpoint, Value: w})
	}
	return want
}

func replaySpec(cases ...synthCase) synthSpec {
	return synthSpec{ID: "r", Generated: true, Runs: 4, Seeds: []uint64{1}, Alphabet: []int{0, 3, 4}, Bases: 1, Cases: cases,
		Constructed: []synthBuild{{Name: "c", Prefix: []int{4}}}}
}

var replay = goracle.Property[replayHistory, replayObs]{
	ID: "self.replay",
	Law: goracle.Law{Name: "replay",
		Statement: "Every failing unit prints a counterexample and a shell-safe replay command; the token runs exactly that unit once from the counterexample on route fixed history and fails the same way; a path replay of a failing random unit runs only it and reports the same counterexample.",
		Authority: "docs/reference.md Replay and fuzzing; cmd/goracle/replay.go (the environment and pattern it sets); upstream laws replay and rerun",
		Limits:    "cmd/goracle replay itself is outside this oracle. A fixed unit's drawn-base failure replays by token only."},
	Owns: []string{"run.go#Property.Run", "run.go#example.describe", "units.go#Property.units"},
	Cases: []goracle.Case[replayHistory]{
		{Name: "campaign and fixed failures", History: replayHistory{Spec: replaySpec(synthCase{Name: "x", Items: []int{0, 3}})}},
		{Name: "shell characters beside an extension", History: replayHistory{Spec: replaySpec(
			synthCase{Name: `a$(b) 'c' "d" *?[x]`, Items: []int{4}}, synthCase{Name: "x", Items: []int{3}}, synthCase{Name: "x y", Items: []int{3}})}},
		{Name: "nested suite", History: replayHistory{Spec: replaySpec(synthCase{Name: "x", Items: []int{3, 6}}), Nest: "suite $HOME"}},
		{Name: "enumerated", History: replayHistory{Spec: synthSpec{ID: "r", Cases: []synthCase{{Name: "x", Items: []int{3}}, {Name: "x_y", Items: []int{4}}}}}},
	},
	Generate: func(t *goracle.Tape) replayHistory {
		s := replaySpec()
		s.Alphabet = [][]int{{0, 3}, {1, 4, 6}, {0, 1, 2, 3}}[t.Intn(3)]
		for i := range t.Intn(3) {
			s.Cases = append(s.Cases, synthCase{Name: []string{"x", "x y", "$x"}[i], Items: genItems(t, []int{0, 3, 4, 6})})
		}
		return replayHistory{Spec: s, Nest: []string{"", "outer"}[t.Intn(2)]}
	},
	Runs: 6, Seeds: []uint64{1},
	ModelWithTrace: expectReplay, Driver: driveReplay,
	Check: func(_ replayHistory, got, want goracle.Trace[replayObs]) *goracle.Violation {
		v := goracle.Exact(got, want)
		if v != nil {
			v.Law = "replay"
		}
		return v
	},
	Calibrations: []goracle.Calibration[replayHistory, replayObs]{
		{Name: "replay ran a neighbor", Case: "shell characters beside an extension", Law: "replay", Corrupt: func(tr goracle.Trace[replayObs]) goracle.Trace[replayObs] {
			tr[1].Value.Ran = append(tr[1].Value.Ran, "case: x y via fixed history")
			return tr
		}},
		{Name: "replay lost the law", Case: "campaign and fixed failures", Law: "replay", Corrupt: func(tr goracle.Trace[replayObs]) goracle.Trace[replayObs] {
			tr[1].Value.Law = "four"
			return tr
		}},
	},
}

func TestSelfReplay(t *testing.T) { t.Parallel(); replay.Run(t) }

// configHistory is one spec under a replay environment, with the child's
// configured prefix, registry and retired variables.
type configHistory struct {
	Spec     synthSpec
	Prefix   string
	Registry []string
	Retired  []string
	Env      map[string]string
}

type configObs struct {
	Load  string
	Units []string
}

// configWords names each load error by the words of its message.
func configWords(pre string) [][2]string {
	return [][2]string{
		{"retired", "retired replay variable"}, {"seed", pre + "SEED must be an integer"}, {"path-seed", pre + "PATH requires " + pre + "SEED"},
		{"path-form", pre + "PATH needs colon-separated"}, {"path-form", pre + "PATH segment out of range"}, {"path-property", pre + "PATH requires " + pre + "PROPERTY"},
		{"property-path", pre + "PROPERTY requires"}, {"unit-property", pre + "UNIT requires"}, {"unregistered", "unknown oracle property"},
		{"owns", "non-empty Owns"}, {"unit-missing", "generated replay PATH requires UNIT"}, {"unit-enumerated", "enumerated replay takes no UNIT"},
		{"unit-none", "replay selected 0 units"},
	}
}

func driveConfig(h configHistory, r *goracle.Recorder[configObs]) error {
	run, err := runChild(childSuite{Specs: []synthSpec{h.Spec}, Prefix: h.Prefix, Registry: h.Registry, Retired: h.Retired, Env: h.Env})
	if err != nil {
		return err
	}
	var o configObs
	if top := run.test("TestSelfRegistration"); top != nil && len(top.Output) > 0 {
		text := strings.Join(top.Output, " ")
		o.Load = text
		for _, w := range configWords(cmpOr(h.Prefix, "ORACLE") + "_") {
			if strings.Contains(text, w[1]) {
				o.Load = w[0]
				break
			}
		}
	}
	o.Units = run.unitList(h.Spec.ID)
	r.Observe("load", o)
	return nil
}

var pathForm = regexp.MustCompile(`^[0-9]{1,9}(:[0-9]{1,9})*$`)

// expectConfig applies the reference's replay rules to the environment: the
// errors that apply, joined by "|", or the units that run.
func expectConfig(h configHistory) goracle.Trace[configObs] {
	pre := cmpOr(h.Prefix, "ORACLE") + "_"
	seed, hasSeed := h.Env[pre+"SEED"]
	path, hasPath := h.Env[pre+"PATH"]
	prop, hasProp := h.Env[pre+"PROPERTY"]
	unit, hasUnit := h.Env[pre+"UNIT"]
	var errs []string
	add := func(cond bool, class string) {
		if cond {
			errs = append(errs, class)
		}
	}
	for _, k := range h.Retired {
		_, set := h.Env[k]
		add(set, "retired")
	}
	add(hasSeed && !regexp.MustCompile(`^-?[0-9]+$`).MatchString(seed), "seed")
	add(hasPath && !hasSeed, "path-seed")
	add(hasPath && !pathForm.MatchString(path), "path-form")
	add(hasPath && strings.TrimSpace(prop) == "", "path-property")
	add(hasProp && !hasPath, "property-path")
	add(hasUnit && (!hasProp || unit == ""), "unit-property")
	add(hasProp && h.Registry != nil && !strings.Contains(" "+strings.Join(h.Registry, " ")+" ", " "+prop+" "), "unregistered")
	s := h.Spec
	units := unitNames(s)
	switch {
	case len(errs) > 0:
		units = nil
	case s.NoOwns:
		// A declaration error fails the load whatever the selection.
		errs, units = []string{"owns"}, nil
	case hasProp && prop != s.ID:
		units = nil // another property is replayed; this one stands aside
	case hasProp && s.Generated && !hasUnit:
		errs, units = []string{"unit-missing"}, nil
	case hasProp && !s.Generated && hasUnit:
		errs, units = []string{"unit-enumerated"}, nil
	case hasProp:
		index := path
		index, _, _ = strings.Cut(index, ":")
		var chosen []string
		for _, u := range units {
			if !s.Generated && u == "case: "+caseNameAt(s, index) || s.Generated && u == unit && !strings.HasPrefix(u, "fixed history") &&
				(strings.HasPrefix(u, "random seed: ") || strings.HasPrefix(u, "fixed seed "+seed+": ")) {
				chosen = append(chosen, u)
			}
		}
		units = chosen
		if len(units) == 0 {
			errs = []string{"unit-none"}
		}
	}
	return goracle.Trace[configObs]{{Checkpoint: "load", Value: configObs{Load: strings.Join(errs, "|"), Units: units}}}
}

func caseNameAt(s synthSpec, index string) string {
	for i, c := range s.Cases {
		if index == strconv.Itoa(i) {
			return caseName(c)
		}
	}
	return "\x00"
}

func genConfig(t *goracle.Tape) configHistory {
	s := synthSpec{ID: "c", NoOwns: t.Intn(5) == 0, Cases: []synthCase{{Name: "a", Items: []int{0}}, {Name: "b", Items: []int{1}}}}
	if t.Bool() {
		s.Generated, s.Runs, s.Alphabet, s.Seeds = true, 1, []int{0}, []uint64{5}
	}
	h := configHistory{Spec: s, Prefix: []string{"", "SYNTH_ORACLE"}[t.Intn(2)], Env: map[string]string{}}
	pre := cmpOr(h.Prefix, "ORACLE") + "_"
	pick := func(key string, values ...string) {
		if v := values[t.Intn(len(values))]; v != "-" {
			h.Env[pre+key] = v
		}
	}
	pick("SEED", "-", "5", "5", "x")
	pick("PATH", "-", "0", "0", "1", "0:a", "")
	pick("PROPERTY", "-", "c", "c", "other", " ")
	pick("UNIT", "-", "-", "random seed: generated", "fixed seed 5: generated", "missing", "")
	if t.Intn(4) == 0 {
		h.Registry = []string{"c", "other"}[:1+t.Intn(2)]
	}
	if t.Intn(4) == 0 {
		h.Retired, h.Env["LEGACY_SEED"] = []string{"LEGACY_SEED"}, "1"
	}
	return h
}

func cfg(s synthSpec, env ...string) configHistory {
	h := configHistory{Spec: s, Env: map[string]string{}}
	for i := 0; i+1 < len(env); i += 2 {
		h.Env[env[i]] = env[i+1]
	}
	return h
}

var cfgSpec = synthSpec{ID: "c", Generated: true, Runs: 1, Alphabet: []int{0}, Seeds: []uint64{5}, Cases: []synthCase{{Name: "a", Items: []int{0}}}}

var replayConfig = goracle.Property[configHistory, configObs]{
	ID: "self.replay-config",
	Law: goracle.Law{Name: "replay-config",
		Statement: "A malformed replay environment fails the load with one of its errors; a custom prefix replaces ORACLE; a PROPERTY of another property stands this one aside; a selection naming no unit, a generated PATH without UNIT, or a UNIT on an enumerated property fails the load after the property's declaration errors.",
		Authority: "docs/reference.md Replay and fuzzing (the variable table); config.go Config doc; upstream law replay-config",
		Limits:    "No error order among environment faults: goracle documents none, so Check accepts any applicable error."},
	Owns: []string{"config.go#Config.Parse", "config.go#configFor", "units.go#Property.units"},
	Cases: []goracle.Case[configHistory]{
		{Name: "path without seed", History: cfg(cfgSpec, "ORACLE_PATH", "0")},
		{Name: "property without path", History: cfg(cfgSpec, "ORACLE_PROPERTY", "c")},
		{Name: "generated path without unit", History: cfg(cfgSpec, "ORACLE_SEED", "5", "ORACLE_PATH", "0", "ORACLE_PROPERTY", "c")},
		{Name: "unit names no unit", History: cfg(cfgSpec, "ORACLE_SEED", "5", "ORACLE_PATH", "0", "ORACLE_PROPERTY", "c", "ORACLE_UNIT", "missing")},
		{Name: "unit selects a random unit", History: func() configHistory {
			h := cfg(cfgSpec, "SYNTH_ORACLE_SEED", "5", "SYNTH_ORACLE_PATH", "0", "SYNTH_ORACLE_PROPERTY", "c", "SYNTH_ORACLE_UNIT", "random seed: generated")
			h.Prefix = "SYNTH_ORACLE"
			return h
		}()},
		{Name: "declaration error first", History: func() configHistory {
			s := cfgSpec
			s.NoOwns = true
			return cfg(s, "ORACLE_SEED", "5", "ORACLE_PATH", "0", "ORACLE_PROPERTY", "c")
		}()},
		{Name: "unit on enumerated", History: cfg(synthSpec{ID: "c", Cases: []synthCase{{Name: "a", Items: []int{0}}}}, "ORACLE_SEED", "5", "ORACLE_PATH", "0", "ORACLE_PROPERTY", "c", "ORACLE_UNIT", "random seed: generated")},
		{Name: "declaration error while another replays", History: func() configHistory {
			s := cfgSpec
			s.NoOwns = true
			return cfg(s, "ORACLE_SEED", "5", "ORACLE_PATH", "0", "ORACLE_PROPERTY", "other", "ORACLE_UNIT", "random seed: generated")
		}()},
		{Name: "another property stands aside", History: cfg(cfgSpec, "ORACLE_SEED", "5", "ORACLE_PATH", "0", "ORACLE_PROPERTY", "other", "ORACLE_UNIT", "random seed: generated")},
	},
	Generate: genConfig, Runs: 30, Seeds: []uint64{1},
	Model: expectConfig, Driver: driveConfig,
	Check: func(_ configHistory, got, want goracle.Trace[configObs]) *goracle.Violation {
		if len(got) == 1 && len(want) == 1 && strings.Contains("|"+want[0].Value.Load+"|", "|"+got[0].Value.Load+"|") {
			got[0].Value.Load = want[0].Value.Load
		}
		v := goracle.Exact(got, want)
		if v != nil {
			v.Law = "replay-config"
		}
		return v
	},
	Calibrations: []goracle.Calibration[configHistory, configObs]{{Name: "selection loaded", Case: "generated path without unit", Law: "replay-config",
		Corrupt: func(tr goracle.Trace[configObs]) goracle.Trace[configObs] {
			tr[0].Value = configObs{Units: []string{"random seed: generated"}}
			return tr
		}}},
}

func TestSelfReplayConfig(t *testing.T) { t.Parallel(); replayConfig.Run(t) }

package goracle

import (
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/internal/data"
	"github.com/chrisprijic/goracle/internal/evidence"
	"go.ymotongpoo.com/pbt"
)

// leaves names the test that each driver call could reach.
type leaves map[string]bool

func (l leaves) drive(n int, r *Recorder[int]) error {
	switch {
	case r.t == nil:
		l["no test"] = true
	case r.t.Context().Err() != nil:
		l["finished "+r.t.Name()] = true
	default:
		l[r.t.Name()] = true
	}
	Probe(r.Context(), "leaf#positive", n > 0)
	if n > 0 {
		r.Reach("positive")
	}
	r.Observe("value", n)
	return nil
}

func (l leaves) property(id string) Property[int, int] {
	return Property[int, int]{
		ID: id, Law: Law{Name: "identity"}, Owns: []string{"leaf.go"}, Measured: []string{"positive"},
		Model:  func(n int) Trace[int] { return Trace[int]{{"value", n}} },
		Driver: l.drive,
	}
}

func (l leaves) calibrations() []Calibration[int, int] {
	return []Calibration[int, int]{
		{Name: "corrupt", Case: "zero", Law: "identity", Corrupt: func(tr Trace[int]) Trace[int] { tr[0].Value++; return tr }},
		{Name: "mutant", Law: "identity", Driver: func(n int, r *Recorder[int]) error { return l.drive(n+1, r) }},
	}
}

var zeroCase = []Case[int]{{Name: "zero"}}

// Each route returns the subtests of t whose drivers must run. No driver may
// run anywhere else. A route with env or output needs its own process.
var leafRoutes = []struct {
	name, output string
	env          []string
	run          func(*testing.T, leaves) []string
}{
	{name: "evaluate", run: func(t *testing.T, l leaves) []string {
		if err := l.property("evaluate").Evaluate(t, 1); err != nil {
			t.Error(err)
		}
		return []string{""}
	}},
	{name: "enumerated", run: func(t *testing.T, l leaves) []string {
		p := l.property("enumerated")
		p.Cases, p.Calibrations = append(zeroCase, Case[int]{Name: "one", History: 1}), l.calibrations()
		p.Run(t)
		return under(p.ID, "case: zero", "case: one", "calibration: corrupt", "calibration: mutant", "calibration: determinism")
	}},
	{name: "generated", run: func(t *testing.T, l leaves) []string {
		p := l.property("generated")
		p.Cases, p.Calibrations = zeroCase, l.calibrations()
		p.Generate, p.Runs, p.Seeds = func(tape *Tape) int { return tape.Intn(2) }, 2, []uint64{7}
		p.Constructed = []Construction[int]{{Name: "one", Build: func(int) int { return 1 }, Enters: []string{"positive"}}}
		p.Probes = map[string]string{"positive": "leaf#positive"}
		p.ProbeHistories = map[string]ProbeCases{"positive": {NotEntered: "zero"}}
		p.Predict = func(n int) map[string]bool { return map[string]bool{"positive": n > 0} }
		p.Run(t)
		return under(p.ID, "fixed history: zero", "fixed seed 7: generated", "fixed seed 7: one", "random seed: generated", "random seed: one",
			"calibration: corrupt", "calibration: mutant", "calibration: probe positive forced true", "calibration: probe positive forced false",
			"calibration: determinism: fixed history: zero", "calibration: determinism: constructed history: one",
			"calibration: determinism: generated 0", "calibration: determinism: generated 1", "calibration: determinism: generated 2")
	}},
	{name: "resolved", run: func(t *testing.T, l leaves) []string {
		p := l.property("resolved")
		p.Cases, p.Model, p.Driver = zeroCase, nil, nil
		p.Resolve = func(n int) Plan[int] {
			return Plan[int]{
				Driver: func(r *Recorder[int]) error { return l.drive(n, r) },
				Model:  func(Trace[int]) Trace[int] { return Trace[int]{{"value", n}} },
			}
		}
		p.Run(t)
		return under(p.ID, "case: zero", "calibration: determinism")
	}},
	{name: "discovery", run: func(t *testing.T, l leaves) []string {
		p := l.property("discovery")
		p.Histories = Histories[int]{Fixed: zeroCase, Arbitrary: pbt.Just(1), Runs: 2, FixedSeeds: []uint64{42}}
		p.Run(t)
		return under(p.ID, "case: zero", "calibration: determinism", "discovery/fixed seed 42", "discovery/random seed")
	}},
	{name: "reach", run: func(t *testing.T, l leaves) []string {
		p := l.property("reach")
		p.Cases = zeroCase
		dir := t.TempDir()
		selected, err := json.Marshal(under(t.Name()+"/"+p.ID, "reach"))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "selected"), selected, 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv(evidence.Dir, dir)
		p.Run(t)
		return under(p.ID, "reach")
	}},
	{name: "witness", run: func(t *testing.T, l leaves) []string {
		p := l.property("witness")
		p.Cases = zeroCase
		history := 1
		b, err := data.Encode(&history)
		if err != nil {
			t.Fatal(err)
		}
		leaf := under(t.Name()+"/"+p.ID, "case: zero")[0]
		t.Setenv(evidence.Replay, evidence.Witness{Version: 1, Test: leaf, Property: p.ID, History: b}.Token())
		p.Run(t)
		return under(p.ID, "case: zero")
	}},
	{name: "calibration replay", env: []string{"GORACLE_PROPERTY=replayed", "GORACLE_PATH=0", "GORACLE_SEED=1", "GORACLE_CALIBRATION=corrupt"},
		run: func(t *testing.T, l leaves) []string {
			p := l.property("replayed")
			p.Cases, p.Calibrations = zeroCase, l.calibrations()
			p.Run(t)
			return under(p.ID, "case: zero")
		}},
	{name: "shrinking", output: "counterexample: 3", run: func(t *testing.T, l leaves) []string {
		p := l.property("shrinking")
		p.Model = func(n int) Trace[int] { return Trace[int]{{"value", min(n, 2)}} }
		p.Cases = []Case[int]{{Name: "five", History: 5}}
		p.Generate, p.Runs = func(tape *Tape) int { return tape.Intn(2) }, 1
		p.Shrink = func(n int) []int { return []int{n - 1} }
		p.Run(t)
		return under(p.ID, "fixed history: five", "random seed: generated", "calibration: determinism: fixed history: five",
			"calibration: determinism: generated 0", "calibration: determinism: generated 1", "calibration: determinism: generated 2")
	}},
}

func under(parent string, names ...string) []string {
	out := make([]string, len(names))
	for i, name := range names {
		out[i] = strings.ReplaceAll(strings.TrimSuffix(parent+"/"+name, "/"), " ", "_")
	}
	return out
}

const (
	leafRoute = "GORACLE_LEAF_ROUTE"
	leafHeld  = "every driver ran under its own running subtest"
)

func TestDriverReachesRunningLeaf(t *testing.T) {
	check := func(t *testing.T, run func(*testing.T, leaves) []string) {
		l := leaves{}
		want := under(t.Name(), run(t, l)...)
		slices.Sort(want)
		if got := slices.Sorted(maps.Keys(l)); !slices.Equal(got, want) {
			t.Errorf("drivers ran under %q, want %q", got, want)
			return
		}
		t.Log(leafHeld)
	}
	for _, route := range leafRoutes {
		isolated := route.env != nil || route.output != ""
		if child := os.Getenv(leafRoute); child != "" {
			if child == route.name {
				check(t, route.run)
			}
			continue
		}
		t.Run(route.name, func(t *testing.T) {
			if !isolated {
				check(t, route.run)
				return
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestDriverReachesRunningLeaf$", "-test.v")
			cmd.Env = append(append(os.Environ(), leafRoute+"="+route.name), route.env...)
			out, err := cmd.CombinedOutput()
			if (err == nil) != (route.output == "") || !strings.Contains(string(out), route.output) || !strings.Contains(string(out), leafHeld) {
				t.Errorf("%v\n%s", err, out)
			}
		})
	}
}

func FuzzDriverReachesRunningLeaf(f *testing.F) {
	l, target := leaves{}, f.Name()
	p := l.property("fuzzed")
	p.Driver = func(n int, r *Recorder[int]) error {
		err := l.drive(n, r)
		for name := range l {
			// A fuzz worker names the test of each input after the target.
			if name != target && !strings.HasPrefix(name, target+"/") {
				return fmt.Errorf("driver ran under %q, want the running test of one %s input", name, target)
			}
		}
		return err
	}
	p.Generate, p.Runs = func(tape *Tape) int { return tape.Intn(2) }, 1
	p.Fuzz(f)
	// With -fuzz, the drivers run in worker processes.
	if len(l) == 0 && flag.Lookup("test.fuzz").Value.String() == "" {
		f.Error("no driver ran")
	}
}

// This file holds the independent model of the synthetic language that the
// self*_oracle_test.go properties share. It owns no law and calls no
// production code: it predicts, from a synthetic spec alone, the verdict of
// one history and the names of the units Property.Run registers.
//
//	judged(spec, []int{1, 3})        // → violation of law "three" at "item 1"
//	judged(spec, []int{6, 3})        // → driver error: the stop comes first
//	judged(clocked, []int{3, 7})     // → law "three": recorded before the spin
//	unitNames(generated)             // → fixed history, fixed seed, random seed, calibration units
//
// Why does [6, 3] fail as a driver error and [3, 6] as law "three"? The
// reference: a driver error cuts the expected trace to the recorded length,
// and a violation at a recorded checkpoint takes precedence. The 3 after a
// stop is never recorded.
//
// The verdict order follows docs/reference.md and the Property comments: a
// data error, then a model that panics, then the first recorded violation,
// then the stop (law "bounded clock" for a spin, a driver error for a 6),
// then reach agreement, then an undeclared state, then a missed state. The
// unit grammar follows the upstream registration law as the README and the
// reference name the units: "fixed seed 42: generated", "random seed:
// exhaust", one calibration test each, and determinism checks.
//
// Limits: the model knows only the synthetic language below.
package goracle_test

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/chrisprijic/goracle"
)

// outcome is one test's verdict as its evidence record reports it.
type outcome struct{ Kind, Law, Checkpoint string }

func index(h []int, v int) int {
	if i := slices.Index(h, v); i >= 0 {
		return i
	}
	return len(h)
}

// stops returns where the driver stops (the first 6) and where the recorded
// trace ends (the first stop, or the first spin on a clocked spec).
func stops(s synthSpec, h []int) (six, cut int) {
	six = index(h, 6)
	cut = six
	if s.Clock {
		cut = min(cut, index(h[:six], 7))
	}
	return six, cut
}

// reached is the set of states a history enters: "saw-k" for each recorded
// k the spec reaches, with a probe-bound saw-0 taken from the probe alone.
func reached(s synthSpec, h []int) map[string]bool {
	six, _ := stops(s, h)
	states := map[string]bool{}
	for _, v := range h[:six] {
		if slices.Contains(s.Reaches, v) {
			states[fmt.Sprintf("saw-%d", v)] = true
		}
	}
	if s.Probe != "" {
		delete(states, "saw-0")
		if (s.Probe == "agree" || s.Probe == "late") && holds(h, 0) {
			states["saw-0"] = true
		}
	}
	return states
}

func declared(s synthSpec, state string) bool {
	return slices.Contains(s.States, state) || slices.Contains(s.Measured, state)
}

// judged predicts the verdict of one history that must enter enters.
func judged(s synthSpec, h []int, enters []string) outcome {
	six, cut := stops(s, h)
	if s.Bad != "" && holds(h[:six], 1) {
		return outcome{Kind: "data"}
	}
	if s.Strict && cut < len(h) {
		return outcome{Kind: "model"}
	}
	for k, v := range h[:cut] {
		if v == 3 || v == 4 {
			return outcome{"violation", map[int]string{3: "three", 4: "four"}[v], fmt.Sprintf("item %d", k)}
		}
	}
	if cut < six {
		return outcome{"violation", "bounded clock", "clock"}
	}
	if six < len(h) {
		return outcome{Kind: "driver"}
	}
	if s.Probe != "" && holds(h, 0) != reached(s, h)["saw-0"] {
		return outcome{"violation", "reach agreement", "states"}
	}
	states := reached(s, h)
	for _, state := range slices.Sorted(mapsKeys(states)) {
		if !declared(s, state) {
			return outcome{Kind: "reach"}
		}
	}
	for _, e := range enters {
		if !states[e] {
			return outcome{Kind: "reach"}
		}
	}
	return outcome{}
}

func mapsKeys(m map[string]bool) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// caseName is the name a case registers under: its own, or for an unnamed
// enumerated case the data display of its history (reference: "Unnamed
// enumerated cases use the displayed history").
func caseName(c synthCase) string {
	if c.Name != "" {
		return c.Name
	}
	return mustJSON(c.Items)
}

// unitNames predicts the units Run registers for a loadable spec, in order.
func unitNames(s synthSpec) []string {
	var out []string
	kind := "case: "
	if s.Generated {
		kind = "fixed history: "
	}
	for _, c := range s.Cases {
		out = append(out, kind+caseName(c))
	}
	if s.Generated {
		campaign := func(prefix string) {
			for _, b := range s.Constructed {
				out = append(out, prefix+b.Name)
			}
			out = append(out, prefix+"generated")
		}
		for _, seed := range s.Seeds {
			campaign(fmt.Sprintf("fixed seed %d: ", seed))
		}
		campaign("random seed: ")
	} else if len(s.States)+len(s.Measured) > 0 {
		out = append(out, "reach")
	}
	for _, c := range s.Calibrations {
		out = append(out, "calibration: "+c.Name)
	}
	if s.Probe != "" {
		out = append(out, "calibration: probe saw-0 forced false", "calibration: probe saw-0 forced true")
	}
	if !s.Generated {
		return append(out, "calibration: determinism")
	}
	for _, c := range s.Cases {
		out = append(out, "calibration: determinism: fixed history: "+caseName(c))
	}
	for _, b := range s.Constructed {
		out = append(out, "calibration: determinism: constructed history: "+b.Name)
	}
	return append(out, "calibration: determinism: generated 0", "calibration: determinism: generated 1", "calibration: determinism: generated 2")
}

// genItems draws one history of one to three items from alphabet.
func genItems(t *goracle.Tape, alphabet []int) []int {
	h := make([]int, 1+t.Intn(3))
	for i := range h {
		h[i] = alphabet[t.Intn(len(alphabet))]
	}
	return h
}

// genSpec draws a loadable synthetic spec over alphabet.
func genSpec(t *goracle.Tape, id string, alphabet []int) synthSpec {
	s := synthSpec{ID: id, Generated: t.Bool(), Alphabet: alphabet, Measured: []string{"saw-0", "saw-1", "saw-2"}}
	n := t.Intn(3)
	if !s.Generated {
		n++
	}
	for i := range n {
		c := synthCase{Name: fmt.Sprintf("f%d", i), Items: genItems(t, alphabet)}
		if !s.Generated && t.Bool() {
			c.Name = ""
			c.Items = append(c.Items[:0:0], i, 5)[:1+i%2]
		}
		s.Cases = append(s.Cases, c)
	}
	if !s.Generated {
		return s
	}
	for _, seed := range []uint64{1, 2, 7} {
		if t.Bool() {
			s.Seeds = append(s.Seeds, seed)
		}
	}
	s.Runs = 1 + t.Intn(4)
	for i := range t.Intn(3) {
		s.Constructed = append(s.Constructed, synthBuild{Name: fmt.Sprintf("c%d", i), Prefix: genItems(t, alphabet)[:1]})
	}
	s.Bases = []int{0, 1, 2}[t.Intn(3)]
	s.Drawn = t.Intn(2)
	return s
}

// shrinkCandidates drops one item, then lowers one item by one.
func shrinkCandidates(h []int) [][]int {
	var out [][]int
	for i := range h {
		if len(h) > 1 {
			out = append(out, slices.Delete(slices.Clone(h), i, i+1))
		}
	}
	for i, v := range h {
		if v > 0 {
			next := slices.Clone(h)
			next[i] = v - 1
			out = append(out, next)
		}
	}
	return out
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

package goracle

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// recorded is one unit as upstream decided it, or as the Go runner decides
// it. testdata/upstream/README.md describes the fields.
type recorded struct {
	Property, Unit, Result, Kind, Law, Checkpoint string
	History                                       json.RawMessage
	// Chance lists the recorded fields that the random stream or the
	// shrinker decided, which a Go port is not held to.
	Chance []string
}

type scenario struct {
	ID    string
	Units []recorded
	Share *struct {
		Property string
		Found    int
	}
}

// difference is one field of one unit that differs from the recording.
type difference struct{ property, unit, field, got string }

// accepted are the differences from the recording that the Go runner keeps
// on purpose, each with its reason.
var accepted = map[difference]string{
	{"D", "0", "result", "unfinished"}:     "Go cannot stop a driver at its Timeout, so go test -timeout ends the process while the unit waits",
	{"D", "0", "kind", ""}:                 "the same",
	{"D", "determinism", "result", "none"}: "the same: the process ended before the unit started",
	{"D", "determinism", "kind", ""}:       "the same",
}

// waiting names, for each recorded scenario that has no Go port yet, the
// runner feature it waits for.
var waiting = map[string]string{
	"C0":    "generated campaigns",
	"C":     "generated campaigns",
	"M":     "generated campaigns and shrinking",
	"A":     "generated campaigns and shrinking",
	"K":     "generated campaigns and shrinking",
	"I":     "calibrations",
	"dr":    "constructed histories and replay",
	"PRIM":  "constructed histories",
	"BUILT": "constructed histories",
	"FIX":   "fixed histories",
	"CAL":   "calibrations",
	"LAWS":  "generated campaigns and shrinking",
	"STRAY": "generated campaigns and shrinking",
	"PROBE": "probe controls",
}

// waitingProperties names properties of ported scenarios that wait, with
// the runner feature each waits for.
var waitingProperties = map[string]string{
	"R":     "generated campaigns",
	"MODEL": "generated campaigns",
}

// ended are the scenarios whose port go test -timeout ends, each run in a
// child of its own.
var ended = map[string]bool{"D": true}

// TestUpstream runs testdata/ports, the Go half of every ported scenario,
// in a child go test, and compares each unit with upstream's recording.
// The run seed is upstream's recorded one, so every random unit draws the
// same histories on every run.
func TestUpstream(t *testing.T) {
	b, err := os.ReadFile("testdata/upstream/recorded.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		RunSeed   uint64
		Scenarios []scenario
	}
	if err := json.Unmarshal(b, &file); err != nil {
		t.Fatal(err)
	}
	var ported, timed []string
	for _, s := range file.Scenarios {
		if _, ok := waiting[s.ID]; !ok {
			if ended[s.ID] {
				timed = append(timed, s.ID)
			} else {
				ported = append(ported, s.ID)
			}
		}
	}
	runs := make(map[string]map[string]*childUnit)
	var mu sync.Mutex
	var wg sync.WaitGroup
	groups := [][]string{ported}
	for _, id := range timed {
		groups = append(groups, []string{id})
	}
	for _, ids := range groups {
		wg.Go(func() {
			args := []string{"-run", "^Test_(?:" + strings.Join(ids, "|") + ")$"}
			if ended[ids[0]] {
				args = append(args, "-timeout", "3s")
			}
			units := runPorts(t, args, "GORACLE_SEED="+strconv.FormatUint(file.RunSeed, 10))
			mu.Lock()
			defer mu.Unlock()
			for _, id := range ids {
				runs[id] = units
			}
		})
	}
	wg.Wait()
	waited := make(map[string]bool)
	occurred := make(map[difference]bool)
	for _, s := range file.Scenarios {
		units, ok := runs[s.ID]
		if !ok {
			continue
		}
		t.Run(s.ID, func(t *testing.T) {
			compare(t, s, units, waited, occurred)
		})
	}
	for d, reason := range accepted {
		if !occurred[d] {
			t.Errorf("the accepted difference %+v (%s) no longer occurs; remove it", d, reason)
		}
	}
	for id := range waiting {
		if !slices.ContainsFunc(file.Scenarios, func(s scenario) bool { return s.ID == id }) {
			t.Errorf("waiting scenario %s is not in the recording", id)
		}
	}
	for property := range waitingProperties {
		if !waited[property] {
			t.Errorf("waiting property %s is not in the recording", property)
		}
	}
}

// compare checks the Go units of scenario s against the recording: the
// same units in the same order, and the same fields where a field is not
// chance.
func compare(t *testing.T, s scenario, units map[string]*childUnit, waited map[string]bool, occurred map[difference]bool) {
	prefix := "Test_" + s.ID + "/"
	seen := make(map[string]bool)
	order := -1
	for _, w := range s.Units {
		name := prefix + final(w.Property) + "/" + final(w.Unit)
		seen[name] = true
		if _, ok := waitingProperties[w.Property]; ok {
			waited[w.Property] = true
			if units[name] != nil {
				t.Errorf("%s ran, but its property waits; remove it from waitingProperties", name)
			}
			continue
		}
		g := recorded{Property: w.Property, Unit: w.Unit, Result: "none"}
		if c := units[name]; c != nil {
			if c.order < order {
				t.Errorf("%s: %s ran out of upstream's order", w.Property, w.Unit)
			}
			order = c.order
			g = c.outcome(w)
		}
		for _, f := range []struct{ name, got, want string }{
			{"result", g.Result, w.Result},
			{"kind", g.Kind, w.Kind},
			{"law", g.Law, w.Law},
			{"checkpoint", g.Checkpoint, w.Checkpoint},
			{"history", string(g.History), string(w.History)},
		} {
			if f.got == f.want || slices.Contains(w.Chance, f.name) {
				continue
			}
			d := difference{w.Property, w.Unit, f.name, f.got}
			if _, ok := accepted[d]; ok {
				occurred[d] = true
				continue
			}
			t.Errorf("%s: %s: %s is %q, upstream %q", w.Property, w.Unit, f.name, f.got, f.want)
		}
	}
	share := 0
	for name, c := range units {
		if !strings.HasPrefix(name, prefix) || strings.Count(name, "/") != 2 || seen[name] {
			continue
		}
		property := name[len(prefix):strings.LastIndexByte(name, '/')]
		if s.Share == nil || property != final(s.Share.Property) {
			t.Errorf("%s ran, but upstream has no such unit", name)
		} else if strings.Contains(name, "/fixed_seed_") && c.result == "fail" {
			share++
		}
	}
	// Two shares of 1,000 campaigns differ by less than 7 points unless the
	// draws are biased differently: the standard error of their difference
	// is about 2.2 points.
	if s.Share != nil && (share-s.Share.Found > 70 || s.Share.Found-share > 70) {
		t.Errorf("%d of 1,000 campaigns found the bug, upstream %d", share, s.Share.Found)
	}
}

// childUnit is one unit's subtest in the child run.
type childUnit struct {
	order  int
	result string
	text   string
}

var (
	violated       = regexp.MustCompile(`violated at checkpoint "([^"]*)"(?: \(law: ([^)]*)\))?\.`)
	counterexample = regexp.MustCompile(`(?m)Counterexample: (.*)$`)
)

// outcome reads the unit's failure text as the recording reads upstream's
// message: the first rule that matches its decisive error gives the kind.
func (c *childUnit) outcome(w recorded) recorded {
	g := recorded{Property: w.Property, Unit: w.Unit, Result: c.result}
	if c.result != "fail" {
		return g
	}
	text := c.text
	for _, cut := range []string{"Original failure:", "Rejected reduction", "Rerun", "Replay"} {
		if i := strings.Index(text, cut); i >= 0 {
			text = text[:i]
		}
	}
	if m := counterexample.FindStringSubmatch(text); m != nil {
		g.History = json.RawMessage(m[1])
	}
	switch m := violated.FindStringSubmatch(text); {
	case strings.Contains(text, "did not finish within its Timeout"):
		g.Kind = "timeout"
	case m != nil:
		g.Kind, g.Checkpoint, g.Law = "law", m[1], m[2]
		if g.Law == "" {
			g.Law = m[1]
		}
	case strings.Contains(text, "the model panicked on a trace"):
		g.Kind = "model"
	case strings.Contains(text, "is not data"):
		g.Kind = "data"
	case strings.Contains(text, "which the property does not declare"):
		g.Kind = "undeclared"
	case strings.Contains(text, "no enumerated history entered"):
		g.Kind = "enumerated-reach"
	case strings.Contains(text, "fixed history: ") && strings.Contains(text, "did not enter"):
		g.Kind = "fixed-reach"
	case strings.Contains(text, "did not enter"):
		g.Kind = "constructed-reach"
	case strings.Contains(text, "two runs of"):
		g.Kind = "determinism"
	default:
		g.Kind = "setup"
	}
	return g
}

// runPorts runs testdata/ports with args and returns each subtest by name.
func runPorts(t *testing.T, args []string, env ...string) map[string]*childUnit {
	cmd := exec.Command("go", append(append([]string{"test", "-count=1", "-json"}, args...), "./testdata/ports")...)
	cmd.Env = append(slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "GORACLE_") }), env...)
	out, _ := cmd.Output()
	units := make(map[string]*childUnit)
	lines := bufio.NewScanner(bytes.NewReader(out))
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		var e struct{ Action, Test, Output string }
		if json.Unmarshal(lines.Bytes(), &e) != nil || e.Test == "" {
			continue
		}
		u := units[e.Test]
		if u == nil {
			u = &childUnit{order: len(units), result: "unfinished"}
			units[e.Test] = u
		}
		switch e.Action {
		case "output":
			u.text += e.Output
		case "pass", "fail", "skip":
			u.result = e.Action
		}
	}
	if len(units) == 0 {
		t.Fatalf("go test %s ran nothing:\n%s", strings.Join(args, " "), out)
	}
	return units
}

package goracle

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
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
	// Message and Cause are upstream's failure text, which a sentinel
	// reads.
	Message []string
	Cause   string
	// Chance lists the recorded fields that the random stream or the
	// shrinker decided, which a Go port is not held to.
	Chance []string
}

type scenario struct {
	ID    string
	Units []recorded
	Share *struct {
		Property         string
		Campaigns, Found int
	}
	// Replays run the Replay line of the failing unit Of: as printed, then
	// with SEED set to the unit's own fixed seed, Env.Seed.
	Replays []struct {
		Of    string
		Env   struct{ Seed uint64 }
		Units []recorded
	}
	// replay numbers a replay's comparison, which names its units
	// "replay <n>: <unit>"; zero for the scenario's own run.
	replay int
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
	{"STRAY", "fixed seed 1: c", "kind", "law"}: "a shrink keeps the first failure's kind, and an undeclared state is a kind of its own, " +
		"so the smaller history that enters stray is a rejected reduction and the unit stays at 777 under law l",
	{"STRAY", "fixed seed 1: c", "law", "l"}:        "the same",
	{"STRAY", "fixed seed 1: c", "checkpoint", "a"}: "the same",
	{"STRAY", "fixed seed 1: c", "history", "777"}:  "the same",
	{"STRAY", "random seed: c", "kind", "law"}:      "the same",
	{"STRAY", "random seed: c", "law", "l"}:         "the same",
	{"STRAY", "random seed: c", "checkpoint", "a"}:  "the same",
	{"STRAY", "random seed: c", "history", "777"}:   "the same",
	{"dr", "replay 2: random seed: c", "history", "209"}: "the replay at the unit's own seed walks the path through bases drawn from another stream, " +
		"so the failing history it reaches depends on the random stream",
}

// waiting names, for each recorded scenario that has no Go port yet, the
// runner feature it waits for.
var waiting = map[string]string{
	"I":     "calibrations",
	"PROBE": "probe controls",
}

// ended are the scenarios whose port go test -timeout ends, each run in a
// child of its own.
var ended = map[string]bool{"D": true}

// shapes hold, for the scenarios whose counterexamples are chance, the
// shape that every counterexample upstream reaches has.
var shapes = map[string]func(g recorded) bool{
	// One element of 10 and four of 0, in any order.
	"A": func(g recorded) bool {
		return slices.Equal(slices.Sorted(slices.Values(ints(g.History))), []int{0, 0, 0, 0, 10})
	},
	// [100] or [100,0], failing at the first step.
	"K": func(g recorded) bool {
		h := ints(g.History)
		return g.Checkpoint == "step 0" && (slices.Equal(h, []int{100}) || slices.Equal(h, []int{100, 0}))
	},
}

func ints(history json.RawMessage) []int {
	var h []int
	_ = json.Unmarshal(history, &h)
	return h
}

// sentinels match text of upstream's message that each failed unit's Go
// failure must show too. Where a driver error competes with another
// failure, every kind is setup or law, so only the error's text tells
// which error won. In CAL the kind is calibration, and only the text
// tells what the check reported and what the calibration owed.
var sentinels = map[string]*regexp.Regexp{
	"B":   regexp.MustCompile(`REAL DRIVER ERROR: db closed`),
	"B2":  regexp.MustCompile(`REAL DRIVER ERROR: db closed`),
	"REJ": regexp.MustCompile(`connection reset after \d+`),
	"CAL": regexp.MustCompile(`but the check .*`),
}

// TestUpstream runs testdata/ports, the Go half of every ported scenario,
// in a child go test, and compares each unit with upstream's recording.
// The run seed is upstream's recorded one, so every random unit draws the
// same histories on every run. Every port must have a recorded scenario.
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
			// The first group runs every port but those go test -timeout
			// ends, so a port that has no recording runs too.
			args := []string{"-run", "^Test_", "-skip", "^Test_(?:" + strings.Join(timed, "|") + ")$"}
			if ended[ids[0]] {
				args = []string{"-run", "^Test_" + ids[0] + "$", "-timeout", "3s"}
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
	for name := range runs[ported[0]] {
		if id, ok := strings.CutPrefix(name, "Test_"); ok && !strings.Contains(id, "/") && !slices.Contains(ported, id) {
			t.Errorf("%s ran, but the recording holds no scenario %s to compare it with", name, id)
		}
	}
	occurred := make(map[difference]bool)
	for _, s := range file.Scenarios {
		units, ok := runs[s.ID]
		if !ok {
			continue
		}
		t.Run(s.ID, func(t *testing.T) {
			compare(t, s, units, occurred)
		})
		for i, r := range s.Replays {
			t.Run(fmt.Sprintf("%s replay %d", s.ID, i+1), func(t *testing.T) {
				var line []string
				for name, c := range units {
					if strings.HasPrefix(name, "Test_"+s.ID+"/") && strings.HasSuffix(name, "/"+final(r.Of)) {
						line = replayLine.FindStringSubmatch(c.text)
					}
				}
				if line == nil {
					t.Fatalf("%s printed no Replay line", r.Of)
				}
				if i > 0 {
					line[1] = seedSetting.ReplaceAllString(line[1], "GORACLE_SEED="+strconv.FormatUint(r.Env.Seed, 10))
				}
				root, _ := printedDir(t, "testdata/ports")
				replayed := childUnits(replay(t, cleanEnv(), root, line[1]))
				for _, w := range r.Units {
					c := replayed["Test_"+s.ID+"/"+final(w.Property)+"/"+final(w.Unit)]
					if c == nil || c.result != "fail" || strings.Count(c.text, driverCalled) != 1 {
						t.Errorf("%s: %s did not fail after one driver call:\n%v", line[1], w.Unit, c)
					}
				}
				compare(t, scenario{ID: s.ID, Units: r.Units, replay: i + 1}, replayed, occurred)
			})
		}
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
}

// compare checks the Go units of scenario s against the recording: the
// same units in the same order, and the same fields where a field is not
// chance.
func compare(t *testing.T, s scenario, units map[string]*childUnit, occurred map[difference]bool) {
	prefix := "Test_" + s.ID + "/"
	seen := make(map[string]bool)
	order := -1
	for _, w := range s.Units {
		name := prefix + final(w.Property) + "/" + final(w.Unit)
		seen[name] = true
		g := recorded{Property: w.Property, Unit: w.Unit, Result: "none"}
		if c := units[name]; c != nil {
			if c.order < order {
				t.Errorf("%s: %s ran out of upstream's order", w.Property, w.Unit)
			}
			order = c.order
			g = c.outcome(w)
			if re := sentinels[s.ID]; re != nil && w.Result == "fail" {
				if want := re.FindString(strings.Join(append(w.Message, w.Cause), "\n")); want == "" || !strings.Contains(c.text, want) {
					t.Errorf("%s: %s: the failure lacks %q, the error upstream's message shows", w.Property, w.Unit, want)
				}
			}
		}
		// A result left to chance decides whether the other fields exist,
		// once the unit ran and passed or failed.
		if g.Result != w.Result && slices.Contains(w.Chance, "result") && (g.Result == "pass" || g.Result == "fail") {
			continue
		}
		if shape := shapes[s.ID]; shape != nil && w.History != nil && !shape(g) {
			t.Errorf("%s: %s failed at %s, checkpoint %q, which is not the shape of upstream's counterexample", w.Property, w.Unit, g.History, g.Checkpoint)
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
			unit := w.Unit
			if s.replay > 0 {
				unit = fmt.Sprintf("replay %d: %s", s.replay, unit)
			}
			d := difference{w.Property, unit, f.name, f.got}
			if _, ok := accepted[d]; ok {
				occurred[d] = true
				continue
			}
			t.Errorf("%s: %s: %s is %q, upstream %q", w.Property, unit, f.name, f.got, f.want)
		}
	}
	campaigns, share := 0, 0
	for name, c := range units {
		if !strings.HasPrefix(name, prefix) || strings.Count(name, "/") != 2 || seen[name] || c.result == "skip" {
			continue
		}
		property := name[len(prefix):strings.LastIndexByte(name, '/')]
		if s.Share == nil || property != final(s.Share.Property) {
			t.Errorf("%s ran, but upstream has no such unit", name)
		} else if strings.Contains(name, "/fixed_seed_") {
			campaigns++
			if c.outcome(recorded{}).Kind == "law" {
				share++
			}
		}
	}
	// Two shares of 1,000 campaigns differ by less than 7 points unless the
	// draws are biased differently: the standard error of their difference
	// is about 2.2 points.
	if s.Share != nil && (campaigns != s.Share.Campaigns || share-s.Share.Found > 70 || s.Share.Found-share > 70) {
		t.Errorf("%d of %d campaigns failed the law, upstream %d of %d", share, campaigns, s.Share.Found, s.Share.Campaigns)
	}
}

// childUnit is one unit's subtest in the child run.
type childUnit struct {
	order  int
	result string
	text   string
}

var (
	replayLine     = regexp.MustCompile(`(?m)^\s*Replay: (.*)$`)
	seedSetting    = regexp.MustCompile(`\bGORACLE_SEED=\d+`)
	violated       = regexp.MustCompile(`violated at checkpoint "([^"]*)"(?: \(law: ([^)]*)\))?\.`)
	counterexample = regexp.MustCompile(`(?m)Counterexample: (.*)$`)
	calibrated     = regexp.MustCompile(`: calibration ".*"`)
)

// outcome reads the unit's failure text as the recording reads upstream's
// message: the first rule that matches its decisive error gives the kind.
func (c *childUnit) outcome(w recorded) recorded {
	g := recorded{Property: w.Property, Unit: w.Unit, Result: c.result}
	if c.result != "fail" {
		return g
	}
	text := c.text
	for _, cut := range []string{"Original failure:", "Rejected reduction", "Generation diagnostic:", "Rerun", "Replay"} {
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
	case calibrated.MatchString(text):
		g.Kind = "calibration"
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
	case strings.Contains(text, `fixed history "`) && strings.Contains(text, "did not enter"):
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
	cmd.Env = append(cleanEnv(), env...)
	out, _ := cmd.Output()
	units := childUnits(out)
	if len(units) == 0 {
		t.Fatalf("go test %s ran nothing:\n%s", strings.Join(args, " "), out)
	}
	return units
}

// cleanEnv is the process environment without GORACLE_ variables.
func cleanEnv() []string {
	return slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "GORACLE_") })
}

// childUnits reads go test -json output into each subtest by name.
func childUnits(out []byte) map[string]*childUnit {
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
	return units
}

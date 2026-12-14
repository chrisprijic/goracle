// This file holds the synthetic world the self-oracle files share. It owns no
// law. Each self*_oracle_test.go property states a promise of Property.Run to
// the people who write oracles, writes small synthetic properties, runs them
// in a child copy of this very test binary under real go test, and compares
// what go test and the evidence records report with an independent model.
//
//	synthetic([]int{3})       // → law "three" at checkpoint "item 0"
//	synthetic([]int{0, 4})    // → law "four" at checkpoint "item 1"
//	synthetic([]int{1, 6, 3}) // → driver error: the driver stops at a 6
//	synthetic([]int{7}).Clock // → law "bounded clock" at checkpoint "clock"
//
// Why a child copy of this binary and not a fresh build? goracle gaps
// compiles the mutated framework into this binary and selects a mutant with
// ORACLE_MUTANT, so a child that re-executes the binary runs the same mutant
// the parent judges. A fresh go build would run the unmutated source.
//
// The synthetic language: a history is one to three integers. The driver
// observes item k at checkpoint "item k". The first 3 or 4 decides it, as
// law "three" or law "four", reported by the synthetic Check with the
// difference "item k is 3". A 6 stops the driver with an error. On a
// controlled clock a 7 spins the clock past its bound. A history reaches
// "saw-k" when it holds k and the spec lists k in Reaches. Constructed
// histories put their prefix before a generated history and cut it to three
// items, as upstream does.
//
// TestSelfRegistration hosts the registration law. Its child receives a suite in
// GORACLE_SELF_SUITE. The parent strips every replay and gap variable except
// ORACLE_MUTANT, points ORACLE_EVIDENCE_DIR at its own directory, and reads
// the go test -v stream, the evidence records, and the driver's SELFLOG lines.
// An incomplete child (upstream law trace) is a driver error of every law: a
// test that never ends, or a failed exit without a failed test.
//
// Limits: the child is a whole process, so a run costs tens of milliseconds.
// Laws that time a unit use margins of several hundred milliseconds.
package goracle_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

type synthCase struct {
	Name   string
	Items  []int
	Enters []string `json:",omitempty"`
}

type synthBuild struct {
	Name   string
	Prefix []int
	Enters []string `json:",omitempty"`
	Drawn  *int     `json:",omitempty"`
}

type synthCal struct {
	Name, Case, Law, Difference, Pattern string
	// Fault is "first" or "last": the observation set to 3 (or 4 when Four).
	Fault  string
	Four   bool `json:",omitempty"`
	Driver bool `json:",omitempty"`
}

// synthSpec describes one synthetic property.
type synthSpec struct {
	ID               string
	Generated        bool         `json:",omitempty"`
	Cases            []synthCase  `json:",omitempty"`
	Alphabet         []int        `json:",omitempty"`
	Seeds            []uint64     `json:",omitempty"`
	Runs             int          `json:",omitempty"`
	Constructed      []synthBuild `json:",omitempty"`
	Bases, Drawn     int          `json:",omitempty"`
	States, Measured []string     `json:",omitempty"`
	Reaches          []int        `json:",omitempty"`
	Calibrations     []synthCal   `json:",omitempty"`
	Clock            bool         `json:",omitempty"`
	// Probe binds "saw-0" to probe self#saw-0: "agree", "never", "false",
	// "flip" (alternates per call) or "late" (also probes the previous history).
	Probe      string   `json:",omitempty"`
	Noise      bool     `json:",omitempty"`
	Bad        string   `json:",omitempty"`
	Strict     bool     `json:",omitempty"`
	Shrink     bool     `json:",omitempty"`
	NoShrink   bool     `json:",omitempty"`
	SlowShrink bool     `json:",omitempty"`
	Accepts    bool     `json:",omitempty"`
	SlowMS     int      `json:",omitempty"`
	SlowOn     int      `json:",omitempty"`
	Timeout    int      `json:",omitempty"`
	Work       float64  `json:",omitempty"`
	Owns       []string `json:",omitempty"`
	NoOwns     bool     `json:",omitempty"`
	Twice      bool     `json:",omitempty"`
}

// childSuite is one child process: its specs, environment, registry and filter.
type childSuite struct {
	Specs    []synthSpec
	Env      map[string]string `json:",omitempty"`
	Prefix   string            `json:",omitempty"`
	Registry []string          `json:",omitempty"`
	Run      string            `json:",omitempty"`
	Retired  []string          `json:",omitempty"`
	// Nest registers the specs inside a subtest of that name.
	Nest string `json:",omitempty"`
	// Cwd is the child's working directory and temp dir; the parent's by default.
	Cwd string `json:"-"`
}

var errStop = errors.New("synthetic driver failed")

var (
	noise   int
	lastCtx context.Context
)

func holds(h []int, k int) bool { return slices.Contains(h, k) }

func synthetic(s synthSpec) goracle.Property[[]int, any] {
	p := goracle.Property[[]int, any]{
		ID:  s.ID,
		Law: goracle.Law{Name: "synthetic", Statement: "the first 3 or 4 decides"},
		Owns: func() []string {
			if s.NoOwns {
				return nil
			}
			return append([]string{"property.go"}, s.Owns...)
		}(),
		States: s.States, Measured: s.Measured,
		Seeds: s.Seeds, Runs: s.Runs, Bases: s.Bases, DrawnBases: s.Drawn,
		WorkRatio: s.Work, Timeout: time.Duration(s.Timeout) * time.Millisecond,
	}
	if s.Clock {
		p.MaxTimers = 5
	}
	for _, c := range s.Cases {
		p.Cases = append(p.Cases, goracle.Case[[]int]{Name: c.Name, History: c.Items, Enters: c.Enters})
	}
	if s.Generated {
		alphabet := s.Alphabet
		if len(alphabet) == 0 {
			alphabet = []int{0, 1, 2, 3, 4}
		}
		p.Generate = func(t *goracle.Tape) []int {
			h := make([]int, 1+t.Intn(3))
			for i := range h {
				h[i] = alphabet[t.Intn(len(alphabet))]
			}
			return h
		}
	}
	for _, b := range s.Constructed {
		p.Constructed = append(p.Constructed, goracle.Construction[[]int]{Name: b.Name, Enters: b.Enters, DrawnBases: b.Drawn,
			Build: func(h []int) []int {
				if holds(b.Prefix, 9) {
					panic("synthetic build failed")
				}
				return slices.Clone(append(slices.Clone(b.Prefix), h...)[:min(3, len(b.Prefix)+len(h))])
			}})
	}
	drive := func(h []int, r *goracle.Recorder[any], fault func(k int, v any) any) error {
		fmt.Printf("SELFLOG %s %s\n", s.ID, mustJSON(h))
		if s.SlowMS > 0 && holds(h, s.SlowOn) {
			time.Sleep(time.Duration(s.SlowMS) * time.Millisecond)
		}
		switch s.Probe {
		case "agree":
			goracle.Probe(r.Context(), "self#saw-0", holds(h, 0))
		case "false":
			goracle.Probe(r.Context(), "self#saw-0", false)
		case "flip":
			noise++
			goracle.Probe(r.Context(), "self#saw-0", noise%2 == 0)
		case "late":
			// A probe on the previous history's context comes after its end.
			if lastCtx != nil {
				goracle.Probe(lastCtx, "self#saw-0", true)
			}
			lastCtx = r.Context()
			goracle.Probe(r.Context(), "self#saw-0", holds(h, 0))
		}
		if s.Noise && holds(h, 2) {
			noise++
			r.Observe("noise", math.Copysign(0, float64(noise%2)-0.5))
		}
		for k, item := range h {
			if item == 6 {
				return errStop
			}
			if item == 7 && s.Clock {
				r.Clock().Every(time.Millisecond, func() {})
				_ = r.Clock().Drain()
			}
			var v any = item
			if s.Bad != "" && item == 1 {
				v = map[string]any{"func": func() {}, "chan": make(chan int)}[s.Bad]
			}
			r.Observe(fmt.Sprintf("item %d", k), fault(k, v))
			if slices.Contains(s.Reaches, item) {
				r.Reach(fmt.Sprintf("saw-%d", item))
			}
		}
		return nil
	}
	p.Driver = func(h []int, r *goracle.Recorder[any]) error { return drive(h, r, func(_ int, v any) any { return v }) }
	expect := func(h []int) goracle.Trace[any] {
		var want goracle.Trace[any]
		for k, item := range h {
			if item == 6 || item == 7 && s.Clock {
				break
			}
			want = append(want, goracle.Observation[any]{Checkpoint: fmt.Sprintf("item %d", k), Value: item})
		}
		return want
	}
	if s.Strict {
		// A strict model refuses a trace cut before the history's last item.
		p.ModelWithTrace = func(h []int, tr goracle.Trace[any]) goracle.Trace[any] {
			if len(slices.DeleteFunc(tr, func(o goracle.Observation[any]) bool { return o.Checkpoint == "noise" })) < len(h) {
				panic("strict model: trace cut short")
			}
			return expect(h)
		}
	} else {
		p.Model = expect
	}
	p.Check = func(_ []int, got, want goracle.Trace[any]) *goracle.Violation {
		var items goracle.Trace[any]
		for _, o := range got {
			if o.Checkpoint == "noise" {
				continue
			}
			if o.Value == 3 || o.Value == 4 {
				law := map[any]string{3: "three", 4: "four"}[o.Value]
				return &goracle.Violation{Law: law, Checkpoint: o.Checkpoint, Difference: fmt.Sprintf("%s is %v", o.Checkpoint, o.Value)}
			}
			items = append(items, o)
		}
		return goracle.Exact(items, want)
	}
	if s.Probe != "" {
		p.Probes = map[string]string{"saw-0": "self#saw-0"}
		p.Predict = func(h []int) map[string]bool { return map[string]bool{"saw-0": holds(h, 0)} }
	}
	if s.Probe == "no prediction" {
		p.Predict = nil
	}
	if s.Probe == "no binding" {
		p.Probes = nil
	}
	if s.Shrink {
		p.Shrink = shrinkCandidates
	}
	if s.NoShrink {
		p.Shrink = func([]int) [][]int { return nil }
	}
	if s.SlowShrink {
		// Every candidate fails another law, slowly: a shrink that never ends.
		p.Shrink = func([]int) [][]int { return slices.Repeat([][]int{{3, 4}}, 600) }
	}
	if s.Accepts {
		p.Accepts = func(h []int) bool { return len(h) >= 1 && len(h) <= 3 && !holds(h, 5) }
	}
	for _, c := range s.Calibrations {
		value := 3
		if c.Four {
			value = 4
		}
		at := func(k, n int) bool { return c.Fault == "first" && k == 0 || c.Fault == "last" && k == n-1 }
		cal := goracle.Calibration[[]int, any]{Name: c.Name, Case: c.Case, Law: c.Law, Difference: c.Difference}
		if c.Pattern != "" {
			cal.Pattern = regexp.MustCompile(c.Pattern)
		}
		if c.Driver {
			cal.Driver = func(h []int, r *goracle.Recorder[any]) error {
				return drive(h, r, func(k int, v any) any {
					if at(k, len(h)) {
						return value
					}
					return v
				})
			}
		} else {
			cal.Corrupt = func(tr goracle.Trace[any]) goracle.Trace[any] {
				for k := range tr {
					if at(k, len(tr)) {
						tr[k].Value = value
					}
				}
				return tr
			}
		}
		p.Calibrations = append(p.Calibrations, cal)
	}
	return p
}

func TestSelfRegistration(t *testing.T) {
	raw := os.Getenv("GORACLE_SELF_SUITE")
	if raw == "" {
		t.Parallel()
		registration.Run(t)
		return
	}
	var s childSuite
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatal(err)
	}
	if s.Prefix != "" || s.Registry != nil || s.Retired != nil {
		if err := goracle.Configure(goracle.Config{EnvPrefix: s.Prefix, Registry: s.Registry, RetiredVariables: s.Retired}); err != nil {
			t.Fatal(err)
		}
	}
	register := func(t *testing.T) {
		for _, spec := range s.Specs {
			p := synthetic(spec)
			p.Run(t)
			if spec.Twice {
				p.Run(t)
			}
		}
	}
	if s.Nest == "" {
		register(t)
	} else {
		t.Run(s.Nest, register)
	}
}

// childTest is what one test of the child reported.
type childTest struct {
	Name   string
	Status string
	Output []string
	Ran    [][]int
	Record *childRecord
}

// childRecord is the evidence record a unit wrote.
type childRecord struct {
	Test, Property, Unit, Path, Route string
	Seed                              uint64
	Histories                         int
	Reach                             map[string]int
	Ratio                             uint64
	Kind, Law, Checkpoint, Detail     string
	History, Token                    string
}

type childRun struct {
	Tests  []*childTest
	Exit   int
	Output string
}

func (c childRun) test(name string) *childTest {
	for _, t := range c.Tests {
		if t.Name == name {
			return t
		}
	}
	return nil
}

// units returns the unit tests of one property in run order, nested or not.
func (c childRun) units(id string) []*childTest {
	var out []*childTest
	for _, t := range c.Tests {
		if t.Record != nil && t.Record.Property == id || t.Record == nil && strings.HasPrefix(t.Name, "TestSelfRegistration/"+id+"/") {
			out = append(out, t)
		}
	}
	return out
}

// childEnv strips every replay and gap variable but the mutant selector.
func childEnv(s childSuite, evidenceDir string) []string {
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		key, _, _ := strings.Cut(kv, "=")
		if key == "ORACLE_MUTANT" {
			return false
		}
		return strings.HasPrefix(key, "ORACLE_") || strings.HasPrefix(key, "GORACLE_SELF") || key == "GORACE" ||
			s.Prefix != "" && strings.HasPrefix(key, s.Prefix+"_")
	})
	// A race-enabled child otherwise sleeps a second at exit.
	env = append(env, "GORACE="+strings.TrimSpace(os.Getenv("GORACE")+" atexit_sleep_ms=0"))
	env = append(env, "GORACLE_SELF_SUITE="+mustJSON(s), "ORACLE_EVIDENCE_DIR="+evidenceDir)
	for k, v := range s.Env {
		env = append(env, k+"="+v)
	}
	return env
}

// runChild runs one suite in a child copy of this test binary.
func runChild(s childSuite) (childRun, error) {
	dir, err := os.MkdirTemp("", "goracle-self-")
	if err != nil {
		return childRun{}, err
	}
	defer os.RemoveAll(dir)
	pattern := cmpOr(s.Run, "^TestSelfRegistration$")
	cmd := exec.Command(os.Args[0], "-test.run="+pattern, "-test.v", "-test.count=1", "-test.timeout=2m")
	cmd.Env = childEnv(s, dir)
	if s.Cwd != "" {
		cmd.Dir = s.Cwd
		cmd.Env = append(cmd.Env, "TMPDIR="+s.Cwd)
	}
	out, err := cmd.CombinedOutput()
	run := childRun{Output: string(out)}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		run.Exit = exit.ExitCode()
	} else if err != nil {
		return run, err
	}
	byName := map[string]*childTest{}
	var current *childTest
	scan := bufio.NewScanner(strings.NewReader(string(out)))
	scan.Buffer(nil, 1<<22)
	for scan.Scan() {
		line := strings.TrimSpace(scan.Text())
		for _, head := range []string{"=== RUN", "=== NAME", "=== CONT"} {
			if name, ok := strings.CutPrefix(line, head); ok {
				name = strings.TrimSpace(name)
				if byName[name] == nil {
					byName[name] = &childTest{Name: name}
					run.Tests = append(run.Tests, byName[name])
				}
				current = byName[name]
				line = ""
			}
		}
		for _, status := range []string{"PASS", "FAIL", "SKIP"} {
			if rest, ok := strings.CutPrefix(line, "--- "+status+": "); ok {
				name, _, _ := strings.Cut(rest, " (")
				if t := byName[name]; t != nil {
					t.Status = status
				}
				line = ""
			}
		}
		if rest, ok := strings.CutPrefix(line, "SELFLOG "); ok && current != nil {
			_, h, _ := strings.Cut(rest, " ")
			var items []int
			if json.Unmarshal([]byte(h), &items) == nil {
				current.Ran = append(current.Ran, items)
			}
		} else if line != "" && line != "PASS" && line != "FAIL" && current != nil {
			current.Output = append(current.Output, line)
		}
	}
	// An incomplete child is no observation: every test ends, and a failed exit names a failed test.
	failed := false
	for _, t := range run.Tests {
		if t.Status == "" {
			return run, fmt.Errorf("child test %s ended without a status (exit %d)", t.Name, run.Exit)
		}
		failed = failed || t.Status == "FAIL"
	}
	if run.Exit != 0 && !failed {
		return run, fmt.Errorf("child exited %d without a failed test", run.Exit)
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return run, err
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return run, err
		}
		var r childRecord
		if err := json.Unmarshal(b, &r); err != nil {
			return run, err
		}
		if t := byName[r.Test]; t != nil {
			t.Record = &r
		}
	}
	return run, nil
}

// unitList is a property's registered units, by their unit names.
func (c childRun) unitList(id string) []string {
	var out []string
	for _, t := range c.units(id) {
		if t.Record != nil {
			out = append(out, t.Record.Unit)
		} else {
			out = append(out, t.Name)
		}
	}
	return out
}

// This oracle owns the mutation switch and telemetry that generated overlays
// call: each site call returns the original value unless its ID is the one
// ORACLE_MUTANT selects, and End reports what the window saw. It owns
// site.go#Flip, site.go#Branch, site.go#Order, site.go#Logic,
// site.go#Value, site.go#Return, site.go#Arithmetic, site.go#Step,
// site.go#Begin, site.go#End and site.go#Tick.
//
//	site.Order("s0", "<", 2, 2)          // → false, or true when ORACLE_MUTANT=s0
//	site.Branch("s1", "s2", true)        // → true, or false when ORACLE_MUTANT=s2
//	site.Value("s3", func() int { ... }) // → the call's value, or 0 and no call when s3 is active
//	site.Begin(2); site.Tick(false) ×3   // → the third tick panics: work exceeded 2 operations
//	site.End()                           // → hits, infections, branch outcomes, ≤3 operand pairs, work
//
// Why does a tie infect "<" but not "!="? The ordering switch swaps strict
// and inclusive comparison, so only equal operands can tell the two apart.
// An equality flip always changes the result, so any execution infects it.
//
// Three parts make the runtime. The switch is the one active ID, read once
// when the process starts. The window is one test's counters between Begin
// and End. Sites hit before the first Begin form the startup set that every
// window starts with, and sites hit between windows count nowhere. The
// budget panics on the tick that passes the window's limit.
//
// The laws, from the operator table of docs/instrument.md and its Work
// section: switch semantics (every call evaluates its original expression,
// once, unless its own ID is active, and then applies exactly its operator's
// change, keeping short circuits and lazy evaluation) and telemetry window
// (End returns the startup set plus every hit, infection, branch outcome
// and first three distinct operand pairs of the window, the count of ticks,
// and whether an opaque tick or a goroutine left running marks the window
// clocked, and a tick past a nonzero limit panics).
//
// The model replays the script against a map of counters and the active ID.
// The driver runs the script through the real site package in a child of
// the test binary with ORACLE_MUTANT set, one process per history, and
// records each call's result, whether a lazy operand ran, a recovered
// panic, and End's stats.
//
// Limits: goracle gaps cannot mutate package site itself, because the
// overlay would import site into site. Unsigned and float operands of
// Arithmetic and Step, and complex numbers, are not drawn.
package site_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/site"
)

// step is one call of the script. F and G are float operands.
type step struct {
	Op, ID, No, Cmp string
	B               bool
	X, Y            int
	S, T            string
	F, G            float64
	Limit           uint64
}

type script struct {
	Active string
	Steps  []step
}

type stats struct {
	Work           uint64
	Clocked        bool
	Hits, Infected map[string]bool
	Branches       map[string]uint8
	Operands       map[string][]string
}

type outcome struct {
	Result string `json:",omitempty"`
	Lazy   bool   `json:",omitempty"`
	Panic  string `json:",omitempty"`
	Stats  *stats `json:",omitempty"`
}

var (
	ids     = []string{"s0", "s1", "s2", "s3"}
	cmps    = []string{"<", "<=", ">", ">="}
	words   = []string{"a", "b", "a\"b", string(make([]byte, 90))}
	floats  = []float64{0, math.Copysign(0, -1), 1.5, math.NaN()}
	callOps = []string{"tick", "active", "flip", "branch", "order", "order-s", "order-f", "logic", "value", "return", "arith", "step", "go"}
)

func pick[T any](t *goracle.Tape, xs []T) T { return xs[t.Intn(len(xs))] }

// genScript draws an active ID (often none) and up to 14 calls, with Begin
// and End placed so that calls fall before the first window, inside
// windows, and between them. Small operands make ties and repeated pairs
// common.
func genScript(t *goracle.Tape) script {
	s := script{}
	if t.Bool() {
		s.Active = pick(t, ids)
	}
	open := false
	for range t.Intn(15) {
		var st step
		switch k := t.Intn(10); {
		case k == 0:
			st = step{Op: "begin", Limit: uint64(t.Intn(2) * (1 + t.Intn(4)))}
			open = true
		case k == 1 && open:
			st, open = step{Op: "end"}, false
		default:
			st = step{Op: pick(t, callOps), ID: pick(t, ids), No: pick(t, ids), Cmp: pick(t, cmps), B: t.Bool(),
				X: t.Intn(3) - 1, Y: t.Intn(3) - 1, S: pick(t, words), T: pick(t, words), F: pick(t, floats), G: pick(t, floats)}
		}
		s.Steps = append(s.Steps, st)
	}
	if open {
		s.Steps = append(s.Steps, step{Op: "end"})
	}
	return s
}

// scriptEnv makes a child of this test binary run one script through the
// real site package instead of the tests. Package site reads ORACLE_MUTANT
// while it initializes, before this init runs, so each history needs its
// own process.
const scriptEnv = "GORACLE_SITE_ORACLE_CHILD"

func init() {
	if os.Getenv(scriptEnv) != "1" {
		return
	}
	var steps []wire
	if err := json.NewDecoder(os.Stdin).Decode(&steps); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	enc := json.NewEncoder(os.Stdout)
	for _, w := range steps {
		st := w.step
		st.F, _ = strconv.ParseFloat(w.F, 64)
		st.G, _ = strconv.ParseFloat(w.G, 64)
		if err := enc.Encode(runStep(st)); err != nil {
			os.Exit(2)
		}
	}
	os.Exit(0)
}

var block = make(chan struct{})

// wire carries a step to the child. JSON has no NaN and gob drops -0, so
// the float operands travel as their shortest decimal text.
type wire struct {
	step
	F, G string
}

// runStep calls the production function the step names, recovering a panic
// into the outcome.
func runStep(st step) (o outcome) {
	defer func() {
		if p := recover(); p != nil {
			o = outcome{Panic: fmt.Sprint(p)}
		}
	}()
	switch st.Op {
	case "begin":
		site.Begin(st.Limit)
	case "end":
		s := site.End()
		o.Stats = &stats{Work: s.Work, Clocked: s.Clocked, Hits: s.Hits, Infected: s.Infected, Branches: s.Branches, Operands: s.Operands}
	case "tick":
		site.Tick(st.B)
	case "go":
		go func() { <-block }()
	case "active":
		o.Result = fmt.Sprint(site.Active(st.ID))
	case "flip":
		o.Result = fmt.Sprint(site.Flip(st.ID, st.B))
	case "branch":
		o.Result = fmt.Sprint(site.Branch(st.ID, st.No, st.B))
	case "order":
		o.Result = fmt.Sprint(site.Order(st.ID, st.Cmp, st.X, st.Y))
	case "order-s":
		o.Result = fmt.Sprint(site.Order(st.ID, st.Cmp, st.S, st.T))
	case "order-f":
		o.Result = fmt.Sprint(site.Order(st.ID, st.Cmp, st.F, st.G))
	case "logic":
		o.Result = fmt.Sprint(site.Logic(st.ID, st.B, st.X != 0, func() bool { o.Lazy = true; return st.Y != 0 }))
	case "value":
		o.Result = fmt.Sprint(site.Value(st.ID, func() int { o.Lazy = true; return st.X }))
	case "return":
		o.Result = site.Return(st.ID, st.S)
	case "arith":
		o.Result = fmt.Sprint(site.Arithmetic(st.ID, st.B, st.X, st.Y))
	case "step":
		p := st.X
		site.Step(st.ID, st.B, &p)
		o.Result = fmt.Sprint(p)
	}
	return o
}

// driveScript runs the script in a child of this test binary with the
// history's active ID, and records one outcome per step. A child that dies
// records its exit, which no model step predicts.
func driveScript(s script, r *goracle.Recorder[outcome]) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	var steps []wire
	for _, st := range s.Steps {
		steps = append(steps, wire{st, strconv.FormatFloat(st.F, 'g', -1, 64), strconv.FormatFloat(st.G, 'g', -1, 64)})
	}
	input, err := json.Marshal(steps)
	if err != nil {
		return err
	}
	child := exec.Command(exe)
	child.Env = append(os.Environ(), scriptEnv+"=1", "ORACLE_MUTANT="+s.Active,
		"GORACE="+strings.TrimSpace(os.Getenv("GORACE")+" atexit_sleep_ms=0"))
	child.Stdin = bytes.NewReader(input)
	out, err := child.Output()
	lines := bufio.NewScanner(bytes.NewReader(out))
	lines.Buffer(nil, 1<<20)
	for i := 0; lines.Scan(); i++ {
		var o outcome
		if err := json.Unmarshal(lines.Bytes(), &o); err != nil {
			return err
		}
		r.Observe(fmt.Sprintf("step %d %s", i, s.Steps[min(i, len(s.Steps)-1)].Op), o)
	}
	if err != nil {
		r.Observe("exit", outcome{Panic: err.Error()})
	}
	return nil
}

// project keeps what one law decides: call results for switch semantics,
// window stats and the begin and tick panics for telemetry.
func project(law, op string, o outcome) outcome {
	window := op == "begin" || op == "end" || op == "tick" || op == "go"
	if law == "switch semantics" && window || law == "telemetry window" && !window {
		return outcome{}
	}
	return o
}

func checkScript(law string) func(script, goracle.Trace[outcome], goracle.Trace[outcome]) *goracle.Violation {
	return func(s script, got, want goracle.Trace[outcome]) *goracle.Violation {
		for i := range max(len(got), len(want)) {
			if i >= len(got) || i >= len(want) || got[i].Checkpoint != want[i].Checkpoint {
				return goracle.Exact(got, want)
			}
			op := s.Steps[i].Op
			if v := goracle.Differs(want[i].Checkpoint, law, project(law, op, got[i].Value), project(law, op, want[i].Value)); v != nil {
				return v
			}
		}
		return nil
	}
}

// reachedScript derives each state from the history and the model's trace.
func reachedScript(s script, _, want goracle.Trace[outcome]) []string {
	var out []string
	add := func(state string) {
		if !contains(out, state) {
			out = append(out, state)
		}
	}
	begun, open, ended := false, false, false
	for i, st := range s.Steps {
		call := st.Op != "begin" && st.Op != "end" && st.Op != "tick" && st.Op != "go"
		switch {
		case st.Op == "begin" && open:
			add("overlap")
		case st.Op == "begin":
			begun, open = true, true
		case st.Op == "end":
			open, ended = false, true
		case st.Op == "go" && open:
			add("leaked goroutine")
		case call && !begun && beginsLater(s.Steps[i:]):
			add("startup hit")
		case call && begun && !open && ended:
			add("between windows")
		}
		if call && st.ID == s.Active || st.Op == "branch" && st.No == s.Active {
			add("active site")
		}
		if i < len(want) && want[i].Value.Panic != "" && st.Op == "tick" {
			add("budget cut")
		}
		if i < len(want) && want[i].Value.Stats != nil {
			for _, pairs := range want[i].Value.Stats.Operands {
				if len(pairs) == 3 {
					add("three pairs")
				}
			}
		}
	}
	return out
}

func beginsLater(steps []step) bool {
	for _, st := range steps {
		if st.Op == "begin" {
			return true
		}
	}
	return false
}

// prefix enters a state on every base by running a fixed opening first. The
// drawn steps follow, after the opening's window has closed.
func prefix(name string, active *string, steps ...step) goracle.Construction[script] {
	return goracle.Construction[script]{Name: name, Enters: []string{name}, Build: func(s script) script {
		if active != nil {
			s.Active = *active
		}
		s.Steps = append(steps[:len(steps):len(steps)], s.Steps...)
		return s
	}}
}

var (
	none, first = "", "s1"
	begin, end  = step{Op: "begin"}, step{Op: "end"}
	scriptSites = []goracle.Construction[script]{
		prefix("active site", &first, step{Op: "flip", ID: "s1", B: true}, step{Op: "logic", ID: "s1", B: true, X: 1, Y: 1}),
		prefix("startup hit", &none, step{Op: "order", ID: "s0", Cmp: "<", X: 1, Y: 1}, begin, end),
		prefix("between windows", nil, begin, end, step{Op: "flip", ID: "s3"}, begin, end),
		prefix("budget cut", nil, step{Op: "begin", Limit: 1}, step{Op: "tick"}, step{Op: "tick"}, end),
		prefix("leaked goroutine", nil, begin, step{Op: "go"}, end),
		prefix("overlap", nil, begin, begin, end),
		prefix("three pairs", &none, begin, step{Op: "order", ID: "s2", Cmp: ">", X: -1}, step{Op: "order", ID: "s2", Cmp: ">", Y: 1},
			step{Op: "order", ID: "s2", Cmp: ">", X: 1, Y: 1}, step{Op: "order", ID: "s2", Cmp: ">", X: 1, Y: -1}, end),
	}
	// The contract block's example: a tie under an active ordering site,
	// then a window whose third tick passes a limit of two.
	scriptCases = []goracle.Case[script]{{Name: "contract example", History: script{Active: "s0", Steps: []step{
		{Op: "order", ID: "s0", Cmp: "<", X: 2, Y: 2}, {Op: "begin", Limit: 2}, {Op: "branch", ID: "s1", No: "s2", B: true},
		{Op: "tick"}, {Op: "tick"}, {Op: "tick"}, end,
	}}}}
)

const scriptAuthority = "docs/instrument.md, Operators and Work. Site package doc comments on Order, Tick and Begin."

const scriptLimits = "Integer, string and float64 operands. Arithmetic and Step on int only. Package site cannot be mutated by goracle gaps."

var scriptOwns = []string{"site.go#Flip", "site.go#Branch", "site.go#Order", "site.go#Logic", "site.go#Value", "site.go#Return",
	"site.go#Arithmetic", "site.go#Step", "site.go#Active", "site.go#Begin", "site.go#End", "site.go#Tick"}

func scriptStates() []string {
	var states []string
	for _, c := range scriptSites {
		states = append(states, c.Name)
	}
	return states
}

func corruptStep(i int, edit func(*outcome)) func(goracle.Trace[outcome]) goracle.Trace[outcome] {
	return func(t goracle.Trace[outcome]) goracle.Trace[outcome] {
		edit(&t[i].Value)
		return t
	}
}

var switchSemantics = goracle.Property[script, outcome]{
	ID: "site-switch",
	Law: goracle.Law{Name: "switch semantics", Authority: scriptAuthority, Limits: scriptLimits,
		Statement: "For every script and active ID, each site call returns its original result and evaluates its lazy operand as the original expression would, unless its own ID is active, and then applies exactly its operator's change."},
	Owns: scriptOwns, Cases: scriptCases, Generate: genScript, Runs: 40, Seeds: []uint64{7}, Bases: 1,
	States: scriptStates(), Constructed: scriptSites, Reached: reachedScript,
	Model: expectScript, Driver: driveScript, Check: checkScript("switch semantics"),
	Calibrations: []goracle.Calibration[script, outcome]{
		{Name: "active flip ignored", Case: "active site", Law: "switch semantics",
			Corrupt: corruptStep(0, func(o *outcome) { o.Result = "true" })},
		{Name: "logic swap evaluates eagerly", Case: "active site", Law: "switch semantics",
			Corrupt: corruptStep(1, func(o *outcome) { o.Lazy = true })},
	},
}

var telemetry = goracle.Property[script, outcome]{
	ID: "site-telemetry",
	Law: goracle.Law{Name: "telemetry window", Authority: scriptAuthority, Limits: scriptLimits,
		Statement: "For every script, End returns the startup set plus the window's hits, infections, branch outcomes and first three distinct operand pairs, its tick count, and clocked exactly after an opaque tick or a goroutine left running, and a tick past a nonzero limit panics."},
	Owns: scriptOwns, Cases: scriptCases, Generate: genScript, Runs: 40, Seeds: []uint64{7}, Bases: 1,
	States: scriptStates(), Constructed: scriptSites, Reached: reachedScript,
	Model: expectScript, Driver: driveScript, Check: checkScript("telemetry window"),
	Calibrations: []goracle.Calibration[script, outcome]{
		{Name: "startup hit dropped", Case: "startup hit", Law: "telemetry window",
			Corrupt: corruptStep(2, func(o *outcome) { delete(o.Stats.Hits, "s0") })},
		{Name: "limit not enforced", Case: "budget cut", Law: "telemetry window",
			Corrupt: corruptStep(2, func(o *outcome) { o.Panic = "" })},
	},
}

func TestSiteSwitchOracle(t *testing.T)    { switchSemantics.Run(t) }
func TestSiteTelemetryOracle(t *testing.T) { telemetry.Run(t) }

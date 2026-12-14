// This oracle owns how a prefix run reads what ran: the scratch layout plan,
// a package's `go test -json` events and evidence records as a run record,
// and that record as an exploration. It owns gotest.go#layoutPlan,
// gotest.go#packageRecord, oracle.go#exploration and oracle.go#couldNotRun.
//
//	layoutPlan([test/b], tree{test/a, src/a})   // → dirs [test], links [src test/a], copies [test/b]
//	exploration(two violations of p on "3")     // → one failure, replayed by ORACLE_REPLAY=<token>
//	exploration(a violation and a driver error) // → couldn't run, naming TestO
//
// The laws. For every tree and set of oracle files, the scratch plan shows
// each tree file at its own path except where an oracle file has that path
// or lies above it, and no entry of the plan lies inside a linked entry, so
// building it writes nothing inside the tree (layout). For every run record
// that ran, its failures are exactly the distinct (property, shrunk history)
// pairs of its law violations, each with its expected and actual values and
// the replay of one of its failing tests, and a failure whose evidence lacks
// its replay token is kept, its replay naming the variable it lacks
// (failures). For every run record, a load failure, an error outside any
// test, the time limit, or a failed test whose error is not a law violation
// makes the run couldn't-run, with its reason (couldnt-run).
//
// The records are go test -json event streams with evidence records, as
// runPackage hands them to packageRecord: subtests TestO/t<i> of TestO,
// whose parent fails when one of them fails.
//
// Limits: up to four subtests, two properties and two histories. An error
// outside any test shows as a package that failed with no failed test, so
// it is not seen beside a failed test. A failed check's reason need only
// name TestO: Go reads the parent first and gives its reason (flagged). The
// layout uses paths of up to three segments from four names, an oracle file
// never having a tree folder's path.
package bugsearch

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/internal/evidence"
)

// ---------- layout ----------

type layoutH struct{ Tree, Oracle []string }

var layoutNames = []string{"test", "src", "a", "b"}

func genLayoutPath(t *goracle.Tape) string {
	parts := make([]string, 1+t.Intn(3))
	for i := range parts {
		parts[i] = layoutNames[t.Intn(len(layoutNames))]
	}
	return strings.Join(parts, "/")
}

// legalLayout: the tree's files are the leaves of its paths, and an oracle file is
// never a tree folder, never below a tree file, and never above another oracle file.
func legalLayout(h layoutH) layoutH {
	under := func(p, q string) bool { return strings.HasPrefix(p, q+"/") }
	var out layoutH
	for _, f := range h.Tree {
		if !slices.ContainsFunc(h.Tree, func(g string) bool { return under(g, f) }) && !slices.Contains(out.Tree, f) {
			out.Tree = append(out.Tree, f)
		}
	}
	for _, o := range h.Oracle {
		bad := slices.ContainsFunc(out.Tree, func(f string) bool { return under(f, o) || under(o, f) }) ||
			slices.ContainsFunc(h.Oracle, func(x string) bool { return under(x, o) })
		if !bad && !slices.Contains(out.Oracle, o) {
			out.Oracle = append(out.Oracle, o)
		}
	}
	slices.Sort(out.Tree)
	slices.Sort(out.Oracle)
	return out
}

func layoutAt(p, q string) bool { return p == q || strings.HasPrefix(p, q+"/") }

type layoutSeen struct {
	Through    []string // tree file=links at or above it
	Copies     []string
	InsideLink []string // plan entries inside a link
	Stray      []string // links naming nothing in the tree, entries whose folder is not made first
}

func layoutModel(h layoutH) goracle.Trace[layoutSeen] {
	h = legalLayout(h)
	s := layoutSeen{Copies: h.Oracle, InsideLink: []string{}, Stray: []string{}}
	for _, f := range h.Tree {
		n := 1
		if slices.ContainsFunc(h.Oracle, func(o string) bool { return layoutAt(f, o) }) {
			n = 0
		}
		s.Through = append(s.Through, fmt.Sprintf("%s=%d", f, n))
	}
	return goracle.Trace[layoutSeen]{{Checkpoint: "plan", Value: s}}
}

func layoutDriver(h layoutH, r *goracle.Recorder[layoutSeen]) error {
	h = legalLayout(h)
	if slices.ContainsFunc(h.Oracle, func(o string) bool {
		return strings.Contains(o, "/") && slices.ContainsFunc(h.Tree, func(f string) bool { return f != o && parentOf(f) == parentOf(o) })
	}) {
		r.Reach("an oracle file beside tree files")
	}
	if slices.ContainsFunc(h.Oracle, func(o string) bool { return slices.Contains(h.Tree, o) }) {
		r.Reach("an oracle file replacing a tree file")
	}
	dirs, links, copies := layoutPlan(h.Oracle, func(dir string) []string {
		var names []string
		for _, f := range h.Tree {
			if rest, ok := strings.CutPrefix(f, dir+"/"); ok || dir == "" {
				if dir == "" {
					rest = f
				}
				if n, _, _ := strings.Cut(rest, "/"); !slices.Contains(names, n) {
					names = append(names, n)
				}
			}
		}
		return names
	})
	s := layoutSeen{Copies: slices.Sorted(slices.Values(copies)), InsideLink: []string{}, Stray: []string{}}
	if copies == nil {
		s.Copies = nil
	}
	for _, f := range h.Tree {
		n := 0
		for _, l := range links {
			if layoutAt(f, l) {
				n++
			}
		}
		s.Through = append(s.Through, fmt.Sprintf("%s=%d", f, n))
	}
	all := slices.Concat(dirs, copies, links)
	for _, e := range all {
		if slices.ContainsFunc(links, func(l string) bool { return l != e && layoutAt(e, l) }) {
			s.InsideLink = append(s.InsideLink, e)
		}
		if p := parentOf(e); p != "" && !slices.Contains(dirs, p) {
			s.Stray = append(s.Stray, "no folder for "+e)
		}
	}
	for _, l := range links {
		if !slices.ContainsFunc(h.Tree, func(f string) bool { return layoutAt(f, l) }) {
			s.Stray = append(s.Stray, "link to nothing "+l)
		}
	}
	r.Observe("plan", s)
	return nil
}

func parentOf(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[:i]
	}
	return ""
}

var prefixLayout = goracle.Property[layoutH, layoutSeen]{
	ID: "bug-search.prefix.layout",
	Law: goracle.Law{Name: "layout",
		Statement: "For every tree and set of oracle files, the scratch plan shows each tree file at its own path except where an oracle file has that path or lies above it, and no entry of the plan lies inside a linked entry, so building it writes nothing inside the tree.",
		Authority: "gotest.go layoutPlan and runJob (folders made, staged files copied, every other entry linked). docs/bug-search.md, Sealed snapshots and trees: a tree is read-only once built.",
		Limits:    "Paths of up to three segments from four names. An oracle file never has a tree folder's path."},
	Owns: []string{"gotest.go#layoutPlan"},
	Generate: func(t *goracle.Tape) layoutH {
		h := layoutH{}
		for range 1 + t.Intn(6) {
			h.Tree = append(h.Tree, genLayoutPath(t))
		}
		for range 1 + t.Intn(2) {
			h.Oracle = append(h.Oracle, genLayoutPath(t))
		}
		return h
	},
	Runs: 200, Seeds: []uint64{20261123},
	States: []string{"an oracle file beside tree files", "an oracle file replacing a tree file"},
	Constructed: []goracle.Construction[layoutH]{
		{Name: "an oracle file beside tree files", Enters: []string{"an oracle file beside tree files"}, Build: func(layoutH) layoutH {
			return layoutH{Tree: []string{"test/a", "src/a"}, Oracle: []string{"test/b"}}
		}},
		{Name: "an oracle file replacing a tree file", Enters: []string{"an oracle file replacing a tree file"}, Build: func(layoutH) layoutH {
			return layoutH{Tree: []string{"test/a", "b"}, Oracle: []string{"test/a"}}
		}},
	},
	Model: layoutModel, Driver: layoutDriver,
	Calibrations: []goracle.Calibration[layoutH, layoutSeen]{{Name: "the oracle's folder is linked whole", Case: "an oracle file beside tree files", Law: "layout", Corrupt: func(tr goracle.Trace[layoutSeen]) goracle.Trace[layoutSeen] {
		tr[0].Value.InsideLink = []string{"test/b"}
		return tr
	}}},
}

// ---------- run records ----------

// Subtest kinds: a pass, a skip, a law violation, a failed check (driver evidence), a failure with no evidence.
const (
	kPass = iota
	kSkip
	kViolation
	kCheck
	kBare
)

type runTest struct {
	Kind, Prop, Hist int
	Token            bool
}

type runH struct {
	Tests                     []runTest
	Load, TimedOut, Unhandled bool
	Select                    int // the replayed subtest; past the end selects none
}

func runTestName(i int) string { return fmt.Sprintf("TestO/t%d", i) }

// runRecordOf: the events go test -json writes for h, the process's result, and the evidence records.
func runRecordOf(h runH) RunRecord {
	ev := func(action, test, out string) testEvent {
		return testEvent{Action: action, Package: "m/o", Test: test, Output: out}
	}
	events := []testEvent{ev("start", "", "")}
	records := map[string]evidence.Record{}
	res := RunResult{TimedOut: h.TimedOut && !h.Load}
	if h.Load {
		events = append(events, testEvent{Action: "build-output", ImportPath: "m/o", Output: "o/o_oracle_test.go:3:2: undefined: Allowed\n"},
			testEvent{Action: "build-fail", ImportPath: "m/o"}, ev("output", "", "FAIL\tm/o [build failed]\n"), testEvent{Action: "fail", Package: "m/o", FailedBuild: "m/o"})
		res.Code = 1
		return packageRecord("o", events, res, records)
	}
	events = append(events, ev("run", "TestO", ""))
	failed := false
	for i, t := range h.Tests {
		name := runTestName(i)
		events = append(events, ev("run", name, ""))
		switch t.Kind {
		case kPass:
			events = append(events, ev("pass", name, ""))
		case kSkip:
			events = append(events, ev("skip", name, ""))
		default:
			failed = true
			events = append(events, ev("output", name, "    failed\n"), ev("fail", name, ""))
		}
		switch t.Kind {
		case kViolation:
			rec := evidence.Record{Test: name, Property: fmt.Sprintf("p%d", t.Prop), Kind: "violation", Law: "law",
				History: fmt.Sprint(t.Hist), Detail: fmt.Sprintf("violation at %q: got %d, want %d\nmore", name, t.Hist, t.Prop)}
			if t.Token {
				rec.Token = "tok-" + name
			}
			records[name] = rec
		case kCheck:
			records[name] = evidence.Record{Test: name, Kind: "driver", Detail: "driver: boom\nmore"}
		case kPass, kSkip:
			records[name] = evidence.Record{Test: name, Property: "quiet"}
		}
	}
	if h.TimedOut {
		return packageRecord("o", events, res, records)
	}
	end := map[bool]string{false: "pass", true: "fail"}
	events = append(events, ev(end[failed], "TestO", ""))
	if h.Unhandled {
		events = append(events, ev("output", "", "panic: outside any test\n"))
	}
	if failed || h.Unhandled {
		res.Code = 1
	}
	events = append(events, ev(end[failed || h.Unhandled], "", ""))
	return packageRecord("o", events, res, records)
}

// runCouldNot: why a run of h couldn't run, as the parts its reason must carry; nil when it ran.
func runCouldNot(h runH) []string {
	switch {
	case h.Load: // a package that failed to build ended
		return []string{"load failed", "undefined: Allowed"}
	case h.TimedOut:
		return []string{"time limit"}
	case h.Unhandled && !slices.ContainsFunc(h.Tests, func(t runTest) bool { return t.Kind >= kViolation }):
		return []string{"unhandled", "panic: outside any test"}
	}
	// The parent TestO fails with its subtest and is read first, so the reason may be
	// the parent's (failed with no law violation) rather than the subtest's own error.
	if slices.ContainsFunc(h.Tests, func(t runTest) bool { return t.Kind == kCheck || t.Kind == kBare }) {
		return []string{"TestO"}
	}
	return nil
}

type exploreSeen struct {
	CouldNotRun []string // the parts the reason carries; nil when it ran
	Failures    []Failure
}

func genRunH(t *goracle.Tape) runH {
	h := runH{Load: t.Intn(8) == 0, TimedOut: t.Intn(8) == 0, Unhandled: t.Intn(6) == 0, Select: t.Intn(5)}
	for range t.Intn(5) {
		k := []int{kPass, kSkip, kViolation, kViolation, kViolation, kCheck, kBare}[t.Intn(7)]
		h.Tests = append(h.Tests, runTest{Kind: k, Prop: t.Intn(2), Hist: t.Intn(2), Token: t.Intn(4) != 0})
	}
	return h
}

func exploreModel(h runH) goracle.Trace[exploreSeen] {
	s := exploreSeen{CouldNotRun: runCouldNot(h)}
	if s.CouldNotRun == nil {
		seen := map[[2]int]bool{}
		for i, t := range h.Tests {
			if t.Kind != kViolation || seen[[2]int{t.Prop, t.Hist}] {
				continue
			}
			seen[[2]int{t.Prop, t.Hist}] = true
			f := Failure{Property: fmt.Sprintf("p%d", t.Prop), Law: "law", History: fmt.Sprint(t.Hist),
				Difference: fmt.Sprintf("violation at %q: got %d, want %d", runTestName(i), t.Hist, t.Prop), Replay: Replay{Package: "./o"}}
			s.Failures = append(s.Failures, f)
		}
	}
	return goracle.Trace[exploreSeen]{{Checkpoint: "exploration", Value: s}}
}

func exploreDriver(h runH, r *goracle.Recorder[exploreSeen]) error {
	reachRun(h, r.Reach)
	e := exploration(runRecordOf(h))
	s := exploreSeen{Failures: e.Failures}
	if e.CouldNotRun != "" {
		s.CouldNotRun = []string{e.CouldNotRun}
	}
	r.Observe("exploration", s)
	return nil
}

func reachRun(h runH, reach func(string)) {
	keys := map[[2]int]int{}
	for _, t := range h.Tests {
		if t.Kind == kViolation {
			keys[[2]int{t.Prop, t.Hist}]++
			if !t.Token {
				reach("a violation without a replay token")
			}
		}
	}
	for _, n := range keys {
		if n > 1 {
			reach("a failure found twice")
		}
	}
	switch why := runCouldNot(h); {
	case why == nil:
	case why[0] == "time limit":
		reach("the time limit")
	case why[0] == "load failed":
		reach("a load failure")
	case why[0] == "unhandled":
		reach("an error outside any test")
	default:
		reach("a failed check")
	}
}

// exploreCheck: the reason carries each owed part; the failures match but for the
// replay, which is that of one failing test with the failure's key.
func exploreCheck(h runH, got, want goracle.Trace[exploreSeen]) *goracle.Violation {
	g, w := got[0].Value, want[0].Value
	if (g.CouldNotRun == nil) != (w.CouldNotRun == nil) || (g.CouldNotRun != nil && slices.ContainsFunc(w.CouldNotRun, func(p string) bool { return !strings.Contains(g.CouldNotRun[0], p) })) {
		return goracle.Differs("exploration", "couldnt-run", g.CouldNotRun, w.CouldNotRun)
	}
	bare := func(fs []Failure) []Failure {
		out := slices.Clone(fs)
		for i := range out {
			out[i].Difference = out[i].Property + "/" + out[i].History
			out[i].Replay = Replay{Package: out[i].Replay.Package}
		}
		return out
	}
	if v := goracle.Differs("exploration", "failures", bare(g.Failures), bare(w.Failures)); v != nil {
		return v
	}
	for _, f := range g.Failures {
		var owed []Replay
		for i, t := range h.Tests {
			if t.Kind == kViolation && fmt.Sprintf("p%d", t.Prop) == f.Property && fmt.Sprint(t.Hist) == f.History {
				rp := Replay{Package: "./o", Test: runTestName(i), Lacks: []string{evidence.Replay}}
				if t.Token {
					rp = Replay{Package: "./o", Test: runTestName(i), Env: map[string]string{evidence.Replay: "tok-" + rp.Test}}
				}
				if f.Difference == fmt.Sprintf("violation at %q: got %d, want %d", rp.Test, t.Hist, t.Prop) {
					owed = append(owed, rp)
				}
			}
		}
		if !slices.ContainsFunc(owed, func(rp Replay) bool { return goracle.Differs("", "", f.Replay, rp) == nil }) {
			return goracle.Differs("exploration", "failures", f, owed)
		}
	}
	return nil
}

var runStates = []string{"a failure found twice", "a violation without a replay token", "the time limit", "a load failure", "an error outside any test", "a failed check"}

func runConstructions() []goracle.Construction[runH] {
	v := func(p, hi int, tok bool) runTest { return runTest{Kind: kViolation, Prop: p, Hist: hi, Token: tok} }
	return []goracle.Construction[runH]{
		{Name: "a failure found twice", Enters: []string{"a failure found twice"}, Build: func(runH) runH {
			return runH{Tests: []runTest{v(0, 1, true), {Kind: kPass}, v(0, 1, true), v(1, 1, true)}}
		}},
		{Name: "a violation without a replay token", Enters: []string{"a violation without a replay token"}, Build: func(runH) runH { return runH{Tests: []runTest{v(1, 0, false)}} }},
		{Name: "the time limit", Enters: []string{"the time limit"}, Build: func(runH) runH { return runH{Tests: []runTest{v(0, 0, true)}, TimedOut: true} }},
		{Name: "a load failure", Enters: []string{"a load failure"}, Build: func(runH) runH { return runH{Load: true} }},
		{Name: "an error outside any test", Enters: []string{"an error outside any test"}, Build: func(runH) runH { return runH{Tests: []runTest{{Kind: kPass}}, Unhandled: true} }},
		{Name: "a failed check", Enters: []string{"a failed check", "a failure found twice"}, Build: func(runH) runH { return runH{Tests: []runTest{v(0, 0, true), v(0, 0, true), {Kind: kCheck}}} }},
	}
}

const exploreLimits = "Event streams as runPackage hands them to packageRecord, up to four subtests. An error outside any test is seen only when no test failed."

var prefixFailures = goracle.Property[runH, exploreSeen]{
	ID: "bug-search.prefix.failures",
	Law: goracle.Law{Name: "failures",
		Statement: "For every run record that ran, its failures are exactly the distinct (property, shrunk history) pairs of its law violations, each with its expected and actual values and the replay of one of its failing tests, and a failure whose evidence lacks its replay token is kept, and its replay names the variable it lacks instead.",
		Authority: "oracle.go exploration and failureOf. docs/bug-search.md, prefix: each failure it finds (a law, its shrunk history, the expected and actual values). Upstream decision (Kyle Mathews, 2026-12-02): a failure whose replay lacks a variable is kept and counts as unable to replay.",
		Limits:    exploreLimits},
	Owns:     []string{"oracle.go#exploration", "oracle.go#failureOf", "gotest.go#packageRecord"},
	Generate: genRunH, Runs: 200, Seeds: []uint64{20261123},
	States: runStates, Constructed: runConstructions(),
	Model: exploreModel, Driver: exploreDriver, Check: exploreCheck,
	Calibrations: []goracle.Calibration[runH, exploreSeen]{{Name: "a duplicate failure counts twice", Case: "a failure found twice", Law: "failures", Corrupt: func(tr goracle.Trace[exploreSeen]) goracle.Trace[exploreSeen] {
		tr[0].Value.Failures = append(slices.Clone(tr[0].Value.Failures), tr[0].Value.Failures[0])
		return tr
	}}},
}

var prefixCouldntRun = goracle.Property[runH, exploreSeen]{
	ID: "bug-search.prefix.couldnt-run",
	Law: goracle.Law{Name: "couldnt-run",
		Statement: "For every run record, a load failure, an error outside any test, the time limit, or a failed test whose error is not a law violation makes the run couldn't-run, with its reason.",
		Authority: "oracle.go couldNotRun and explained. Upstream decision: only broken laws earn credit, and an oracle whose own checks fail couldn't run.",
		Limits:    exploreLimits},
	Owns:     []string{"oracle.go#couldNotRun", "oracle.go#explained", "gotest.go#packageRecord"},
	Generate: genRunH, Runs: 200, Seeds: []uint64{20261123},
	States: runStates, Constructed: runConstructions(),
	Model: exploreModel, Driver: exploreDriver, Check: exploreCheck,
	Calibrations: []goracle.Calibration[runH, exploreSeen]{{Name: "an oracle's own failed check is credited", Case: "a failed check", Law: "couldnt-run", Corrupt: func(tr goracle.Trace[exploreSeen]) goracle.Trace[exploreSeen] {
		tr[0].Value.CouldNotRun = nil
		return tr
	}}},
}

func TestPrefixLayout(t *testing.T)     { prefixLayout.Run(t) }
func TestPrefixFailures(t *testing.T)   { prefixFailures.Run(t) }
func TestPrefixCouldntRun(t *testing.T) { prefixCouldntRun.Run(t) }

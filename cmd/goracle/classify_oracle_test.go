// This oracle owns the verdict that goracle gaps gives one mutant from the
// evidence records of its runs: which baseline tests may judge it, and the
// outcome, class, status and named tests and laws of its results.json row. It
// owns classify.go#compareRuns, classify.go#baseline.targets,
// classify.go#baseline.classify and report.go#result.finish.
//
//	b, _ := compareRuns(first, second)    // → a test whose two baseline runs differ is "nondeterministic"
//	row, eligible := b.targets(graph, m)  // → "unowned" when no Owns entry reaches m
//	row = b.classify(row, eligible, run)  // → "killed" when a law fails on a case or fixed seed
//	row = b.classify(row, eligible, run)  // → "random-only-kill" when only the fresh seed fails
//	row.finish()                          // → Status "unobserved" for a not-observed survivor
//
// Why does a law that fails on the fresh seed not kill, while the same law on
// a fixed seed does? A kill must repeat: only a case, a fixed history or a
// fixed seed replays the same histories, so a random-seed verdict is a gap
// that asks for the witness to be kept. The same rule makes a verdict on a
// route the baseline never registered an unregistered kill.
//
// Three parts decide a row. The baseline keeps each test whose two
// instrumented runs agree on route, digest, owners and status, and compares
// work only for a test with equal, unclocked counts outside calibration. The
// owners are the tests whose Owns reach the mutant. An owner judges only
// when it reached the site (or is broken) and its baseline is kept. The
// ranking orders verdict kinds: killed, timeout, agreement-only-kill,
// random-only-kill, unregistered-kill, indeterminate, crashed,
// framework-error, setup-error. With no verdict a survivor gets one class.
//
// The laws, from docs/gaps.md ("How a result is decided") and the upstream
// classify.mjs outcomeOf at ef99779 that the parity matrix pins:
// baseline eligibility (who may judge, or why nobody does), kill
// classification (which verdict decides, and its named tests and laws) and
// survivor classes (one class and directive for a survivor, including the
// work bound and its suggested ratio).
//
// The model reads the history only. It rebuilds the doc's decision table as
// a rank over candidate verdicts, never calling the classifier. The driver
// builds evidence.Record values for two baseline runs and one mutant run,
// passes them through compareRuns, targets, classify and finish as
// runner.check does, and records the baseline exclusions and the final row.
//
// Limits: the second judging run that confirms a kill (runner.judge), the
// build of an authored patch, and ordinary-test reruns need a process and are
// outside this oracle. Work counts stay below 1000, so the 128-bit ratio
// comparison is exercised only on small values.
package main

import (
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/internal/evidence"
)

// unitRec is one baseline test with its two baseline runs and its mutant run.
type unitRec struct {
	Owned, Hit, Infected bool
	Route                evidence.Route
	Kind                 string // first baseline run: "", "driver", "violation" or "broken"
	Second               string // how run two differs: "", "digest", "route", "missing", "kind", "owns" or "work"
	Work, Ratio          uint64
	Clocked              bool
	Operands             []string
	Present              bool // the mutant run wrote a record
	MKind, MLaw          string
	MRoute               evidence.Route
	MDigest, MClocked    bool
	MWork                uint64
}

type clsHistory struct {
	Units                    []unitRec // TestA, TestB, TestC in this order
	Extra                    bool      // an owned test seen only in the second baseline run
	Operator, From, Evidence string
	Outside, Status          string
	Applies                  bool
}

type clsView struct {
	Excluded   map[string]string `json:",omitempty"`
	Comparable []string          `json:",omitempty"`
	Outcome    string            `json:",omitempty"`
	Class      string            `json:",omitempty"`
	Status     string            `json:",omitempty"`
	Gap        bool              `json:",omitempty"`
	Owners     []string          `json:",omitempty"`
	BlockedBy  []string          `json:",omitempty"`
	Test, Law  string            `json:",omitempty"`
	By, Laws   []string          `json:",omitempty"`
	RandomAlso bool              `json:",omitempty"`
	Detail     string            `json:",omitempty"`
	Changed    []string          `json:",omitempty"`
	InfectedBy string            `json:",omitempty"`
	Operands   []string          `json:",omitempty"`
	Wanted     string            `json:",omitempty"`
	Work       *work             `json:",omitempty"`
	Panic      string            `json:",omitempty"`
}

var (
	clsNames  = []string{"TestA/case", "TestB/case", "TestC/case"}
	clsRoutes = []evidence.Route{evidence.Case, evidence.FixedHistory, evidence.FixedSeed, evidence.RandomSeed, evidence.Calibration, ""}
	clsLaws   = []string{"", "L1", "L2", "reach agreement", "bounded work", "no progress"}
	clsPairs  = []string{"1, 2", "2, 2", "3, 1"}
)

const clsExtra = "TestD/case"

func pick[T any](t *goracle.Tape, xs []T) T { return xs[t.Intn(len(xs))] }

// genClassify draws one to three baseline tests and one mutant run. Each axis
// is drawn independently, so a stable owner beside a blocked one, a timeout
// status beside a kill, and every route against every law all occur.
func genClassify(t *goracle.Tape) clsHistory {
	h := clsHistory{Extra: t.Intn(6) == 0, Applies: t.Intn(5) != 0}
	h.Operator = pick(t, []string{"binary-swap", "arithmetic-swap", "if-true", "if-false", "delete-call", "authored"})
	h.From = map[string]string{"binary-swap": pick(t, []string{"<", "==", "&&"}), "arithmetic-swap": "+", "authored": "find"}[h.Operator]
	if h.From == "" {
		h.From = "x > 0"
	}
	h.Evidence = pick(t, []string{"", "", "dead code"})
	h.Outside = pick(t, []string{"", "", "tie at 0.5 requires a fractional int"})
	h.Status = pick(t, []string{"", "", "", "timeout", "setup-error", "crashed"})
	for range 1 + t.Intn(3) {
		u := unitRec{Owned: t.Intn(4) != 0, Hit: t.Intn(4) != 0, Infected: t.Bool(), Route: pick(t, clsRoutes)}
		u.Kind = pick(t, []string{"", "", "", "driver", "violation", "broken"})
		u.Second = pick(t, []string{"", "", "", "digest", "route", "missing", "kind", "owns", "work"})
		u.Work, u.Ratio, u.Clocked = uint64(50*t.Intn(3)), pick(t, []uint64{0, 100, 150}), t.Intn(4) == 0
		for range t.Intn(3) {
			u.Operands = append(u.Operands, pick(t, clsPairs))
		}
		u.Present = t.Intn(8) != 0
		u.MKind = pick(t, []string{"", "", "violation", "violation", "driver", "timeout"})
		if u.MKind == "violation" {
			u.MLaw = pick(t, clsLaws)
		}
		u.MRoute = u.Route
		if t.Intn(4) == 0 {
			u.MRoute = pick(t, clsRoutes)
		}
		u.MDigest, u.MClocked = t.Intn(3) == 0, t.Intn(5) == 0
		u.MWork = u.Work + pick(t, []uint64{0, 0, 1, 25, 75})
		h.Units = append(h.Units, u)
	}
	return h
}

// ownedGraph stands in for the static ownership graph: a record whose Owns
// list starts with "own" reaches the mutant. Ownership itself has its own
// oracle in internal/ownership.
type ownedGraph struct{}

func (ownedGraph) Owns(entries []string, _, _ string) bool {
	return len(entries) > 0 && entries[0] == "own"
}

// driveClassify writes the records two baseline runs and one mutant run would
// leave, and passes them through the production path runner.check uses.
func driveClassify(h clsHistory, r *goracle.Recorder[clsView]) error {
	m := mutation{ID: "m", Key: "f.go#F:k:1", File: "f.go", Function: "F", Operator: h.Operator, From: h.From, To: "to", Evidence: h.Evidence, Outside: h.Outside}
	if h.Operator == "authored" && h.Applies {
		m.patch = []byte("package p")
	}
	first, second, run := records{}, records{}, records{}
	for i, u := range h.Units {
		name := clsNames[i]
		owns := []string{"other"}
		if u.Owned {
			owns = []string{"own"}
		}
		rec := evidence.Record{Test: name, Route: u.Route, Digest: "d0", Owns: owns, Work: u.Work, Ratio: u.Ratio, Clocked: u.Clocked, Kind: u.Kind,
			Hits: map[string]bool{"m": u.Hit}, Infected: map[string]bool{"m": u.Infected}, Operands: map[string][]string{"m": slices.Clone(u.Operands)}}
		first[name] = rec
		z := rec
		switch u.Second {
		case "digest":
			z.Digest = "d1"
		case "route":
			z.Route = evidence.Case
			if u.Route == evidence.Case {
				z.Route = evidence.FixedSeed
			}
		case "kind":
			z.Kind = "driver"
		case "owns":
			z.Owns = append(slices.Clone(owns), "extra")
		case "work":
			z.Work++
		}
		if u.Second != "missing" {
			second[name] = z
		}
		if u.Present {
			a := rec
			a.Kind, a.Law, a.Detail, a.Route, a.Work, a.Clocked = u.MKind, u.MLaw, clsDetail(name), u.MRoute, u.MWork, u.MClocked
			if u.MDigest {
				a.Digest = "dX"
			}
			run[name] = a
		}
	}
	if h.Extra {
		second[clsExtra] = evidence.Record{Test: clsExtra, Route: evidence.Case, Digest: "d0", Owns: []string{"own"}, Hits: map[string]bool{"m": true}}
	}
	base, row := judgeRecords(first, second, run, m, h.Status)
	r.Observe("baseline", base)
	r.Observe("row", row)
	return nil
}

func judgeRecords(first, second, run records, m mutation, status string) (base, view clsView) {
	defer func() {
		if p := recover(); p != nil {
			view = clsView{Panic: fmt.Sprint(p)}
		}
	}()
	b, err := compareRuns(execution{Records: first}, execution{Records: second})
	if err != nil {
		return clsView{Panic: err.Error()}, clsView{}
	}
	base.Excluded = maps.Clone(b.excluded)
	base.Comparable = append(base.Comparable, names(b.work)...)
	row, eligible := b.targets(ownedGraph{}, m)
	if len(eligible) > 0 {
		row = b.classify(row, eligible, execution{Records: run, Status: status, Log: "log"})
	}
	row.finish()
	return base, clsView{Outcome: row.Outcome, Class: row.Class, Status: row.Status, Gap: row.gap(), Owners: row.Owners, BlockedBy: row.BlockedBy,
		Test: row.Test, Law: row.Law, By: row.By, Laws: row.Laws, RandomAlso: row.RandomAlso, Detail: row.Detail, Changed: row.Changed,
		InfectedBy: row.InfectedBy, Operands: row.Operands, Wanted: row.Wanted, Work: row.Work}
}

// solo keeps the first drawn test as the only, stable, reached owner, with a
// clean mutant run. Each construction changes one fact from there.
func solo(h clsHistory, edit func(*clsHistory, *unitRec)) clsHistory {
	u := h.Units[0]
	u.Owned, u.Hit, u.Infected, u.Kind, u.Second, u.Clocked = true, true, false, "", "", false
	u.Present, u.MKind, u.MLaw, u.MDigest, u.MClocked, u.MWork = true, "", "", false, false, u.Work
	if u.Route == evidence.Calibration || u.Route == evidence.RandomSeed || u.Route == "" {
		u.Route = evidence.FixedSeed
	}
	u.MRoute = u.Route
	h.Extra, h.Status, h.Operator, h.From, h.Evidence, h.Outside, h.Applies = false, "", "delete-call", "x > 0", "", "", true
	edit(&h, &u)
	h.Units = []unitRec{u}
	return h
}

func construct(name string, edit func(*clsHistory, *unitRec)) goracle.Construction[clsHistory] {
	return goracle.Construction[clsHistory]{Name: name, Enters: []string{name}, Build: func(h clsHistory) clsHistory { return solo(h, edit) }}
}

func violate(route evidence.Route, law string) func(*clsHistory, *unitRec) {
	return func(_ *clsHistory, u *unitRec) { u.Route, u.MRoute, u.MKind, u.MLaw = route, route, "violation", law }
}

var clsConstructed = []goracle.Construction[clsHistory]{
	construct("unowned", func(_ *clsHistory, u *unitRec) { u.Owned = false }),
	construct("blocked", func(_ *clsHistory, u *unitRec) { u.Kind = "driver" }),
	construct("indeterminate", func(_ *clsHistory, u *unitRec) { u.Second = "digest" }),
	construct("unreached", func(_ *clsHistory, u *unitRec) { u.Hit = false }),
	construct("does-not-apply", func(h *clsHistory, _ *unitRec) { h.Operator, h.From, h.Applies = "authored", "find", false }),
	construct("killed", violate(evidence.Case, "L1")),
	construct("timeout", func(_ *clsHistory, u *unitRec) { u.MKind = "timeout" }),
	construct("agreement-only-kill", violate(evidence.FixedHistory, "reach agreement")),
	construct("random-only-kill", violate(evidence.RandomSeed, "L2")),
	construct("unregistered-kill", func(_ *clsHistory, u *unitRec) {
		u.Route, u.MRoute, u.MKind, u.MLaw = evidence.Case, evidence.FixedSeed, "violation", "L1"
	}),
	construct("crashed", func(_ *clsHistory, u *unitRec) { u.MKind = "driver" }),
	construct("framework-error", violate(evidence.Calibration, "L1")),
	construct("setup-error", func(_ *clsHistory, u *unitRec) { u.Present = false }),
	construct("not-judged", func(_ *clsHistory, u *unitRec) { u.MDigest = true }),
	construct("not-observed", func(_ *clsHistory, u *unitRec) { u.Infected = true }),
	construct("extra-work", func(_ *clsHistory, u *unitRec) { u.Ratio, u.MWork = 0, u.Work+25 }),
	construct("work bound", func(_ *clsHistory, u *unitRec) { u.Ratio, u.MWork = 100, u.Work+25 }),
	construct("clocked work", func(_ *clsHistory, u *unitRec) {
		u.MKind, u.MLaw, u.MClocked = "violation", "bounded work", true
	}),
	construct("dead-code", func(h *clsHistory, _ *unitRec) { h.Evidence = "dead code" }),
	construct("outside-annotation", func(h *clsHistory, _ *unitRec) { h.Outside = "tie at 0.5 requires a fractional int" }),
	construct("branch-never-taken", func(h *clsHistory, _ *unitRec) { h.Operator = "if-false" }),
	construct("not-infected", func(h *clsHistory, _ *unitRec) { h.Operator, h.From = "binary-swap", "<" }),
	construct("not-distinguished", func(*clsHistory, *unitRec) {}),
}

// clsReached names the expected category of the row, with the two kinds of
// indeterminate and the work-bound kill told apart.
func clsReached(_ clsHistory, _, want goracle.Trace[clsView]) []string {
	v := want[len(want)-1].Value
	state := v.Outcome
	switch {
	case v.Law == "work bound":
		state = "work bound"
	case v.Class == "indeterminate" && len(v.By) > 0:
		state = "clocked work"
	case v.Class != "":
		state = v.Class
	}
	return []string{state}
}

func clsStates() []string {
	var out []string
	for _, c := range clsConstructed {
		out = append(out, c.Name)
	}
	return out
}

// project keeps the fields one law decides, so each property names its own
// law when they disagree.
func project(law string, v clsView) clsView {
	switch law {
	case "baseline eligibility":
		judged := !slices.Contains([]string{"unowned", "blocked", "unreached", "does-not-apply"}, v.Outcome) && !(v.Class == "indeterminate" && len(v.By) == 0)
		p := clsView{Excluded: v.Excluded, Comparable: v.Comparable, Owners: v.Owners, BlockedBy: v.BlockedBy, Panic: v.Panic, Gap: v.Gap}
		if !judged {
			p.Outcome, p.Class, p.Status = v.Outcome, v.Class, v.Status
		}
		return p
	case "kill classification":
		return clsView{Outcome: v.Outcome, Status: v.Status, Gap: v.Gap, Test: v.Test, Law: v.Law, By: v.By, Laws: v.Laws, RandomAlso: v.RandomAlso, Detail: v.Detail, Panic: v.Panic}
	default:
		return clsView{Class: v.Class, Status: v.Status, Test: v.Test, Wanted: v.Wanted, InfectedBy: v.InfectedBy, Operands: v.Operands, Changed: v.Changed, Work: v.Work, Panic: v.Panic}
	}
}

func checkLaw(law string) func(clsHistory, goracle.Trace[clsView], goracle.Trace[clsView]) *goracle.Violation {
	return func(_ clsHistory, got, want goracle.Trace[clsView]) *goracle.Violation {
		if len(got) != len(want) {
			return goracle.Differs("row", law, len(got), len(want))
		}
		for i := range want {
			if v := goracle.Differs(want[i].Checkpoint, law, project(law, got[i].Value), project(law, want[i].Value)); v != nil {
				return v
			}
		}
		return nil
	}
}

const clsAuthority = "docs/gaps.md, How a result is decided. Upstream oracle-gaps classify.mjs outcomeOf at ef99779 (report-classify law), pinned by TestUpstreamVerdicts."

var clsOwns = []string{"classify.go#compareRuns", "classify.go#baseline.targets", "classify.go#baseline.classify", "report.go#result.finish"}

func corruptRow(edit func(*clsView)) func(goracle.Trace[clsView]) goracle.Trace[clsView] {
	return func(t goracle.Trace[clsView]) goracle.Trace[clsView] {
		edit(&t[len(t)-1].Value)
		return t
	}
}

var eligibility = goracle.Property[clsHistory, clsView]{
	ID: "classify-eligibility",
	Law: goracle.Law{Name: "baseline eligibility", Authority: clsAuthority,
		Statement: "For every pair of baseline runs and every mutant, the excluded tests, the work-comparable tests, the owners, the blocking owners and the outcome when no owner may judge follow the baseline rules.",
		Limits:    "Owners come from a stand-in graph. The static graph has its own oracle."},
	Owns: clsOwns, Generate: genClassify, Runs: 300, Seeds: []uint64{20261213},
	States: clsStates(), Constructed: clsConstructed, Reached: clsReached,
	Model: expectClassify, Driver: driveClassify, Check: checkLaw("baseline eligibility"),
	Calibrations: []goracle.Calibration[clsHistory, clsView]{
		{Name: "blocked owner reported unreached", Case: "blocked", Law: "baseline eligibility",
			Corrupt: corruptRow(func(v *clsView) { v.Outcome, v.Status, v.BlockedBy = "unreached", "uncovered", nil })},
		{Name: "flaky owner kept", Case: "indeterminate", Law: "baseline eligibility",
			Corrupt: func(t goracle.Trace[clsView]) goracle.Trace[clsView] {
				t[0].Value.Excluded = map[string]string{}
				return t
			}},
	},
}

var kills = goracle.Property[clsHistory, clsView]{
	ID: "classify-kills",
	Law: goracle.Law{Name: "kill classification", Authority: clsAuthority,
		Statement: "For every judged mutant, only a law verdict on the reproducible route the baseline registered kills, and the highest ranked verdict names the outcome, the first test and law, every test and law of that rank, and whether a random seed also failed.",
		Limits:    "One mutant run. The confirming second run is runner.judge's."},
	Owns: clsOwns, Generate: genClassify, Runs: 300, Seeds: []uint64{20261213},
	States: clsStates(), Constructed: clsConstructed, Reached: clsReached,
	Model: expectClassify, Driver: driveClassify, Check: checkLaw("kill classification"),
	Calibrations: []goracle.Calibration[clsHistory, clsView]{
		{Name: "random seed counted as a kill", Case: "random-only-kill", Law: "kill classification",
			Corrupt: corruptRow(func(v *clsView) { v.Outcome, v.Status, v.Gap = "killed", "killed", false })},
		{Name: "replay command kept in the detail", Case: "killed", Law: "kill classification",
			Corrupt: corruptRow(func(v *clsView) { v.Detail = clsDetail(v.Test) })},
	},
}

var survivors = goracle.Property[clsHistory, clsView]{
	ID: "classify-survivors",
	Law: goracle.Law{Name: "survivor classes", Authority: clsAuthority,
		Statement: "For every judged mutant with no verdict, the class, status, directive inputs (changed tests, infection, operands, wanted branch) and the suggested work ratio follow the survivor order.",
		Limits:    "Work counts below 1000."},
	Owns: clsOwns, Generate: genClassify, Runs: 300, Seeds: []uint64{20261213},
	States: clsStates(), Constructed: clsConstructed, Reached: clsReached,
	Model: expectClassify, Driver: driveClassify, Check: checkLaw("survivor classes"),
	Calibrations: []goracle.Calibration[clsHistory, clsView]{
		{Name: "suggested ratio would accept the rise", Case: "extra-work", Law: "survivor classes",
			Corrupt: corruptRow(func(v *clsView) {
				if v.Work != nil {
					w := *v.Work
					w.Bound = hundredths(100 * w.After / max(w.Before, 1))
					v.Work = &w
				}
			})},
		{Name: "branch wanted inverted", Case: "branch-never-taken", Law: "survivor classes",
			Corrupt: corruptRow(func(v *clsView) { v.Wanted = "false" })},
	},
}

func TestClassifyEligibilityOracle(t *testing.T) { eligibility.Run(t) }
func TestClassifyKillsOracle(t *testing.T)       { kills.Run(t) }
func TestClassifySurvivorsOracle(t *testing.T)   { survivors.Run(t) }

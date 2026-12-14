// This oracle owns how prefix turns its runs into a score: which failures
// are stable flips. It owns score.go#score and score.go#judgeRequests, with
// scorecaught_oracle_test.go, which judges caught bugs and the judge's flips.
//
//	score([L1: explore [F], snapshot {F: fail}, fix {F: pass}], {L1 F: true}) // → L1 caught
//	score([L1: explore [F], snapshot {F: pass}, fix {F: pass}], nil)          // → L1 missed: F is not on the snapshot
//	judgeRequests(bugs) // → at most five flips per bug, one per law before any law gets a second
//
// Why does a failure the oracle finds just before a fix, and that the fix
// makes pass, still earn nothing? It must also fail on the snapshot: a failure
// that first appears after the snapshot came in with a later commit, not
// with the bug the key names.
//
// Three parts carry the score. The exploration runs the oracle on fix^ and
// finds failures, each a property and a shrunk history. The replay runs one
// found failure again on the snapshot and on the fix. The judge sees up to
// five of a bug's flips and says whether each shows that bug.
//
// The laws. For every bug, a failure found by exploring its fix^ is a stable
// flip when its replay fails on the snapshot and passes on the fix and none
// of those runs couldn't run; a failure whose replay line lacks its variables
// is no flip and makes the bug couldn't-run (stable flip). The caught and
// spread laws are scorecaught_oracle_test.go's.
//
// The model reads the plan: each fix's found failures (a pool of seven over
// three properties), their variant values, and each replay outcome. Which
// five flips the judge sees, and which fix's values a flip shown twice
// carries, are the scorer's choice: the checks accept any choice the law
// allows and judge caught by the choice made. The driver builds BugRuns,
// calls judgeRequests, answers from the plan, and calls score.
//
// Limits: three bugs, two fixes each, seven failures; verdicts are given, not
// asked (the judge is its own oracle's).
package bugsearch

import (
	"fmt"
	"slices"
	"sort"
	"testing"

	"github.com/chrisprijic/goracle"
)

var scorePool = [][2]string{{"p", "h1"}, {"p", "h2"}, {"q", "h1"}, {"q", "h2"}, {"r", "h1"}, {"p", "h3"}, {"q", "h3"}}
var scoreIDs = []BugID{"L2", "L1", "L3"}

// Replay outcomes in a plan.
const (
	oFail = iota
	oPass
	oStop
	oAbsent
)

type scoreFound struct {
	F, Variant int
	Lacks      bool
	Snap, Fix  int
}

type scoreRun struct {
	Stopped bool
	Found   []scoreFound
}

type scoreFixH struct {
	Run scoreRun
	// Placebo: 0 none, 1 ran, 2 confounded, 3 no fix^^.
	Placebo int
	PRun    scoreRun
}

type scoreHistory struct {
	Bugs    [][]scoreFixH
	Answers [][]int // per bug, per pool failure: 0 yes, 1 no, 2 no answer
	Judge   bool
	Quiet   bool
	Test    bool
	// Shuffle is the arrival order of the order law's copy.
	Shuffle int
}

func scoreKey(f int) string { return scorePool[f][0] + "/" + scorePool[f][1] }

func (f scoreFound) failure() Failure {
	p, h := scorePool[f.F][0], scorePool[f.F][1]
	x := Failure{Property: p, Law: fmt.Sprintf("%s law %d", p, f.Variant), History: h,
		Difference: fmt.Sprintf("got %d", f.Variant), Replay: Replay{Package: "./q", Test: "TestQ/" + p}}
	if f.Lacks {
		x.Replay.Lacks = []string{"ORACLE_REPLAY"}
	} else {
		x.Replay.Env = map[string]string{"ORACLE_REPLAY": h}
	}
	return x
}

func outcome(o int) (ReplayResult, bool) {
	switch o {
	case oFail:
		return ReplayResult{Failed: true}, true
	case oPass:
		return ReplayResult{}, true
	case oStop:
		return ReplayResult{CouldNotRun: "time limit"}, true
	}
	return ReplayResult{}, false
}

// build is the runs as prefix hands them to score: a replay only for a
// failure with a full replay line.
func (r scoreRun) build() (Exploration, Replays, Replays) {
	if r.Stopped {
		return Exploration{CouldNotRun: "time limit"}, Replays{}, Replays{}
	}
	e, snap, fix := Exploration{}, Replays{}, Replays{}
	for _, f := range r.Found {
		x := f.failure()
		e.Failures = append(e.Failures, x)
		if f.Lacks {
			continue
		}
		if v, ok := outcome(f.Snap); ok {
			snap[failureKey(x)] = v
		}
		if v, ok := outcome(f.Fix); ok {
			fix[failureKey(x)] = v
		}
	}
	return e, snap, fix
}

func (h scoreHistory) runs() []BugRuns {
	var out []BugRuns
	for b, fixes := range h.Bugs {
		br := BugRuns{ID: scoreIDs[b]}
		for _, f := range fixes {
			e, s, x := f.Run.build()
			fr := FixRuns{Explore: e, Snapshot: s, Fix: x}
			switch f.Placebo {
			case 1:
				pe, ps, pa := f.PRun.build()
				fr.Placebo = &PlaceboRuns{Explore: pe, Snapshot: ps, After: pa}
			case 2:
				fr.Placebo = &PlaceboRuns{Skip: Confounded}
			case 3:
				fr.Placebo = &PlaceboRuns{Skip: NoGrandparent}
			}
			br.Fixes = append(br.Fixes, fr)
		}
		out = append(out, br)
	}
	return out
}

// Model rules, each one sentence of the law.

// isFlip: found on fix^, fails on the snapshot, passes on the fix, all runs ran.
func isFlip(r scoreRun, f scoreFound) bool {
	return !r.Stopped && !f.Lacks && f.Snap == oFail && f.Fix == oPass
}

// runStopped: the exploration or a replay of what it found couldn't run.
func runStopped(r scoreRun) bool {
	return r.Stopped || slices.ContainsFunc(r.Found, func(f scoreFound) bool { return f.Lacks || f.Snap == oStop || f.Fix == oStop })
}

// flipVariants: each flipped failure and the fixes' values it flipped with.
func flipVariants(fixes []scoreFixH) map[string][]int {
	out := map[string][]int{}
	for _, f := range fixes {
		for _, x := range f.Run.Found {
			if isFlip(f.Run, x) && !slices.Contains(out[scoreKey(x.F)], x.Variant) {
				out[scoreKey(x.F)] = append(out[scoreKey(x.F)], x.Variant)
			}
		}
	}
	return out
}

type askSeen struct {
	Bug, Key string
	Variant  int
}

type bugSeen struct {
	ID                            string
	Caught                        bool
	Flips                         []string
	Variants                      []int
	Judged, Confirmed             int
	NotOnSnapshot, StillFailOnFix int
	CouldNotRun                   bool
}

type placeboSeen struct {
	Pairs, CouldNotRun, Confounded, NoGrandparent int
	Flipped                                       []string
}

type scoreSeen struct {
	Asked        []askSeen
	Bugs         []bugSeen
	Total        int
	Caught       []string
	JudgeMissing int
	Placebo      *placeboSeen
	Panic        string `json:",omitempty"`
}

func variantOf(f Failure) int {
	var v int
	fmt.Sscanf(f.Difference, "got %d", &v)
	return v
}

// scoreOnce asks the judge about judgeRequests' flips with the plan's answers and scores.
func scoreOnce(h scoreHistory, bugs []BugRuns) (s scoreSeen) {
	defer func() {
		if p := recover(); p != nil {
			s = scoreSeen{Panic: fmt.Sprint(p)}
		}
	}()
	var verdicts map[string]bool
	s.Asked = []askSeen{}
	if h.Judge {
		verdicts = map[string]bool{}
		for _, a := range judgeRequests(bugs) {
			b := slices.Index(scoreIDs, a.Bug)
			f := slices.IndexFunc(scorePool, func(p [2]string) bool { return p[0] == a.Failure.Property && p[1] == a.Failure.History })
			s.Asked = append(s.Asked, askSeen{string(a.Bug), scoreKey(f), variantOf(a.Failure)})
			if h.Answers[b][f] < 2 {
				verdicts[requestKey(a.Bug, a.Failure)] = h.Answers[b][f] == 0
			}
		}
	}
	res := score(bugs, verdicts)
	s.Total, s.JudgeMissing, s.Caught = res.Total, res.JudgeMissing, []string{}
	for _, id := range res.Caught {
		s.Caught = append(s.Caught, string(id))
	}
	for _, b := range res.Bugs {
		v := bugSeen{ID: string(b.ID), Caught: b.Caught, Flips: []string{}, Variants: []int{}, Judged: b.Judged, Confirmed: b.Confirmed,
			NotOnSnapshot: b.NotOnSnapshot, StillFailOnFix: b.StillFailOnFix, CouldNotRun: b.CouldNotRun}
		for _, f := range b.Flips {
			v.Flips = append(v.Flips, f.Property+"/"+f.History)
			v.Variants = append(v.Variants, variantOf(f))
		}
		s.Bugs = append(s.Bugs, v)
	}
	if p := res.Placebo; p != nil {
		s.Placebo = &placeboSeen{Pairs: p.Pairs, CouldNotRun: p.CouldNotRun, Confounded: p.Confounded, NoGrandparent: p.NoGrandparent, Flipped: []string{}}
		for _, id := range p.Flipped {
			s.Placebo.Flipped = append(s.Placebo.Flipped, string(id))
		}
	}
	_ = reportLines(res, h.Quiet && !h.Test, map[BugID]string{"L1": "L1 | secret key text"})
	return s
}

// scoreReach names the states a plan enters, from the plan alone.
func scoreReach(h scoreHistory, r interface{ Reach(string) }) {
	for b, fixes := range h.Bugs {
		v := flipVariants(fixes)
		if len(v) > 5 {
			r.Reach("more flips than the judge sees")
		}
		for k, vs := range v {
			if len(vs) > 1 {
				r.Reach("two fixes flip one failure with different values")
			}
			if h.Judge && h.Answers[b][slices.IndexFunc(scorePool, func(p [2]string) bool { return p[0]+"/"+p[1] == k })] == 2 {
				r.Reach("a judge that does not answer")
			}
		}
		for _, f := range fixes {
			for _, x := range f.Run.Found {
				if x.Lacks {
					r.Reach("a failure whose replay line lacks a variable")
				}
				if !f.Run.Stopped && !x.Lacks && x.Snap == oPass {
					r.Reach("found after the snapshot")
				}
			}
			if runStopped(f.Run) {
				r.Reach("a run that couldn't run")
			}
			if f.Placebo == 2 {
				r.Reach("a confounded placebo pair")
			}
			if f.Placebo == 1 && runStopped(f.PRun) {
				r.Reach("a placebo pair that couldn't run")
			}
		}
	}
}

func scoreDriver(h scoreHistory, r *goracle.Recorder[scoreSeen]) error {
	scoreReach(h, r)
	r.Observe("score", scoreOnce(h, h.runs()))
	return nil
}

func genRun(t *goracle.Tape) scoreRun {
	r := scoreRun{Stopped: t.Intn(10) == 0}
	if r.Stopped {
		return r
	}
	for f := range scorePool {
		if t.Intn(2) == 0 {
			x := scoreFound{F: f, Variant: t.Intn(2), Lacks: t.Intn(12) == 0, Snap: t.Intn(4), Fix: t.Intn(4)}
			if t.Bool() {
				x.Snap, x.Fix = oFail, oPass
			}
			r.Found = append(r.Found, x)
		}
	}
	return r
}

func genScore(t *goracle.Tape) scoreHistory {
	h := scoreHistory{Judge: t.Bool(), Quiet: t.Bool(), Test: t.Intn(4) == 0, Shuffle: t.Intn(6)}
	placebo := t.Bool()
	for range 1 + t.Intn(3) {
		var fixes []scoreFixH
		for range 1 + t.Intn(2) {
			f := scoreFixH{Run: genRun(t)}
			if placebo {
				f.Placebo, f.PRun = 1+t.Intn(3), genRun(t)
			}
			fixes = append(fixes, f)
		}
		answers := make([]int, len(scorePool))
		for i := range answers {
			answers[i] = t.Intn(3)
		}
		h.Bugs, h.Answers = append(h.Bugs, fixes), append(h.Answers, answers)
	}
	return h
}

// allFlip is a run that flips every failure of the pool with variant v.
func allFlip(v int) scoreRun {
	var r scoreRun
	for f := range scorePool {
		r.Found = append(r.Found, scoreFound{F: f, Variant: v, Snap: oFail, Fix: oPass})
	}
	return r
}

var scoreWitness = scoreHistory{Judge: true, Bugs: [][]scoreFixH{
	{{Run: allFlip(0)}, {Run: allFlip(1)}},
	{{Run: scoreRun{Found: []scoreFound{{F: 0, Snap: oPass, Fix: oPass}, {F: 2, Lacks: true}, {F: 3, Snap: oFail, Fix: oPass}}}}},
	{{Run: scoreRun{Stopped: true}}},
}, Answers: [][]int{{1, 1, 1, 1, 0, 1, 1}, {2, 2, 2, 2, 2, 2, 2}, {0, 0, 0, 0, 0, 0, 0}}}

var scoreStates = []string{"more flips than the judge sees", "two fixes flip one failure with different values", "a judge that does not answer",
	"a failure whose replay line lacks a variable", "found after the snapshot", "a run that couldn't run"}

// placeboStates are the noise law's; the others measure them.
var placeboStates = []string{"a confounded placebo pair", "a placebo pair that couldn't run"}

// scoreConstructions enter each state on any base by adding a bug made for it.
var scoreConstructions = []goracle.Construction[scoreHistory]{
	{Name: "seven flips twice", Enters: []string{"more flips than the judge sees", "two fixes flip one failure with different values"}, Build: func(h scoreHistory) scoreHistory {
		return withBug(h, []scoreFixH{{Run: allFlip(0)}, {Run: allFlip(1)}}, []int{1, 1, 1, 1, 1, 1, 0})
	}},
	{Name: "silent judge", Enters: []string{"a judge that does not answer"}, Build: func(h scoreHistory) scoreHistory {
		h.Judge = true
		return withBug(h, []scoreFixH{{Run: scoreRun{Found: []scoreFound{{F: 4, Snap: oFail, Fix: oPass}}}}}, []int{2, 2, 2, 2, 2, 2, 2})
	}},
	{Name: "noise", Enters: []string{"a failure whose replay line lacks a variable", "found after the snapshot", "a run that couldn't run"}, Build: func(h scoreHistory) scoreHistory {
		return withBug(h, []scoreFixH{{Run: scoreRun{Found: []scoreFound{{F: 1, Lacks: true}, {F: 2, Snap: oPass, Fix: oPass}, {F: 5, Snap: oStop, Fix: oPass}}}}}, []int{0, 0, 0, 0, 0, 0, 0})
	}},
}

// withBug puts a bug in the last place, keeping the base's other bugs.
func withBug(h scoreHistory, fixes []scoreFixH, answers []int) scoreHistory {
	n := min(len(h.Bugs), 2)
	h.Bugs = append(slices.Clone(h.Bugs[:n]), fixes)
	h.Answers = append(slices.Clone(h.Answers[:n]), answers)
	return h
}

func bugByID(s scoreSeen, id string) (bugSeen, bool) {
	i := slices.IndexFunc(s.Bugs, func(b bugSeen) bool { return b.ID == id })
	if i < 0 {
		return bugSeen{}, false
	}
	return s.Bugs[i], true
}

// flipModel: each bug's flips in key order, couldn't-run, bugs in id order.
func flipModel(h scoreHistory) goracle.Trace[scoreSeen] {
	want := scoreSeen{Total: len(h.Bugs)}
	for b, fixes := range h.Bugs {
		v := flipVariants(fixes)
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		bs := bugSeen{ID: string(scoreIDs[b]), Flips: keys}
		for _, f := range fixes {
			bs.CouldNotRun = bs.CouldNotRun || runStopped(f.Run)
		}
		want.Bugs = append(want.Bugs, bs)
	}
	sort.Slice(want.Bugs, func(i, j int) bool { return want.Bugs[i].ID < want.Bugs[j].ID })
	return goracle.Trace[scoreSeen]{{Checkpoint: "score", Value: want}}
}

// flipCheck: the same flips in key order, each with the values of a fix
// where it flipped; the same couldn't-run marks.
func flipCheck(h scoreHistory, got, want goracle.Trace[scoreSeen]) *goracle.Violation {
	g, w := got[0].Value, want[0].Value
	if g.Panic != "" || len(g.Bugs) != len(w.Bugs) {
		return goracle.Differs("score", "stable flip", g, w)
	}
	for i, wb := range w.Bugs {
		gb := g.Bugs[i]
		if v := goracle.Differs("score", "stable flip", []any{gb.ID, gb.Flips, gb.CouldNotRun}, []any{wb.ID, wb.Flips, wb.CouldNotRun}); v != nil {
			return v
		}
		allowed := flipVariants(h.Bugs[slices.Index(scoreIDs, BugID(wb.ID))])
		for j, k := range gb.Flips {
			if !slices.Contains(allowed[k], gb.Variants[j]) {
				return &goracle.Violation{Law: "stable flip", Checkpoint: "score", Difference: fmt.Sprintf("%s %s carries values %d, flipped with %v", gb.ID, k, gb.Variants[j], allowed[k])}
			}
		}
	}
	return nil
}

func corruptScore(f func(*scoreSeen)) func(goracle.Trace[scoreSeen]) goracle.Trace[scoreSeen] {
	return func(tr goracle.Trace[scoreSeen]) goracle.Trace[scoreSeen] {
		f(&tr[0].Value)
		return tr
	}
}

var scoreStableFlip = goracle.Property[scoreHistory, scoreSeen]{
	ID: "bug-search.prefix.stable-flip",
	Law: goracle.Law{Name: "stable flip",
		Statement: "For every known bug, a failure found by exploring its fix^ is a stable flip when its replay fails on the snapshot and passes on the fix, and none of those runs couldn't run; a failure whose replay line lacks its variables is no flip, and its replays count as runs that couldn't run.",
		Authority: "docs/bug-search.md (a bug is caught when a failure it finds is a stable flip: it replays on the snapshot and does not replay on the fix; couldnt_run marks a bug where an exploration or a replay did not finish); score.go header; upstream bug-search.prefix.stable-flip.",
		Limits:    "Three bugs, two fixes each, a pool of seven failures."},
	Owns:     []string{"score.go#score"},
	Cases:    []goracle.Case[scoreHistory]{{Name: "witness", History: scoreWitness, Enters: scoreStates}},
	Generate: genScore, Runs: 100, Seeds: []uint64{20261124},
	States: scoreStates, Measured: placeboStates, Constructed: scoreConstructions,
	Model: flipModel, Driver: scoreDriver, Check: flipCheck,
	Calibrations: []goracle.Calibration[scoreHistory, scoreSeen]{
		{Name: "found after the snapshot counts", Case: "witness", Law: "stable flip", Corrupt: corruptScore(func(s *scoreSeen) {
			b := &s.Bugs[0] // L1
			b.Flips, b.Variants = []string{"p/h1", "q/h2"}, []int{0, 0}
		})},
		{Name: "values of no fix", Case: "witness", Law: "stable flip", Corrupt: corruptScore(func(s *scoreSeen) { s.Bugs[1].Variants[1] = 7 })},
		{Name: "lacking line runs", Case: "witness", Law: "stable flip", Corrupt: corruptScore(func(s *scoreSeen) { s.Bugs[0].CouldNotRun = false })},
	},
}

// caughtCheck: at most five flips per bug are shown, each a flip with a fix's
// values; caught follows the answers to the flips shown, or any flip without a judge.
func TestPrefixStableFlip(t *testing.T) { scoreStableFlip.Run(t) }

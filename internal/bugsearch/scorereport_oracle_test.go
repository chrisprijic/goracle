// This oracle owns what the prefix score reports beside its catches: the
// noise counts and placebo pairs, the quiet report, and that the score
// neither depends on arrival order nor fails to return. It owns
// score.go#score, score.go#reportLines and score.go#assertQuietAllowed.
//
//	score(bugs, nil).Bugs[0].NotOnSnapshot // → 1: a found failure that passes on the snapshot
//	score(bugs, nil).Placebo                // → 2 pairs, 1 couldn't run, 1 confounded, flipped L1
//	reportLines(s, true, lines)             // → the totals and "caught L1", never a key line
//	assertQuietAllowed(true, "test")        // → error: quiet is for train repos only
//	score(shuffled(bugs), v)                // → the same score as score(bugs, v)
//
// When is a placebo pair not noise? When fix^ is itself another bug's fix,
// the pair holds that fix, so a flip there is a catch: the pair is skipped
// and counted apart. A pair whose runs couldn't run is neither noise nor
// skipped: it is counted as a pair, and as one that couldn't run.
//
// The noise is the found failures that are not flips, split by which side
// broke the rule; the placebo pair is (fix^^, fix^) under the stable-flip rule.
//
// The laws. For every bug, the report counts the distinct found failures that
// still fail on the fix and those that pass on the snapshot; with placebo on
// it applies the stable-flip rule to each (fix^^, fix^) pair, counting skipped
// pairs by reason and pairs that couldn't run apart (noise). The quiet report
// holds counts and bug ids only, never key text, and quiet refuses a repo
// outside train (quiet report). The score is the same whatever order its bugs,
// fixes and found failures arrive in (order). Scoring and the full report
// return for every set of runs (no throw).
//
// The model reads the plan of score_oracle_test.go. The order law is a
// relation: the driver scores the plan and a copy with bugs, fixes and found
// failures reversed. No throw records a recovered panic.
//
// Limits: three bugs, two fixes each; replays are maps, so their order is not
// a choice the plan can make.
package bugsearch

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

type noiseBug struct {
	ID                            string
	NotOnSnapshot, StillFailOnFix int
}

type noiseSeen struct {
	Bugs    []noiseBug
	Placebo *placeboSeen
}

// noiseModel: distinct found failures per side; each placebo pair by its kind.
func noiseModel(h scoreHistory) goracle.Trace[noiseSeen] {
	var want noiseSeen
	for b, fixes := range h.Bugs {
		notOn, still := map[int]bool{}, map[int]bool{}
		for _, f := range fixes {
			for _, x := range f.Run.Found {
				if f.Run.Stopped || x.Lacks {
					continue
				}
				notOn[x.F] = notOn[x.F] || x.Snap == oPass
				still[x.F] = still[x.F] || x.Fix == oFail
			}
			if f.Placebo == 0 {
				continue
			}
			if want.Placebo == nil {
				want.Placebo = &placeboSeen{Flipped: []string{}}
			}
			p := want.Placebo
			switch {
			case f.Placebo == 2:
				p.Confounded++
			case f.Placebo == 3:
				p.NoGrandparent++
			case runStopped(f.PRun):
				p.Pairs++
				p.CouldNotRun++
			default:
				p.Pairs++
				if slices.ContainsFunc(f.PRun.Found, func(x scoreFound) bool { return isFlip(f.PRun, x) }) && !slices.Contains(p.Flipped, string(scoreIDs[b])) {
					p.Flipped = append(p.Flipped, string(scoreIDs[b]))
				}
			}
		}
		count := func(m map[int]bool) (n int) {
			for _, v := range m {
				if v {
					n++
				}
			}
			return n
		}
		want.Bugs = append(want.Bugs, noiseBug{string(scoreIDs[b]), count(notOn), count(still)})
	}
	slices.SortFunc(want.Bugs, func(a, b noiseBug) int { return strings.Compare(a.ID, b.ID) })
	if want.Placebo != nil {
		slices.Sort(want.Placebo.Flipped)
	}
	return goracle.Trace[noiseSeen]{{Checkpoint: "noise", Value: want}}
}

func noiseDriver(h scoreHistory, r *goracle.Recorder[noiseSeen]) error {
	scoreReach(h, r)
	s := scoreOnce(h, h.runs())
	got := noiseSeen{Placebo: s.Placebo}
	for _, b := range s.Bugs {
		got.Bugs = append(got.Bugs, noiseBug{b.ID, b.NotOnSnapshot, b.StillFailOnFix})
	}
	r.Observe("noise", got)
	return nil
}

var noiseWitness = scoreHistory{Bugs: [][]scoreFixH{
	{{Run: scoreRun{Found: []scoreFound{{F: 0, Snap: oPass, Fix: oFail}, {F: 1, Snap: oFail, Fix: oFail}}}, Placebo: 1,
		PRun: scoreRun{Found: []scoreFound{{F: 2, Snap: oFail, Fix: oPass}}}},
		{Run: scoreRun{Found: []scoreFound{{F: 0, Snap: oPass, Fix: oPass}}}, Placebo: 2}},
	{{Run: scoreRun{Found: []scoreFound{{F: 3, Lacks: true}}}, Placebo: 1, PRun: scoreRun{Found: []scoreFound{{F: 4, Snap: oStop, Fix: oPass}}}},
		{Run: scoreRun{Stopped: true}, Placebo: 3}},
}, Answers: [][]int{{0, 0, 0, 0, 0, 0, 0}, {0, 0, 0, 0, 0, 0, 0}}}

// cloneBugs copies the plan's fixes, so a construction never edits its base.
func cloneBugs(h scoreHistory) scoreHistory {
	bugs := make([][]scoreFixH, len(h.Bugs))
	for i, f := range h.Bugs {
		bugs[i] = slices.Clone(f)
	}
	h.Bugs = bugs
	return h
}

var noiseConstruction = goracle.Construction[scoreHistory]{Name: "every placebo kind", Enters: placeboStates, Build: func(h scoreHistory) scoreHistory {
	// A pair that couldn't run, one with no fix^^, and a confounded one.
	return withBug(h, append(slices.Clone(noiseWitness.Bugs[1]), scoreFixH{Placebo: 2}), noiseWitness.Answers[1])
}}

var scoreNoise = goracle.Property[scoreHistory, noiseSeen]{
	ID: "bug-search.prefix.noise",
	Law: goracle.Law{Name: "noise",
		Statement: "For every bug, the report gives the found failures that are not stable flips, those that still fail on the fix and those that do not fail on the snapshot; with placebo on, it applies the stable-flip rule to each (fix^^, fix^) pair, skipping and counting a pair whose fix^ is another bug's fix and a pair with no fix^^, and counting apart a pair whose runs couldn't run, which is neither noise nor skipped.",
		Authority: "docs/bug-search.md, prefix output (not_on_snapshot, still_fail_on_fix) and --placebo; score.go PlaceboScore; upstream bug-search.prefix.noise.",
		Limits:    "A placebo pair's kind is given by the plan; deciding it is the plan oracle's."},
	Owns:     []string{"score.go#score"},
	Cases:    []goracle.Case[scoreHistory]{{Name: "witness", History: noiseWitness, Enters: append(slices.Clone(placeboStates), "found after the snapshot", "a run that couldn't run", "a failure whose replay line lacks a variable")}},
	Generate: genScore, Runs: 100, Seeds: []uint64{20261124},
	States: placeboStates, Measured: scoreStates, Constructed: []goracle.Construction[scoreHistory]{noiseConstruction},
	Model: noiseModel, Driver: noiseDriver,
	Calibrations: []goracle.Calibration[scoreHistory, noiseSeen]{
		{Name: "couldn't-run pair as noise free", Case: "witness", Law: "noise", Corrupt: func(tr goracle.Trace[noiseSeen]) goracle.Trace[noiseSeen] {
			tr[0].Value.Placebo.CouldNotRun = 0
			return tr
		}},
		{Name: "counted per fix", Case: "witness", Law: "noise", Corrupt: func(tr goracle.Trace[noiseSeen]) goracle.Trace[noiseSeen] {
			tr[0].Value.Bugs[1].NotOnSnapshot = 2
			return tr
		}},
	},
}

type quietSeen struct {
	Refused   bool
	Lines     int
	KeyText   bool
	CaughtIDs string
}

// quietModel: train allows quiet; the report is the totals, the caught ids
// (unjudged: any flip) and the placebo line when placebo ran.
func quietModel(h scoreHistory) goracle.Trace[quietSeen] {
	var caught []string
	placebo := false
	for b, fixes := range h.Bugs {
		if len(flipVariants(fixes)) > 0 {
			caught = append(caught, string(scoreIDs[b]))
		}
		placebo = placebo || slices.ContainsFunc(fixes, func(f scoreFixH) bool { return f.Placebo > 0 })
	}
	slices.Sort(caught)
	ids := strings.Join(caught, ",")
	if ids == "" {
		ids = "-"
	}
	lines := 2
	if placebo {
		lines = 3
	}
	return goracle.Trace[quietSeen]{{Checkpoint: "quiet", Value: quietSeen{Refused: h.Test, Lines: lines, CaughtIDs: "caught " + ids}}}
}

func quietDriver(h scoreHistory, r *goracle.Recorder[quietSeen]) error {
	split := Train
	if h.Test {
		split = Test
		r.Reach("quiet outside train")
	}
	got := quietSeen{Refused: assertQuietAllowed(true, split) != nil}
	keyLines := map[BugID]string{"L1": "L1 | secret key text", "L2": "L2 | hidden key text", "L3": "L3 | private key text"}
	lines := reportLines(score(h.runs(), nil), true, keyLines)
	got.Lines = len(lines)
	for _, l := range lines {
		got.KeyText = got.KeyText || strings.Contains(l, "key text") || strings.Contains(l, "|")
	}
	if len(lines) > 1 {
		got.CaughtIDs = lines[1]
	}
	r.Observe("quiet", got)
	return nil
}

var scoreQuiet = goracle.Property[scoreHistory, quietSeen]{
	ID: "bug-search.prefix.quiet-report",
	Law: goracle.Law{Name: "quiet report",
		Statement: "For every score, the quiet report holds counts and bug ids only, never key text, and quiet mode refuses a repo outside train.",
		Authority: "docs/bug-search.md, prefix options (--quiet prints only the totals; allowed for train repos only); upstream bug-search.prefix.quiet-report.",
		Limits:    "Unjudged scores; the count line's wording is the CLI oracle's."},
	Owns:     []string{"score.go#reportLines", "score.go#assertQuietAllowed"},
	Cases:    []goracle.Case[scoreHistory]{{Name: "quiet outside train", History: scoreHistory{Test: true, Bugs: noiseWitness.Bugs, Answers: noiseWitness.Answers}, Enters: []string{"quiet outside train"}}},
	Generate: genScore, Runs: 60, Seeds: []uint64{20261124},
	States: []string{"quiet outside train"},
	Constructed: []goracle.Construction[scoreHistory]{{Name: "test split", Enters: []string{"quiet outside train"}, Build: func(h scoreHistory) scoreHistory {
		h.Test = true
		return h
	}}},
	Model: quietModel, Driver: quietDriver,
	Calibrations: []goracle.Calibration[scoreHistory, quietSeen]{
		{Name: "key line in quiet", Case: "quiet outside train", Law: "quiet report", Corrupt: func(tr goracle.Trace[quietSeen]) goracle.Trace[quietSeen] {
			tr[0].Value.KeyText, tr[0].Value.Lines = true, tr[0].Value.Lines+2
			return tr
		}},
		{Name: "test allowed", Case: "quiet outside train", Law: "quiet report", Corrupt: func(tr goracle.Trace[quietSeen]) goracle.Trace[quietSeen] {
			tr[0].Value.Refused = false
			return tr
		}},
	},
}

// reversed is the plan's runs arriving in the other order: bugs, fixes and found failures.
func reversed(h scoreHistory) []BugRuns {
	c := scoreHistory{Answers: h.Answers}
	for _, fixes := range h.Bugs {
		var fs []scoreFixH
		for _, f := range fixes {
			f.Run.Found, f.PRun.Found = slices.Clone(f.Run.Found), slices.Clone(f.PRun.Found)
			slices.Reverse(f.Run.Found)
			slices.Reverse(f.PRun.Found)
			fs = append([]scoreFixH{f}, fs...)
		}
		c.Bugs = append(c.Bugs, fs)
	}
	runs := c.runs()
	slices.Reverse(runs)
	return runs
}

func orderDriver(h scoreHistory, r *goracle.Recorder[scoreSeen]) error {
	if len(h.Bugs) > 1 && slices.ContainsFunc(h.Bugs, func(f []scoreFixH) bool { return len(f) > 1 }) {
		r.Reach("bugs and fixes to reorder")
	}
	r.Observe("score", scoreOnce(h, h.runs()))
	r.Observe("score", scoreOnce(h, reversed(h)))
	return nil
}

var scoreOrder = goracle.Property[scoreHistory, scoreSeen]{
	ID: "bug-search.prefix.order",
	Law: goracle.Law{Name: "order",
		Statement: "For every set of runs, the score is the same whatever order its bugs, fixes, found failures and replays arrive in.",
		Authority: "score.go bugFlips doc (arrival order never matters); upstream bug-search.prefix.order.",
		Limits:    "One reordering per history: everything reversed. Two runs can agree on a wrong score; the stable-flip and caught laws judge the values."},
	Owns:     []string{"score.go#score", "score.go#judgeRequests"},
	Cases:    []goracle.Case[scoreHistory]{{Name: "witness", History: scoreWitness, Enters: []string{"bugs and fixes to reorder"}}},
	Generate: genScore, Runs: 100, Seeds: []uint64{20261124},
	States: []string{"bugs and fixes to reorder"},
	Constructed: []goracle.Construction[scoreHistory]{{Name: "two of each", Enters: []string{"bugs and fixes to reorder"}, Build: func(h scoreHistory) scoreHistory {
		return withBug(withBug(h, scoreWitness.Bugs[0], scoreWitness.Answers[0]), scoreWitness.Bugs[0], scoreWitness.Answers[1])
	}}},
	Driver: orderDriver,
	Relation: func(_ scoreHistory, original, transformed goracle.Observation[scoreSeen]) *goracle.Violation {
		return goracle.Differs(transformed.Checkpoint, "order", transformed.Value, original.Value)
	},
	Calibrations: []goracle.Calibration[scoreHistory, scoreSeen]{
		{Name: "first fix's values win", Case: "witness", Law: "order", Corrupt: func(tr goracle.Trace[scoreSeen]) goracle.Trace[scoreSeen] {
			tr[1].Value.Bugs[1].Variants[0] = 1 - tr[1].Value.Bugs[1].Variants[0]
			return tr
		}},
	},
}

type throwSeen struct {
	Panic string
	Lines int
}

func throwDriver(h scoreHistory, r *goracle.Recorder[throwSeen]) (err error) {
	if !slices.ContainsFunc(h.Bugs, func(f []scoreFixH) bool {
		return slices.ContainsFunc(f, func(x scoreFixH) bool { return !x.Run.Stopped })
	}) {
		r.Reach("every run couldn't run")
	}
	got := throwSeen{}
	func() {
		defer func() {
			if p := recover(); p != nil {
				got.Panic = fmt.Sprint(p)
			}
		}()
		s := score(h.runs(), map[string]bool{})
		got.Lines = len(reportLines(s, false, map[BugID]string{}))
	}()
	r.Observe("returned", got)
	return nil
}

// throwModel: one line per bug, the totals and caught lines, a placebo line.
func throwModel(h scoreHistory) goracle.Trace[throwSeen] {
	n := len(h.Bugs) + 2
	if slices.ContainsFunc(h.Bugs, func(f []scoreFixH) bool {
		return slices.ContainsFunc(f, func(x scoreFixH) bool { return x.Placebo > 0 })
	}) {
		n++
	}
	return goracle.Trace[throwSeen]{{Checkpoint: "returned", Value: throwSeen{Lines: n}}}
}

var allStopped = scoreHistory{Bugs: [][]scoreFixH{{{Run: scoreRun{Stopped: true}, Placebo: 1, PRun: scoreRun{Stopped: true}}}, {{Run: scoreRun{Stopped: true}}}},
	Answers: [][]int{{2, 2, 2, 2, 2, 2, 2}, {2, 2, 2, 2, 2, 2, 2}}}

var scoreNoThrow = goracle.Property[scoreHistory, throwSeen]{
	ID: "bug-search.prefix.no-throw",
	Law: goracle.Law{Name: "no throw",
		Statement: "For every set of runs, including one where every run couldn't run, scoring and the full report return.",
		Authority: "Upstream bug-search.prefix.no-throw (scoring returns for every set of runs).",
		Limits:    "The report's line count is judged, not its text."},
	Owns:     []string{"score.go#score", "score.go#reportLines"},
	Cases:    []goracle.Case[scoreHistory]{{Name: "all stopped", History: allStopped, Enters: []string{"every run couldn't run"}}},
	Generate: genScore, Runs: 100, Seeds: []uint64{20261124},
	States: []string{"every run couldn't run"},
	Constructed: []goracle.Construction[scoreHistory]{{Name: "stop all", Enters: []string{"every run couldn't run"}, Build: func(h scoreHistory) scoreHistory {
		h = cloneBugs(h)
		for i := range h.Bugs {
			for j := range h.Bugs[i] {
				h.Bugs[i][j].Run = scoreRun{Stopped: true}
			}
		}
		return h
	}}},
	Model: throwModel, Driver: throwDriver,
	Calibrations: []goracle.Calibration[scoreHistory, throwSeen]{
		{Name: "panics", Case: "all stopped", Law: "no throw", Corrupt: func(tr goracle.Trace[throwSeen]) goracle.Trace[throwSeen] {
			tr[0].Value = throwSeen{Panic: "index out of range"}
			return tr
		}},
	},
}

func TestPrefixNoise(t *testing.T)       { scoreNoise.Run(t) }
func TestPrefixQuietReport(t *testing.T) { scoreQuiet.Run(t) }
func TestPrefixOrder(t *testing.T)       { scoreOrder.Run(t) }
func TestPrefixNoThrow(t *testing.T)     { scoreNoThrow.Run(t) }

// This oracle owns which bugs prefix counts as caught and which flips the
// judge is shown. It owns score.go#score and score.go#judgeRequests.
//
//	score([L1: a stable flip F], {L1 F: true}) // → L1 caught
//	score([L1: a stable flip F], nil)          // → L1 caught, no judge
//	judgeRequests(bugs) // → at most five flips per bug, one per law before any law gets a second
//
// The laws. For every bug, it is caught when the judge confirms one of at
// most five of its stable flips, each shown with a fix's own values and the
// bug's id, and with no judge, any stable flip counts (caught). For every
// bug with more than five flips, the five cover as many laws as it has, one
// per law before any gets a second (spread).
//
// The plans, model and driver are score_oracle_test.go's: each fix's found
// failures from a pool of seven over three properties, their variant values
// and replay outcomes, scored by score after judgeRequests. Which five flips
// the judge sees, and which fix's values a flip shown twice carries, are the
// scorer's choice: the checks accept any choice the law allows.
//
// Limits: three bugs, two fixes each, seven failures. Verdicts are given, not
// asked (the judge is its own oracle's).
package bugsearch

import (
	"fmt"
	"slices"
	"testing"

	"github.com/chrisprijic/goracle"
)

func caughtCheck(h scoreHistory, got, want goracle.Trace[scoreSeen]) *goracle.Violation {
	g, w := got[0].Value, want[0].Value
	bad := func(format string, args ...any) *goracle.Violation {
		return &goracle.Violation{Law: "caught", Checkpoint: "score", Difference: fmt.Sprintf(format, args...)}
	}
	if g.Panic != "" {
		return bad("panic %s", g.Panic)
	}
	var caught []string
	missing := 0
	for _, wb := range w.Bugs {
		b := slices.Index(scoreIDs, BugID(wb.ID))
		allowed := flipVariants(h.Bugs[b])
		gb, _ := bugByID(g, wb.ID)
		shown, yes := 0, 0
		for _, a := range g.Asked {
			if a.Bug != wb.ID {
				continue
			}
			shown++
			if !slices.Contains(allowed[a.Key], a.Variant) {
				return bad("%s shown %s with values %d, not a flip of it", a.Bug, a.Key, a.Variant)
			}
			ans := h.Answers[b][slices.IndexFunc(scorePool, func(p [2]string) bool { return p[0]+"/"+p[1] == a.Key })]
			yes += map[int]int{0: 1}[ans]
			missing += map[int]int{2: 1}[ans]
		}
		if h.Judge && shown != min(5, len(wb.Flips)) {
			return bad("%s shown %d of %d flips", wb.ID, shown, len(wb.Flips))
		}
		want := len(wb.Flips) > 0
		if h.Judge {
			want = yes > 0
			if gb.Judged != shown || gb.Confirmed != yes {
				return bad("%s judged %d/%d, shown %d confirmed %d", wb.ID, gb.Confirmed, gb.Judged, shown, yes)
			}
		}
		if gb.Caught != want {
			return bad("%s caught %v, want %v", wb.ID, gb.Caught, want)
		}
		if want {
			caught = append(caught, wb.ID)
		}
	}
	if !h.Judge && len(g.Asked) > 0 {
		return bad("no judge, yet %d asked", len(g.Asked))
	}
	return goracle.Differs("score", "caught", []any{g.Caught, g.JudgeMissing}, []any{append([]string{}, caught...), map[bool]int{true: missing}[h.Judge]})
}

var scoreCaught = goracle.Property[scoreHistory, scoreSeen]{
	ID: "bug-search.prefix.caught",
	Law: goracle.Law{Name: "caught",
		Statement: "For every bug, it is caught when the judge confirms one of at most five of its stable flips, each shown with the oracle's expected and actual values and the bug as the only candidate; with no judge, any stable flip counts.",
		Authority: "docs/bug-search.md, prefix output (CAUGHT, judged=confirmed/shown, the count of unanswered requests); score.go JudgePerBug; upstream bug-search.prefix.caught.",
		Limits:    "Which five flips and which fix's values are the scorer's choice; the check accepts any the law allows."},
	Owns:     []string{"score.go#score", "score.go#judgeRequests"},
	Cases:    []goracle.Case[scoreHistory]{{Name: "witness", History: scoreWitness, Enters: scoreStates}},
	Generate: genScore, Runs: 100, Seeds: []uint64{20261124},
	States: scoreStates, Measured: placeboStates, Constructed: scoreConstructions,
	Model: flipModel, Driver: scoreDriver, Check: caughtCheck,
	Calibrations: []goracle.Calibration[scoreHistory, scoreSeen]{
		{Name: "six shown", Case: "witness", Law: "caught", Corrupt: corruptScore(func(s *scoreSeen) { s.Asked = append(s.Asked, askSeen{"L1", "q/h3", 0}) })},
		{Name: "unanswered counts as yes", Case: "witness", Law: "caught", Corrupt: corruptScore(func(s *scoreSeen) { s.Caught = []string{"L1", "L2"} })},
	},
}

// spreadCheck: among a bug's shown flips, a law shows fewer than another's
// count minus one only when it has no more flips.
func spreadCheck(h scoreHistory, got, _ goracle.Trace[scoreSeen]) *goracle.Violation {
	g := got[0].Value
	for b, fixes := range h.Bugs {
		flips, shown := map[string]int{}, map[string]int{}
		for k := range flipVariants(fixes) {
			flips[k[:1]]++
		}
		for _, a := range g.Asked {
			if a.Bug == string(scoreIDs[b]) {
				shown[a.Key[:1]]++
			}
		}
		for p := range flips {
			for q := range shown {
				if shown[p] < min(flips[p], shown[q]-1) {
					return &goracle.Violation{Law: "spread", Checkpoint: "score", Difference: fmt.Sprintf("%s shows %v of flips %v", scoreIDs[b], shown, flips)}
				}
			}
		}
	}
	return nil
}

var scoreSpread = goracle.Property[scoreHistory, scoreSeen]{
	ID: "bug-search.prefix.spread",
	Law: goracle.Law{Name: "spread",
		Statement: "For every bug with more than five stable flips, the five it shows the judge cover as many different laws as it has, up to five: one per law before any law gets a second.",
		Authority: "score.go judged doc (up to five, one per property in turn); upstream bug-search.prefix.spread.",
		Limits:    "A property stands for its law here: the pool's failures share a law per property."},
	Owns:  []string{"score.go#judgeRequests"},
	Cases: []goracle.Case[scoreHistory]{{Name: "witness", History: scoreWitness, Enters: scoreStates}},
	Generate: func(t *goracle.Tape) scoreHistory {
		h := genScore(t)
		h.Judge = true
		return h
	},
	Runs: 60, Seeds: []uint64{20261124},
	States: scoreStates[:1], Measured: append(slices.Clone(scoreStates[1:]), placeboStates...), Constructed: scoreConstructions[:1],
	Model: flipModel, Driver: scoreDriver, Check: spreadCheck,
	Calibrations: []goracle.Calibration[scoreHistory, scoreSeen]{
		{Name: "first five in key order", Case: "witness", Law: "spread", Corrupt: corruptScore(func(s *scoreSeen) {
			s.Asked = []askSeen{{"L2", "p/h1", 0}, {"L2", "p/h2", 0}, {"L2", "p/h3", 0}, {"L2", "q/h1", 0}, {"L2", "q/h2", 0}}
		})},
	},
}

func TestPrefixCaught(t *testing.T) { scoreCaught.Run(t) }
func TestPrefixSpread(t *testing.T) { scoreSpread.Run(t) }

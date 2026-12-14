// This oracle owns the prefix plan: from the key's bugs to the runs prefix
// makes, each fix's placebo pair, the text the judge sees, and its answers
// as verdicts. It owns plan.go#explorations, plan.go#replays,
// plan.go#placebo, plan.go#requestText and plan.go#verdicts.
//
//	explorations([L1: pair{sha, before, after}]) // → one exploration of L1 on before (fix^)
//	replays(classes, RealSide, found, snap, after) // → each found failure on snap and on after
//	placebo({ParentSHA: another key fix}, keyShas) // → "confounded"; fix^ a root → "no fix^^"
//	requestText("L1 | adds", "L1", f)             // → law, history, values; L1's line the only candidate
//	verdicts(asked, {id: "L1"})                    // → true; "L2" or 3 → false; no answer → absent
//
// When is a placebo pair not a placebo? When the commit before the fix is
// itself a fix the key names, even an unusable bug's: the pair then holds
// that fix, so a flip there is a catch, not noise.
//
// The plan's parts are the exploration (fix^ per fix), the replay (each found
// failure with a full replay line, on the snapshot and on the after tree) and
// the judge's request (one failure, one candidate).
//
// The laws. For every usable bug, the plan explores each fix's fix^ and
// replays each failure found there on the snapshot and on that fix, except a
// failure whose replay line lacks its variables (what runs). For every fix,
// its placebo pair is confounded when fix^ is any fix the key names, and has
// no fix^^ when fix^ is a root (placebo). For every judge request, the judge
// sees the law, the shrunk history, the expected and actual values, and the
// bug's key line as the only candidate; its finding row holds the first 200
// code points of the history (judge text). For every request, it is confirmed
// only when the answer is that bug's id; any other answer is a no, and no
// answer is no verdict (verdicts).
//
// The model reads the plan: classes over a pool of shas and trees, what each
// exploration found, and each answer's kind. The drivers call the plan's
// functions with those inputs and record jobs, skips, texts and verdicts as
// labelled data.
//
// Limits: commit and tree names are given; resolving them in git, and which
// fix^^ trees prefix builds, belong to the CLI oracle. Bug ids are distinct.
package bugsearch

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

type planPair struct {
	SHA   int
	Found []int // scorePool indices; negative means the replay line lacks variables
}

type planHistory struct {
	Bugs [][]planPair
	// Parent[i]: fix i's parent is fix Parent[i] of the key (>= 0), a plain commit (-1), or a root (-2).
	Parent []int
	// Unusable[i]: fix i belongs to a bug the key lists as unusable.
	Unusable []bool
	Answers  []int
	Long     bool
}

func planSHA(i int) SHA { return fixSHAs[i%len(fixSHAs)] }

func (h planHistory) classes() ([]KeyClass, map[fixRef]Exploration) {
	var out []KeyClass
	found := map[fixRef]Exploration{}
	for b, pairs := range h.Bugs {
		c := KeyClass{ID: scoreIDs[b]}
		for _, p := range pairs {
			kp := KeyPair{SHA: planSHA(p.SHA), Before: "before-" + string(planSHA(p.SHA))[:4], After: "after-" + string(planSHA(p.SHA))[:4]}
			c.Pairs = append(c.Pairs, kp)
			var e Exploration
			for _, f := range p.Found {
				x := scoreFound{F: max(f, -f-1), Lacks: f < 0}.failure()
				e.Failures = append(e.Failures, x)
			}
			found[fixRef{c.ID, kp.SHA}] = e
		}
		out = append(out, c)
	}
	return out, found
}

type planJob struct {
	Bug, SHA, Side, Failure, Version, Tree string
}

type planSeen struct{ Explore, Replay []planJob }

// whatRunsModel: an exploration per fix on fix^, and for each found failure
// with a full replay line, a replay on the snapshot and one on the fix.
func whatRunsModel(h planHistory) goracle.Trace[planSeen] {
	want := planSeen{Explore: []planJob{}, Replay: []planJob{}}
	for b, pairs := range h.Bugs {
		for _, p := range pairs {
			sha := string(planSHA(p.SHA))
			want.Explore = append(want.Explore, planJob{Bug: string(scoreIDs[b]), SHA: sha, Side: "fix", Tree: "before-" + sha[:4]})
			for _, f := range p.Found {
				if f < 0 {
					continue
				}
				for _, v := range [][2]string{{"snapshot", "snap"}, {"fix", "after-" + sha[:4]}} {
					want.Replay = append(want.Replay, planJob{Bug: string(scoreIDs[b]), SHA: sha, Side: "fix", Failure: scoreKey(f), Version: v[0], Tree: v[1]})
				}
			}
		}
	}
	return goracle.Trace[planSeen]{{Checkpoint: "plan", Value: want}}
}

func whatRunsDriver(h planHistory, r *goracle.Recorder[planSeen]) error {
	classes, found := h.classes()
	got := planSeen{Explore: []planJob{}, Replay: []planJob{}}
	for _, e := range explorations(classes) {
		got.Explore = append(got.Explore, planJob{Bug: string(e.Bug), SHA: string(e.SHA), Side: string(e.Side), Tree: e.Tree})
	}
	for _, j := range replays(classes, RealSide, found, "snap", func(k KeyPair) string { return k.After }) {
		got.Replay = append(got.Replay, planJob{Bug: string(j.Bug), SHA: string(j.SHA), Side: string(j.Side),
			Failure: j.Failure.Property + "/" + j.Failure.History, Version: string(j.Version), Tree: j.Tree})
	}
	for _, pairs := range h.Bugs {
		for _, p := range pairs {
			if slices.ContainsFunc(p.Found, func(f int) bool { return f < 0 }) {
				r.Reach("a failure without a replay line")
			}
		}
		if len(pairs) > 1 {
			r.Reach("a bug with two fixes")
		}
	}
	r.Observe("plan", got)
	return nil
}

func genPlan(t *goracle.Tape) planHistory {
	var h planHistory
	n := 0
	for range 1 + t.Intn(3) {
		var pairs []planPair
		for range 1 + t.Intn(2) {
			p := planPair{SHA: n}
			n++
			for f := range scorePool {
				if t.Intn(3) == 0 {
					if t.Intn(5) == 0 {
						f = -f - 1
					}
					p.Found = append(p.Found, f)
				}
			}
			pairs = append(pairs, p)
		}
		h.Bugs = append(h.Bugs, pairs)
	}
	for range n {
		h.Parent = append(h.Parent, t.Intn(n+2)-2)
		h.Unusable = append(h.Unusable, t.Intn(4) == 0)
		h.Answers = append(h.Answers, t.Intn(6))
	}
	h.Long = t.Bool()
	return h
}

var planWitness = planHistory{
	Bugs:   [][]planPair{{{SHA: 0, Found: []int{0, -3, 4}}, {SHA: 1}}, {{SHA: 2, Found: []int{1}}}},
	Parent: []int{1, -2, -1}, Unusable: []bool{false, false, true}, Answers: []int{0, 1, 2, 3, 4, 5}, Long: true,
}

func corruptPlan(f func(*planSeen)) func(goracle.Trace[planSeen]) goracle.Trace[planSeen] {
	return func(tr goracle.Trace[planSeen]) goracle.Trace[planSeen] {
		f(&tr[0].Value)
		return tr
	}
}

var planWhatRuns = goracle.Property[planHistory, planSeen]{
	ID: "bug-search.prefix.what-runs",
	Law: goracle.Law{Name: "what runs",
		Statement: "For every usable bug, the plan explores each fix's fix^ and replays each failure found there on the snapshot and on that fix, except a failure whose replay line lacks its variables, which is not replayed.",
		Authority: "docs/bug-search.md (the command runs the oracle on the commit before each fix; a failure replays on the snapshot and on the fix); plan.go header; upstream bug-search.prefix.what-runs.",
		Limits:    "Unusable bugs never reach the plan: listing them apart is the key oracle's."},
	Owns:     []string{"plan.go#explorations", "plan.go#replays"},
	Cases:    []goracle.Case[planHistory]{{Name: "witness", History: planWitness, Enters: []string{"a failure without a replay line", "a bug with two fixes"}}},
	Generate: genPlan, Runs: 100, Seeds: []uint64{20261124},
	States: []string{"a failure without a replay line", "a bug with two fixes"},
	Constructed: []goracle.Construction[planHistory]{{Name: "witness bug", Enters: []string{"a failure without a replay line", "a bug with two fixes"}, Build: func(h planHistory) planHistory {
		h.Bugs = append(slices.Clone(h.Bugs[:min(2, len(h.Bugs))]), []planPair{{SHA: 4, Found: []int{-1, 2}}, {SHA: 5}})
		return h
	}}},
	Model: whatRunsModel, Driver: whatRunsDriver,
	Calibrations: []goracle.Calibration[planHistory, planSeen]{
		{Name: "explores the fix", Case: "witness", Law: "what runs", Corrupt: corruptPlan(func(s *planSeen) { s.Explore[0].Tree = "after-" + s.Explore[0].SHA[:4] })},
		{Name: "replays a lacking line", Case: "witness", Law: "what runs", Corrupt: corruptPlan(func(s *planSeen) {
			s.Replay = append(s.Replay, planJob{Bug: "L2", SHA: string(fixSHAs[0]), Side: "fix", Failure: "q/h1", Version: "snapshot", Tree: "snap"})
		})},
	},
}

type skipSeen struct{ Skips []string }

// placeboModel: fix^ a key fix (usable or not) confounds; fix^ a root has no fix^^.
func placeboModel(h planHistory) goracle.Trace[skipSeen] {
	want := skipSeen{Skips: []string{}}
	for _, p := range h.Parent {
		switch {
		case p >= 0:
			want.Skips = append(want.Skips, "confounded")
		case p == -2:
			want.Skips = append(want.Skips, "no fix^^")
		default:
			want.Skips = append(want.Skips, "run")
		}
	}
	return goracle.Trace[skipSeen]{{Checkpoint: "placebo", Value: want}}
}

// placeboDriver gives the rule each fix's parent sha and, when fix^ is not a
// root, a fix^^ tree, as prefix resolves them.
func placeboDriver(h planHistory, r *goracle.Recorder[skipSeen]) error {
	keyShas := map[SHA]bool{}
	for i := range h.Parent {
		keyShas[planSHA(i)] = true // unusable bugs' fixes are key fixes too
	}
	got := skipSeen{Skips: []string{}}
	for i, p := range h.Parent {
		in := placeboInput{fixRef: fixRef{"L1", planSHA(i)}, ParentSHA: SHA(fmt.Sprintf("%040d", i+1)), Grandparent: "grand"}
		switch {
		case p >= 0:
			in.ParentSHA = planSHA(p)
			if h.Unusable[p] {
				r.Reach("fix^ is an unusable bug's fix")
			}
		case p == -2:
			in.Grandparent = ""
			r.Reach("fix^ is a root")
		}
		s := placebo(in, keyShas)
		if s == "" {
			s = "run"
		}
		got.Skips = append(got.Skips, string(s))
	}
	r.Observe("placebo", got)
	return nil
}

var planPlacebo = goracle.Property[planHistory, skipSeen]{
	ID: "bug-search.prefix.placebo",
	Law: goracle.Law{Name: "placebo",
		Statement: "For every fix, its placebo pair (fix^^, fix^) is confounded when fix^ is any fix the key names, usable or not, and is listed as having no fix^^ when fix^ is a root commit.",
		Authority: "docs/bug-search.md --placebo; score.go PlaceboSkip; upstream bug-search.prefix.placebo.",
		Limits:    "Which fix^^ trees prefix builds (upstream bug-search.prefix.placebo-trees) is not judged here."},
	Owns:     []string{"plan.go#placebo"},
	Cases:    []goracle.Case[planHistory]{{Name: "witness", History: planWitness, Enters: []string{"fix^ is a root"}}},
	Generate: genPlan, Runs: 100, Seeds: []uint64{20261124},
	States: []string{"fix^ is an unusable bug's fix", "fix^ is a root"},
	Constructed: []goracle.Construction[planHistory]{{Name: "unusable parent and root", Enters: []string{"fix^ is an unusable bug's fix", "fix^ is a root"}, Build: func(h planHistory) planHistory {
		h.Parent = append(slices.Clone(h.Parent), 0, -2)
		h.Unusable = append(slices.Clone(h.Unusable), false, false)
		h.Unusable[0] = true
		return h
	}}},
	Model: placeboModel, Driver: placeboDriver,
	Calibrations: []goracle.Calibration[planHistory, skipSeen]{
		{Name: "a key fix as plain parent", Case: "witness", Law: "placebo", Corrupt: func(tr goracle.Trace[skipSeen]) goracle.Trace[skipSeen] {
			tr[0].Value.Skips[0] = "run"
			return tr
		}},
	},
}

type textSeen struct {
	Law, History, Difference bool
	Candidates               map[string]string
	Finding                  string
}

func planFailure(h planHistory) Failure {
	f := scoreFound{F: 2, Variant: 1}.failure()
	if h.Long {
		f.History = strings.Repeat("é", 150) + strings.Repeat("😀", 60)
	}
	return f
}

// textModel: the failure's own law, history and values; one candidate; the
// finding is the property and the history's first 200 code points.
func textModel(h planHistory) goracle.Trace[textSeen] {
	f := planFailure(h)
	hist := []rune(f.History)
	return goracle.Trace[textSeen]{{Checkpoint: "text", Value: textSeen{Law: true, History: true, Difference: true,
		Candidates: map[string]string{"L2": "L2 | adds a cap"}, Finding: string(hist[:min(200, len(hist))])}}}
}

func textDriver(h planHistory, r *goracle.Recorder[textSeen]) error {
	if h.Long {
		r.Reach("a history past the finding's cut")
	}
	f := planFailure(h)
	text, finding, cands := requestText("L2 | adds a cap", "L2", f)
	_, after, _ := strings.Cut(finding, f.Property+": ")
	r.Observe("text", textSeen{Law: strings.Contains(text, f.Law), History: strings.Contains(text, f.History),
		Difference: strings.Contains(text, f.Difference), Candidates: cands, Finding: after})
	return nil
}

var planJudgeText = goracle.Property[planHistory, textSeen]{
	ID: "bug-search.prefix.judge-text",
	Law: goracle.Law{Name: "judge text",
		Statement: "For every judge request, the judge sees the law, the shrunk history, the expected and actual values, and the bug's key line as the only candidate.",
		Authority: "docs/bug-search.md (--judge: how flips are judged); plan.go requestText doc; upstream bug-search.prefix.judge-text.",
		Limits:    "The values are the violation line the framework printed (the Go Difference). The labels around them are not judged."},
	Owns:  []string{"plan.go#requestText"},
	Cases: []goracle.Case[planHistory]{{Name: "long", History: planWitness, Enters: []string{"a history past the finding's cut"}}, {Name: "short", History: planHistory{}}},
	Generate: func(t *goracle.Tape) planHistory {
		return planHistory{Long: t.Bool()}
	},
	Runs: 10, Seeds: []uint64{20261124},
	States: []string{"a history past the finding's cut"},
	Constructed: []goracle.Construction[planHistory]{{Name: "long history", Enters: []string{"a history past the finding's cut"}, Build: func(h planHistory) planHistory {
		h.Long = true
		return h
	}}},
	Model: textModel, Driver: textDriver,
	Calibrations: []goracle.Calibration[planHistory, textSeen]{
		{Name: "every key line a candidate", Case: "short", Law: "judge text", Corrupt: func(tr goracle.Trace[textSeen]) goracle.Trace[textSeen] {
			tr[0].Value.Candidates = map[string]string{"L1": "L1 | x", "L2": "L2 | adds a cap"}
			return tr
		}},
		{Name: "byte cut", Case: "long", Law: "judge text", Corrupt: func(tr goracle.Trace[textSeen]) goracle.Trace[textSeen] {
			tr[0].Value.Finding = tr[0].Value.Finding[:200]
			return tr
		}},
	},
}

// Answer kinds: the bug's id, another id, "none", a number, null, no answer.
var answerKinds = []any{"own", "L9", "none", 3.0, nil, "absent"}

func verdictsModel(h planHistory) goracle.Trace[map[string]bool] {
	want := map[string]bool{}
	for i, a := range h.Answers {
		if i < len(scorePool) && a != 5 {
			want[fmt.Sprintf("L1 %s", scoreKey(i))] = a == 0
		}
	}
	return goracle.Trace[map[string]bool]{{Checkpoint: "verdicts", Value: want}}
}

func verdictsDriver(h planHistory, r *goracle.Recorder[map[string]bool]) error {
	var asked []JudgeAsk
	answers := map[string]any{}
	labels := map[string]string{}
	for i, a := range h.Answers {
		if i >= len(scorePool) {
			break
		}
		x := JudgeAsk{Bug: "L1", Failure: scoreFound{F: i}.failure()}
		asked = append(asked, x)
		labels[requestKey(x.Bug, x.Failure)] = fmt.Sprintf("L1 %s", scoreKey(i))
		switch {
		case a == 0:
			answers[requestKey(x.Bug, x.Failure)] = "L1"
		case a != 5:
			answers[requestKey(x.Bug, x.Failure)] = answerKinds[a]
		}
		if a >= 3 && a < 5 {
			r.Reach("an answer that is no string")
		}
	}
	got := map[string]bool{}
	for k, v := range verdicts(asked, answers) {
		got[labels[k]] = v
	}
	r.Observe("verdicts", got)
	return nil
}

var planVerdicts = goracle.Property[planHistory, map[string]bool]{
	ID: "bug-search.prefix.verdicts",
	Law: goracle.Law{Name: "verdicts",
		Statement: "For every judge request, it is confirmed only when the judge answers with that bug's id; any other answer is a no, and no answer is no verdict.",
		Authority: "plan.go verdicts doc; docs/bug-search.md (the count of unanswered requests); upstream bug-search.prefix.verdicts.",
		Limits:    "Up to seven requests of one bug."},
	Owns:     []string{"plan.go#verdicts"},
	Cases:    []goracle.Case[planHistory]{{Name: "every kind", History: planWitness, Enters: []string{"an answer that is no string"}}},
	Generate: genPlan, Runs: 60, Seeds: []uint64{20261124},
	States: []string{"an answer that is no string"},
	Constructed: []goracle.Construction[planHistory]{{Name: "null answer", Enters: []string{"an answer that is no string"}, Build: func(h planHistory) planHistory {
		h.Answers = append([]int{4}, h.Answers...)
		return h
	}}},
	Model: verdictsModel, Driver: verdictsDriver,
	Calibrations: []goracle.Calibration[planHistory, map[string]bool]{
		{Name: "none read as no answer", Case: "every kind", Law: "verdicts", Corrupt: func(tr goracle.Trace[map[string]bool]) goracle.Trace[map[string]bool] {
			delete(tr[0].Value, "L1 q/h1")
			return tr
		}},
		{Name: "any string confirms", Case: "every kind", Law: "verdicts", Corrupt: func(tr goracle.Trace[map[string]bool]) goracle.Trace[map[string]bool] {
			tr[0].Value["L1 p/h2"] = true
			return tr
		}},
	},
}

func TestPrefixWhatRuns(t *testing.T)  { planWhatRuns.Run(t) }
func TestPrefixPlacebo(t *testing.T)   { planPlacebo.Run(t) }
func TestPrefixJudgeText(t *testing.T) { planJudgeText.Run(t) }
func TestPrefixVerdicts(t *testing.T)  { planVerdicts.Run(t) }

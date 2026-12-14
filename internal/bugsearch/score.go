package bugsearch

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// The prefix score: for each bug and each of its fixes, the oracle explored
// fix^ and every failure it found was replayed on the snapshot and on the
// fix. A stable flip fails on the snapshot and passes on the fix. Pure.

// Replay selects one failure again: the package, the failing test's full
// name (run alone), and the framework's replay variables.
type Replay struct {
	// Package is the oracle package's folder, slash-relative to the tree.
	Package string            `json:"package"`
	Test    string            `json:"test"`
	Env     map[string]string `json:"env,omitempty"`
	// Lacks names what the failure's replay line lacks: kept, not replayed.
	Lacks []string `json:"lacks,omitempty"`
}

// Failure is one law violation an exploration found.
type Failure struct {
	// Property is the property's id; Law the law it broke.
	Property, Law string
	// History is the shrunk counterexample as the framework printed it.
	History string
	// Difference is the violation's own line: the checkpoint and the difference.
	Difference string
	Replay     Replay
}

// Exploration is what an oracle run on fix^ found, or why it couldn't run.
type Exploration struct {
	Failures    []Failure
	CouldNotRun string
}

// ReplayResult is a replay's verdict, or why it couldn't run.
type ReplayResult struct {
	Failed      bool
	CouldNotRun string
}

func (r ReplayResult) fail() bool { return r.CouldNotRun == "" && r.Failed }
func (r ReplayResult) pass() bool { return r.CouldNotRun == "" && !r.Failed }

// Replays maps a failure key to its replay on one version.
type Replays map[string]ReplayResult

// PlaceboSkip is why a placebo pair was not run.
type PlaceboSkip string

const (
	// Confounded: fix^ is a fix the key names.
	Confounded PlaceboSkip = "confounded"
	// NoGrandparent: fix^ is a root commit.
	NoGrandparent PlaceboSkip = "no fix^^"
)

// PlaceboRuns are the runs on (fix^^, fix^), unless Skip says why there are none.
type PlaceboRuns struct {
	Skip            PlaceboSkip
	Explore         Exploration
	Snapshot, After Replays
}

// FixRuns are one fix's exploration and replays.
type FixRuns struct {
	Explore       Exploration
	Snapshot, Fix Replays
	Placebo       *PlaceboRuns
}

// BugRuns are one bug's runs, one per fix.
type BugRuns struct {
	ID    BugID
	Fixes []FixRuns
}

// BugScore is one bug's line of the report.
type BugScore struct {
	ID     BugID
	Caught bool
	// Flips are the distinct stable flips in key order.
	Flips []Failure
	// Judged flips were shown to the judge; Confirmed it accepted.
	Judged, Confirmed int
	CouldNotRun       bool
	// StillFailOnFix and NotOnSnapshot count found failures.
	StillFailOnFix, NotOnSnapshot int
}

// PlaceboScore summarizes the placebo pairs.
type PlaceboScore struct {
	Pairs, CouldNotRun, Confounded, NoGrandparent int
	Flipped                                       []BugID
}

// PrefixScore is the oracle's catch on one repo.
type PrefixScore struct {
	Total        int
	Caught       []BugID
	Bugs         []BugScore
	Judged       bool
	JudgeMissing int
	Placebo      *PlaceboScore
}

// JudgePerBug bounds the stable flips a bug shows the judge.
const JudgePerBug = 5

func failureKey(f Failure) string { return jsonText([]string{f.Property, f.History}) }

// requestKey is the id of a judge request: the bug and the failure.
func requestKey(bug BugID, f Failure) string { return string(bug) + "\x00" + failureKey(f) }

func found(e Exploration) map[string]Failure {
	out := map[string]Failure{}
	for _, f := range e.Failures {
		out[failureKey(f)] = f
	}
	return out
}

// runCouldNotRun: the exploration, or a replay of a failure it found, couldn't run.
func runCouldNotRun(e Exploration, before, after Replays) bool {
	if e.CouldNotRun != "" {
		return true
	}
	for k, f := range found(e) {
		if len(f.Replay.Lacks) > 0 || before[k].CouldNotRun != "" || after[k].CouldNotRun != "" {
			return true
		}
	}
	return false
}

func flipsOf(e Exploration, before, after Replays) map[string]Failure {
	out := map[string]Failure{}
	for k, f := range found(e) {
		if b, ok := before[k]; ok && b.fail() {
			if a, ok := after[k]; ok && a.pass() {
				out[k] = f
			}
		}
	}
	return out
}

// bugFlips are a bug's stable flips in key order; of several fixes' versions
// of one failure, the first in evidence order, so arrival order never matters.
func bugFlips(b BugRuns) []Failure {
	all := map[string]map[string]Failure{}
	for _, f := range b.Fixes {
		for k, x := range flipsOf(f.Explore, f.Snapshot, f.Fix) {
			if all[k] == nil {
				all[k] = map[string]Failure{}
			}
			all[k][jsonText([]any{x.Law, x.Difference, x.Replay})] = x
		}
	}
	var out []Failure
	for _, k := range sortedKeys(all) {
		out = append(out, all[k][sortedKeys(all[k])[0]])
	}
	return out
}

func inIDOrder(bugs []BugRuns) []BugRuns {
	out := slices.Clone(bugs)
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// judged are the flips a bug shows the judge: up to five, one per property in turn.
func judged(flips []Failure) []Failure {
	type ranked struct {
		f    Failure
		rank int
	}
	seen := map[string]int{}
	rs := make([]ranked, len(flips))
	for i, f := range flips {
		rs[i] = ranked{f, seen[f.Property]}
		seen[f.Property]++
	}
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].rank < rs[j].rank })
	var out []Failure
	for _, r := range rs[:min(len(rs), JudgePerBug)] {
		out = append(out, r.f)
	}
	return out
}

// JudgeAsk is one flip shown to the judge.
type JudgeAsk struct {
	Bug     BugID
	Failure Failure
}

func judgeRequests(bugs []BugRuns) []JudgeAsk {
	var out []JudgeAsk
	for _, b := range inIDOrder(bugs) {
		for _, f := range judged(bugFlips(b)) {
			out = append(out, JudgeAsk{b.ID, f})
		}
	}
	return out
}

// score scores the runs; verdicts maps request keys to the judge's verdict
// (absent: no answer). Without verdicts, any stable flip counts.
func score(bugs []BugRuns, verdicts map[string]bool) PrefixScore {
	s := PrefixScore{Judged: verdicts != nil}
	for _, b := range inIDOrder(bugs) {
		flips := bugFlips(b)
		bs := BugScore{ID: b.ID, Flips: flips, Caught: len(flips) > 0}
		if verdicts != nil {
			for _, f := range judged(flips) {
				bs.Judged++
				v, ok := verdicts[requestKey(b.ID, f)]
				if !ok {
					s.JudgeMissing++
				} else if v {
					bs.Confirmed++
				}
			}
			bs.Caught = bs.Confirmed > 0
		}
		seen := func(side func(FixRuns) Replays, want func(ReplayResult) bool) int {
			keys := map[string]bool{}
			for _, f := range b.Fixes {
				for k := range found(f.Explore) {
					if r, ok := side(f)[k]; ok && want(r) {
						keys[k] = true
					}
				}
			}
			return len(keys)
		}
		bs.StillFailOnFix = seen(func(f FixRuns) Replays { return f.Fix }, ReplayResult.fail)
		bs.NotOnSnapshot = seen(func(f FixRuns) Replays { return f.Snapshot }, ReplayResult.pass)
		for _, f := range b.Fixes {
			bs.CouldNotRun = bs.CouldNotRun || runCouldNotRun(f.Explore, f.Snapshot, f.Fix)
		}
		s.Bugs = append(s.Bugs, bs)
		if bs.Caught {
			s.Caught = append(s.Caught, b.ID)
		}
	}
	s.Total = len(s.Bugs)
	for _, b := range bugs {
		for _, f := range b.Fixes {
			if f.Placebo == nil {
				continue
			}
			if s.Placebo == nil {
				s.Placebo = &PlaceboScore{}
			}
			p := f.Placebo
			switch {
			case p.Skip == Confounded:
				s.Placebo.Confounded++
			case p.Skip == NoGrandparent:
				s.Placebo.NoGrandparent++
			case runCouldNotRun(p.Explore, p.Snapshot, p.After):
				s.Placebo.Pairs++
				s.Placebo.CouldNotRun++
			default:
				s.Placebo.Pairs++
				if len(flipsOf(p.Explore, p.Snapshot, p.After)) > 0 && !slices.Contains(s.Placebo.Flipped, b.ID) {
					s.Placebo.Flipped = append(s.Placebo.Flipped, b.ID)
				}
			}
		}
	}
	if s.Placebo != nil {
		slices.Sort(s.Placebo.Flipped)
	}
	return s
}

// assertQuietAllowed refuses a quiet report for a repo outside train.
func assertQuietAllowed(quiet bool, split Split) error {
	if quiet && split != Train {
		return fmt.Errorf("--quiet is for train repos only (this repo is %s)", split)
	}
	return nil
}

func idList(ids []BugID) string {
	if len(ids) == 0 {
		return "-"
	}
	s := make([]string, len(ids))
	for i, id := range ids {
		s[i] = string(id)
	}
	return strings.Join(s, ",")
}

// reportLines: one line per bug with its key line (none when quiet), then the totals.
func reportLines(s PrefixScore, quiet bool, lines map[BugID]string) []string {
	var out []string
	if !quiet {
		for _, b := range s.Bugs {
			verdict, stopped := "missed", ""
			if b.Caught {
				verdict = "CAUGHT"
			}
			if b.CouldNotRun {
				stopped = " couldnt_run"
			}
			out = append(out, fmt.Sprintf("%s\t%s\tflips=%d judged=%d/%d not_on_snapshot=%d still_fail_on_fix=%d%s\t%s",
				b.ID, verdict, len(b.Flips), b.Confirmed, b.Judged, b.NotOnSnapshot, b.StillFailOnFix, stopped, lines[b.ID]))
		}
	}
	how := "stable flips, unjudged"
	if s.Judged {
		how = fmt.Sprintf("judge-confirmed stable flips, %d unanswered", s.JudgeMissing)
	}
	out = append(out, fmt.Sprintf("oracle catches %d/%d bugs (%s)", len(s.Caught), s.Total, how), "caught "+idList(s.Caught))
	if p := s.Placebo; p != nil {
		out = append(out, fmt.Sprintf("placebo: bugs that flip without their fix: %s (from %d pairs, %d of which couldn't run; %d skipped: fix^ is another bug's fix; %d without fix^^: fix^ is a root commit)",
			idList(p.Flipped), p.Pairs, p.CouldNotRun, p.Confounded, p.NoGrandparent))
	}
	return out
}

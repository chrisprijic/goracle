package bugsearch

import (
	"fmt"
	"strings"
)

// The prefix plan: which runs a key needs, each fix's placebo pair, what the
// judge sees and its answers as verdicts. Pure; the command runs the jobs.

// fixRef names one fix of one bug.
type fixRef struct {
	Bug BugID
	SHA SHA
}

// Side says which pair a run belongs to: the real (fix^, fix) or the placebo (fix^^, fix^).
type Side string

const (
	RealSide    Side = "fix"
	PlaceboSide Side = "placebo"
)

// Version says which tree a replay runs on.
type Version string

const (
	OnSnapshot Version = "snapshot"
	OnFix      Version = "fix"
)

// exploreJob is one exploration: the oracle on a tree for one fix.
type exploreJob struct {
	fixRef
	Side Side
	Tree string
}

// replayJob replays one found failure on one version.
type replayJob struct {
	fixRef
	Side    Side
	Failure Failure
	Version Version
	Tree    string
}

func (r replayJob) key() string {
	return strings.Join([]string{string(r.Side), string(r.Bug), string(r.SHA), string(r.Version), failureKey(r.Failure)}, "\x00")
}

// explorations: each fix's parent.
func explorations(classes []KeyClass) []exploreJob {
	var out []exploreJob
	for _, c := range classes {
		for _, p := range c.Pairs {
			out = append(out, exploreJob{fixRef{c.ID, p.SHA}, RealSide, p.Before})
		}
	}
	return out
}

// replays: each found failure with a full replay line, on the snapshot and on after.
func replays(classes []KeyClass, side Side, found map[fixRef]Exploration, snapshot string, after func(KeyPair) string) []replayJob {
	var out []replayJob
	for _, c := range classes {
		for _, p := range c.Pairs {
			ref := fixRef{c.ID, p.SHA}
			for _, f := range found[ref].Failures {
				if len(f.Replay.Lacks) > 0 {
					continue
				}
				out = append(out, replayJob{ref, side, f, OnSnapshot, snapshot}, replayJob{ref, side, f, OnFix, after(p)})
			}
		}
	}
	return out
}

// placeboInput is one fix's placebo facts.
type placeboInput struct {
	fixRef
	ParentSHA SHA
	// Grandparent is fix^^'s tree; empty when fix^ is a root commit or a key fix.
	Grandparent string
}

// placebo: a fix's pair is confounded when fix^ is a fix the key names, has
// no fix^^ at a root, else runs on fix^^'s tree (an empty skip).
func placebo(f placeboInput, keyShas map[SHA]bool) PlaceboSkip {
	switch {
	case keyShas[f.ParentSHA]:
		return Confounded
	case f.Grandparent == "":
		return NoGrandparent
	}
	return ""
}

// requestText is what the judge sees for a flip: the failure, with the bug's key line the only candidate.
func requestText(keyLine string, bug BugID, f Failure) (text, finding string, candidates map[string]string) {
	text = strings.Join([]string{
		"Law: " + f.Law,
		"Property: " + f.Property,
		"History: " + f.History,
		"Violation (before the fix): " + f.Difference,
	}, "\n")
	finding = fmt.Sprintf("oracle | %s: %s", f.Property, codePointSlice(f.History, 200))
	return text, finding, map[string]string{string(bug): keyLine}
}

// verdicts: true when the answer is the bug's id, false for another answer, absent for none.
func verdicts(asked []JudgeAsk, answers map[string]any) map[string]bool {
	out := map[string]bool{}
	for _, a := range asked {
		k := requestKey(a.Bug, a.Failure)
		if v, ok := answers[k]; ok {
			out[k] = v == string(a.Bug)
		}
	}
	return out
}

// This oracle owns how a prefix run reads a replay: a replay's run record
// (its go test -json events and evidence, read by packageRecord) as a
// verdict. It owns oracle.go#replayResult.
//
//	replayResult(record, TestO/t1 failed with a violation) // → fail
//	replayResult(record, TestO/t9)                         // → couldn't run: the replay selected no test
//
// The law. For every replay's run record, the replay fails when its selected
// test failed with a law violation, passes when it passed, and couldn't run
// otherwise (a load failure, the time limit, another error, or no test
// selected) (replay).
//
// The records are those of prefixrun_oracle_test.go (runRecordOf), the
// selected test one subtest by name.
//
// Limits: up to four subtests. A failed check's reason need only name TestO.
package bugsearch

import (
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

func replayModel(h runH) goracle.Trace[string] {
	if why := runCouldNot(h); why != nil {
		return goracle.Trace[string]{{Checkpoint: "replay", Value: "couldn't run: " + strings.Join(why, " ")}}
	}
	out := "couldn't run: selected no test"
	if h.Select < len(h.Tests) {
		switch h.Tests[h.Select].Kind {
		case kPass:
			out = "pass"
		case kViolation:
			out = "fail"
		}
	}
	return goracle.Trace[string]{{Checkpoint: "replay", Value: out}}
}

func replayDriver(h runH, r *goracle.Recorder[string]) error {
	if runCouldNot(h) == nil && (h.Select >= len(h.Tests) || h.Tests[h.Select].Kind == kSkip) {
		r.Reach("no test selected")
	}
	res := replayResult(runRecordOf(h), Failure{Replay: Replay{Package: "./o", Test: runTestName(h.Select)}})
	switch {
	case res.CouldNotRun != "":
		r.Observe("replay", "couldn't run: "+res.CouldNotRun)
	case res.Failed:
		r.Observe("replay", "fail")
	default:
		r.Observe("replay", "pass")
	}
	return nil
}

// replayCheck: the verdict, and a reason that carries each owed part.
func replayCheck(_ runH, got, want goracle.Trace[string]) *goracle.Violation {
	g, w := got[0].Value, want[0].Value
	if rest, ok := strings.CutPrefix(w, "couldn't run: "); ok {
		parts := strings.Fields(rest)
		if strings.HasPrefix(g, "couldn't run: ") && !slices.ContainsFunc(parts, func(p string) bool { return !strings.Contains(g, p) }) {
			return nil
		}
	}
	return goracle.Differs("replay", "replay", g, w)
}

var prefixReplay = goracle.Property[runH, string]{
	ID: "bug-search.prefix.replay",
	Law: goracle.Law{Name: "replay",
		Statement: "For every replay's run record, the replay fails when its selected test failed with a law violation, passes when it passed, and couldn't run otherwise (a load failure, the time limit, another error, or no test selected).",
		Authority: "oracle.go replayResult. Upstream decision: confirm each found failure by exact replay on the snapshot and on the fix.",
		Limits:    "The replay selects one subtest by name. The record holds what ran."},
	Owns:     []string{"oracle.go#replayResult"},
	Generate: genRunH, Runs: 200, Seeds: []uint64{20261123},
	States: []string{"no test selected"},
	Constructed: []goracle.Construction[runH]{{Name: "no test selected", Enters: []string{"no test selected"}, Build: func(g runH) runH {
		return runH{Tests: []runTest{{Kind: kSkip}, {Kind: kPass}}, Select: 0}
	}}},
	Model: replayModel, Driver: replayDriver, Check: replayCheck,
	Calibrations: []goracle.Calibration[runH, string]{{Name: "a replay that selected nothing passes", Case: "no test selected", Law: "replay", Corrupt: func(tr goracle.Trace[string]) goracle.Trace[string] {
		tr[0].Value = "pass"
		return tr
	}}},
}

func TestPrefixReplay(t *testing.T) { prefixReplay.Run(t) }

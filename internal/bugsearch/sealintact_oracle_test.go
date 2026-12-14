// This oracle owns the refusal of a sealed snapshot changed after its seal:
// seal.go#assertSnapshotIntact, as verify.go#Verify and prefix.go#Prefix
// call it before anything runs.
//
//	assertSnapshotIntact(repo) // → after a.txt changed and new.txt added: changed: a.txt, added: new.txt
//	Verify(repo, o)            // → the same refusal: refusing to score
//	Prefix(o)                  // → the same refusal
//	Verify(repo, o)            // → snapshot removed: every sealed path removed
//	Prefix(o)                  // → no marker: not finished, naming goracle bug-search snapshot alpha
//
// The laws. For every sealed snapshot changed after sealing, verify and
// prefix refuse it, and the intact check names every changed, added and
// removed path (a removed snapshot is refused, with every sealed path
// removed), and a snapshot with no marker, or a marker without its digest,
// is refused as not finished, naming the snapshot command (intact). For
// every sealed snapshot changed after sealing, verify refuses to score and
// names every changed, added and removed path (sealed).
//
// A history is a list of edits made after the seal, with the snapshot made
// writable again as an operator would: change, add, remove, drop an execute
// bit, retarget a link, change a file in node_modules, remove the snapshot,
// remove the marker, or empty the marker's digest. The model applies the
// edits to the sealed entries and lists what differs. A run that is not
// refused fails later on the missing key, which reads as not refused.
//
// Limits: one fixed tree of five sealed entries. The run past the check is
// not judged here.
package bugsearch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

// The edits: 0 change a.txt, 1 add new.txt, 2 remove bin/run.sh, 3 drop the execute bit,
// 4 retarget ln, 5 change node_modules, 6 remove the snapshot, 7 remove the marker, 8 empty the digest.

type intactSeen struct{ Check, Verify, Prefix []string }

// readRefusal reads an error as the paths it names under each label, or why it refused.
func readRefusal(err error) []string {
	if err == nil {
		return []string{"not refused"}
	}
	msg := err.Error()
	if strings.Contains(msg, "no finished snapshot") || strings.Contains(msg, "is not finished") {
		if strings.Contains(msg, "goracle bug-search snapshot alpha") {
			return []string{"not finished, naming the snapshot command"}
		}
		return []string{"not finished: " + msg}
	}
	if !strings.Contains(msg, "refusing to score") {
		return []string{"not refused"}
	}
	out := []string{}
	if strings.Contains(msg, " is missing") {
		out = append(out, "missing")
	}
	body, _, _ := strings.Cut(msg, ". Rebuild the snapshot")
	return append(out, strings.Split(body, "; ")[1:]...)
}

func intactModel(edits []int) goracle.Trace[intactSeen] {
	entries := map[string]string{"a.txt": "file:0:alpha", "bin/run.sh": "file:1:run", "ln": "link:a.txt", "long.txt": "file:0:long", "dir/node_modules": "file:0:named"}
	sealed := map[string]string{}
	for k, v := range entries {
		sealed[k] = v
	}
	var why []string
	for _, e := range edits {
		switch e {
		case 0:
			entries["a.txt"] = "file:0:beta"
		case 1:
			entries["new.txt"] = "file:0:new"
		case 2:
			delete(entries, "bin/run.sh")
		case 3:
			if _, ok := entries["bin/run.sh"]; ok {
				entries["bin/run.sh"] = "file:0:run"
			}
		case 4:
			entries["ln"] = "link:long.txt"
		case 6:
			if why == nil {
				why = []string{"missing", "removed: " + strings.Join(sortedKeys(sealed), ", ")}
			}
		case 7, 8:
			why = []string{"not finished, naming the snapshot command"}
		}
	}
	if slices.Contains(edits, 7) || slices.Contains(edits, 8) {
		why = []string{"not finished, naming the snapshot command"}
	}
	if why == nil {
		var changed, added, removed []string
		for _, k := range sortedKeys(sealed) {
			if v, ok := entries[k]; !ok {
				removed = append(removed, k)
			} else if v != sealed[k] {
				changed = append(changed, k)
			}
		}
		for _, k := range sortedKeys(entries) {
			if _, ok := sealed[k]; !ok {
				added = append(added, k)
			}
		}
		why = []string{}
		for _, l := range []struct {
			label string
			names []string
		}{{"changed", changed}, {"added", added}, {"removed", removed}} {
			if len(l.names) > 0 {
				why = append(why, l.label+": "+strings.Join(l.names, ", "))
			}
		}
		if len(why) == 0 {
			why = []string{"not refused"}
		}
	}
	return goracle.Trace[intactSeen]{{Checkpoint: "refusals", Value: intactSeen{Check: why, Verify: why, Prefix: why}}}
}

func intactRun(edits []int, r interface{ Reach(string) }) (intactSeen, error) {
	for _, e := range edits {
		switch {
		case e <= 4:
			r.Reach("a path changed outside node_modules")
		case e == 6:
			r.Reach("a removed snapshot")
		case e >= 7:
			r.Reach("an unfinished marker")
		}
	}
	dir, err := os.MkdirTemp("", "seal-intact-")
	if err != nil {
		return intactSeen{}, err
	}
	defer removeTree(dir)
	up := filepath.Join(dir, "up")
	shas, err := upstreamRepo(up, []upFile{{Path: "a.txt", Text: "alpha"}, {Path: "bin/run.sh", Text: "run", Mode: 1},
		{Path: "ln", Text: "a.txt", Mode: 2}, {Path: "long.txt", Text: "long"}, {Path: "dir/node_modules", Text: "named"},
		{Path: "node_modules/pkg/index.js", Text: "module"}})
	if err != nil {
		return intactSeen{}, err
	}
	cache := filepath.Join(dir, "cache")
	repo := snapRepo(cache, up, shas[0])
	if _, err := Snapshot(repo, snapOpts(cache, false)); err != nil {
		return intactSeen{}, err
	}
	makeWritable(repo.Snap)
	at := func(p string) string { return filepath.Join(repo.Snap, p) }
	write := func(p, text string) error {
		_ = os.Chmod(at(p), 0o644)
		return os.WriteFile(at(p), []byte(text), 0o644)
	}
	for _, e := range edits {
		var err error
		switch e {
		case 0:
			err = write("a.txt", "beta")
		case 1:
			err = write("new.txt", "new")
		case 2:
			err = os.Remove(at("bin/run.sh"))
		case 3:
			if _, serr := os.Stat(at("bin/run.sh")); serr == nil {
				err = os.Chmod(at("bin/run.sh"), 0o444)
			}
		case 4:
			if err = os.Remove(at("ln")); err == nil {
				err = os.Symlink("long.txt", at("ln"))
			}
		case 5:
			err = write("node_modules/pkg/index.js", "module 2")
		case 6:
			err = removeTree(repo.Snap)
		case 7:
			err = os.RemoveAll(repo.Done)
		case 8:
			var d SnapDone
			data, rerr := os.ReadFile(repo.Done)
			if rerr == nil && json.Unmarshal(data, &d) == nil {
				d.ContentHash = ""
				err = writeJSON(repo.Done, d)
			}
		}
		if err != nil {
			return intactSeen{}, err
		}
	}
	_, checkErr := assertSnapshotIntact(repo)
	_, verifyErr := Verify(repo, VerifyOptions{Trees: namedTrees{}, Parallel: 1, Warn: func(string) {}})
	_, prefixErr := Prefix(PrefixOptions{Repo: repo, CacheRoot: filepath.Join(cache, "prefix"), Warn: func(string) {}})
	return intactSeen{Check: readRefusal(checkErr), Verify: readRefusal(verifyErr), Prefix: readRefusal(prefixErr)}, nil
}

func genIntact(t *goracle.Tape) []int {
	var edits []int
	n := 1 + t.Intn(3)
	for range n {
		e := []int{0, 1, 2, 3, 4, 5, 0, 1, 2, 3, 4, 5, 6, 7, 8}[t.Intn(15)]
		if !slices.Contains(edits, e) {
			edits = append(edits, e)
		}
	}
	// The snapshot's removal comes last: no edit is made in a removed snapshot.
	if slices.Contains(edits, 6) {
		edits = append(slices.DeleteFunc(edits, func(e int) bool { return e == 6 }), 6)
	}
	return edits
}

var intactCases = []goracle.Case[[]int]{
	{Name: "change, add and remove", History: []int{0, 1, 2}, Enters: []string{"a path changed outside node_modules"}},
	{Name: "execute bit and link", History: []int{3, 4}, Enters: []string{"a path changed outside node_modules"}},
	{Name: "node_modules only", History: []int{5}},
	{Name: "snapshot removed", History: []int{6}, Enters: []string{"a removed snapshot"}},
	{Name: "no marker", History: []int{7}, Enters: []string{"an unfinished marker"}},
	{Name: "a marker without its digest", History: []int{8}, Enters: []string{"an unfinished marker"}},
}

var intactStates = []string{"a path changed outside node_modules", "a removed snapshot", "an unfinished marker"}

var intactConstructions = []goracle.Construction[[]int]{
	{Name: "an edit outside", Enters: []string{"a path changed outside node_modules"}, Build: func(h []int) []int {
		return append([]int{0}, slices.DeleteFunc(slices.Clone(h), func(e int) bool { return e == 0 })...)
	}},
	{Name: "removed last", Enters: []string{"a removed snapshot"}, Build: func(h []int) []int {
		return append(slices.DeleteFunc(slices.Clone(h), func(e int) bool { return e == 6 }), 6)
	}},
	{Name: "marker gone", Enters: []string{"an unfinished marker"}, Build: func(h []int) []int {
		return append(slices.DeleteFunc(slices.Clone(h), func(e int) bool { return e == 7 }), 7)
	}},
}

var benchSealIntact = goracle.Property[[]int, intactSeen]{
	ID: "bench-seal.intact",
	Law: goracle.Law{Name: "intact",
		Statement: "For every sealed snapshot changed after sealing, verify and prefix refuse it, and the intact check names every changed, added and removed path (a removed snapshot is refused, with every sealed path removed), and a snapshot with no marker, or a marker without its digest, is refused as not finished, naming the snapshot command.",
		Authority: "seal.go header (checked again before anything is scored) and assertSnapshotIntact doc. docs/bug-search.md, Sealed snapshots. Upstream decision (Kyle Mathews, 2026-11-24).",
		Limits:    "One tree of five sealed entries, up to three edits made with the snapshot writable again."},
	Owns:     []string{"seal.go#assertSnapshotIntact", "seal.go#diffFiles", "seal.go#readSnapDone", "verify.go#Verify", "prefix.go#Prefix"},
	Cases:    intactCases,
	Generate: genIntact, Runs: 4, Seeds: []uint64{20261124},
	States: intactStates, Constructed: intactConstructions,
	Model: intactModel,
	Driver: func(h []int, r *goracle.Recorder[intactSeen]) error {
		s, err := intactRun(h, r)
		if err == nil {
			r.Observe("refusals", s)
		}
		return err
	},
	Calibrations: []goracle.Calibration[[]int, intactSeen]{
		{Name: "prefix runs a changed snapshot", Case: "change, add and remove", Law: "intact", Corrupt: func(tr goracle.Trace[intactSeen]) goracle.Trace[intactSeen] {
			tr[0].Value.Prefix = []string{"not refused"}
			return tr
		}},
		{Name: "a removed snapshot that names nothing", Case: "snapshot removed", Law: "intact", Corrupt: func(tr goracle.Trace[intactSeen]) goracle.Trace[intactSeen] {
			tr[0].Value.Check = []string{"missing"}
			return tr
		}},
	},
}

var verifySealed = goracle.Property[[]int, []string]{
	ID: "bug-search.verify.sealed",
	Law: goracle.Law{Name: "sealed",
		Statement: "For every sealed snapshot changed after sealing, verify refuses to score and names every changed, added and removed path.",
		Authority: "verify.go Verify (the intact check comes first). docs/bug-search.md, verify. Upstream decision (Kyle Mathews, 2026-11-24).",
		Limits:    "Judges verify only. A fixture is sealed by the real snapshot command. Up to three edits of one tree."},
	Owns:     []string{"verify.go#Verify", "seal.go#assertSnapshotIntact"},
	Cases:    intactCases,
	Generate: genIntact, Runs: 2, Seeds: []uint64{20261124},
	States: intactStates, Constructed: intactConstructions,
	Model: func(h []int) goracle.Trace[[]string] {
		return goracle.Trace[[]string]{{Checkpoint: "verify", Value: intactModel(h)[0].Value.Verify}}
	},
	Driver: func(h []int, r *goracle.Recorder[[]string]) error {
		s, err := intactRun(h, r)
		if err == nil {
			r.Observe("verify", s.Verify)
		}
		return err
	},
	Calibrations: []goracle.Calibration[[]int, []string]{{Name: "an added path left unnamed", Case: "change, add and remove", Law: "sealed", Corrupt: func(tr goracle.Trace[[]string]) goracle.Trace[[]string] {
		tr[0].Value = slices.DeleteFunc(slices.Clone(tr[0].Value), func(s string) bool { return strings.HasPrefix(s, "added") })
		return tr
	}}},
}

func TestBenchSealIntact(t *testing.T) { benchSealIntact.Run(t) }
func TestVerifySealed(t *testing.T)    { verifySealed.Run(t) }

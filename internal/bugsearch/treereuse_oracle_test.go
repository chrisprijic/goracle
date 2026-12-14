// This oracle owns asking the tree cache again and for nothing: TreeCache.Tree
// and Has on a revision asked before, and on one that names no commit. It
// owns trees.go#TreeCache.Tree and trees.go#TreeCache.Has.
//
//	c.Tree(repo, c1); c.Tree(repo, c1) // → the same folder, built once
//	c.Tree(repo, root+"^")             // → no tree, nothing built
//	c.Has(repo, c2)                    // → true, nothing built
//
// The laws. For every tree asked for again while its snapshot is unchanged,
// the tree already built is served, and nothing is built again (reuse). For
// every revision that names no commit, the tree cache has no tree, says so,
// and builds nothing, and for a commit Has says it has one and builds
// nothing (no-commit).
//
// The world is trees_oracle_test.go's: a real upstream and snapshot, and a
// tree setup that appends to a log to count the builds.
//
// Limits: three commits, revisions asked by index, a root's parent and a
// name that is no revision.
package bugsearch

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/chrisprijic/goracle"
)

// A reuse or no-commit history: the revisions asked for, in order. -1 the root's parent, -2 a name no ref holds.
type treeAskSeen struct {
	Answers []string // per request: the commit index served, or no tree
	Builds  int
	Has     []bool
}

func treeAskModel(revs []int) goracle.Trace[treeAskSeen] {
	s := treeAskSeen{Answers: []string{}, Has: []bool{}}
	built := map[int]bool{}
	for _, rv := range revs {
		if rv < 0 {
			s.Answers, s.Has = append(s.Answers, "no tree"), append(s.Has, false)
			continue
		}
		s.Answers, s.Has = append(s.Answers, fmt.Sprintf("c%d", rv)), append(s.Has, true)
		if !built[rv] {
			built[rv], s.Builds = true, s.Builds+1
		}
	}
	return goracle.Trace[treeAskSeen]{{Checkpoint: "asks", Value: s}}
}

func treeAskDriver(revs []int, r *goracle.Recorder[treeAskSeen]) error {
	w, err := newTreeWorld()
	if w != nil {
		defer w.close()
	}
	if err != nil {
		return err
	}
	s := treeAskSeen{Answers: []string{}, Has: []bool{}}
	served := map[string]int{}
	for _, rv := range revs {
		rev := map[int]string{-1: string(w.shas[0]) + "^", -2: "refs/heads/no-such"}[rv]
		if rv >= 0 {
			rev = string(w.shas[rv])
		}
		before := w.builds()
		s.Has = append(s.Has, w.cache.Has(w.repo, rev))
		if w.builds() != before {
			return fmt.Errorf("Has built a tree")
		}
		dir, ok, err := w.cache.Tree(w.repo, rev)
		if err != nil {
			return err
		}
		if !ok {
			r.Reach("a revision that names no commit")
			s.Answers = append(s.Answers, "no tree")
			continue
		}
		if k, seen := served[string(rev)]; seen {
			r.Reach("a tree asked for again")
			_ = k
		}
		served[string(rev)] = rv
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return err
		}
		files, _ := treeFiles(real)
		s.Answers = append(s.Answers, fmt.Sprintf("c%d", slices.IndexFunc(treeCommits(), func(t []upFile) bool {
			return files["src/a.txt"] == t[1].Text && (files["lib/b.txt"] != "") == (len(t) > 3)
		})))
	}
	s.Builds = w.builds()
	r.Observe("asks", s)
	return nil
}

var treeAskCases = []goracle.Case[[]int]{{Name: "again and nowhere", History: []int{1, 1, -1, -2, 2, 1}, Enters: []string{"a tree asked for again", "a revision that names no commit"}}}

func genTreeAsks(t *goracle.Tape) []int {
	n := 1 + t.Intn(5)
	out := make([]int, n)
	for i := range out {
		out[i] = t.Intn(5) - 2
	}
	return out
}

var treesReuse = goracle.Property[[]int, treeAskSeen]{
	ID: "bench-trees.reuse",
	Law: goracle.Law{Name: "reuse",
		Statement: "For every tree asked for again while its snapshot is unchanged, the tree already built is served, and nothing is built again.",
		Authority: "trees.go TreeCache.Tree (building it when needed). docs/bug-search.md, Trees.",
		Limits:    "Up to five requests over three commits and two revisions that name none. Builds are counted by a tree setup line."},
	Owns:  []string{"trees.go#TreeCache.Tree"},
	Cases: treeAskCases, Generate: genTreeAsks, Runs: 4, Seeds: []uint64{20261124},
	States: []string{"a tree asked for again"}, Measured: []string{"a revision that names no commit"},
	Constructed: []goracle.Construction[[]int]{{Name: "asked twice", Enters: []string{"a tree asked for again"}, Build: func(h []int) []int { return append(slices.Clone(h), 2, 2) }}},
	Model:       treeAskModel, Driver: treeAskDriver,
	Calibrations: []goracle.Calibration[[]int, treeAskSeen]{{Name: "a tree built again", Case: "again and nowhere", Law: "reuse", Corrupt: func(tr goracle.Trace[treeAskSeen]) goracle.Trace[treeAskSeen] {
		tr[0].Value.Builds++
		return tr
	}}},
}

var treesNoCommit = goracle.Property[[]int, treeAskSeen]{
	ID: "bench-trees.no-commit",
	Law: goracle.Law{Name: "no-commit",
		Statement: "For every revision that names no commit (a root commit's parent, a name no ref holds), the tree cache has no tree: it returns no folder, says it has no such commit, and builds nothing, and for a commit, it says it has one and builds nothing.",
		Authority: "trees.go TreeSource doc (ok is false when rev names no commit; Has reports it without building). docs/bug-search.md, Trees.",
		Limits:    "The root's parent and a missing branch name, among commits of one upstream. Has is checked to build nothing before each request."},
	Owns:  []string{"trees.go#TreeCache.Tree", "trees.go#TreeCache.Has"},
	Cases: treeAskCases, Generate: genTreeAsks, Runs: 4, Seeds: []uint64{20261124},
	States: []string{"a revision that names no commit"}, Measured: []string{"a tree asked for again"},
	Constructed: []goracle.Construction[[]int]{{Name: "nowhere", Enters: []string{"a revision that names no commit"}, Build: func(h []int) []int { return append(slices.Clone(h), -1, -2) }}},
	Model:       treeAskModel, Driver: treeAskDriver,
	Calibrations: []goracle.Calibration[[]int, treeAskSeen]{{Name: "a tree for the root's parent", Case: "again and nowhere", Law: "no-commit", Corrupt: func(tr goracle.Trace[treeAskSeen]) goracle.Trace[treeAskSeen] {
		tr[0].Value.Answers[2] = "c0"
		return tr
	}}},
}

func TestBenchTreesReuse(t *testing.T)    { treesReuse.Run(t) }
func TestBenchTreesNoCommit(t *testing.T) { treesNoCommit.Run(t) }

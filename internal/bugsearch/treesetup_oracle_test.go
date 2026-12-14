// This oracle owns what the tree cache serves while its snapshot changes,
// what a tree setup does, and how a tree build fails: TreeCache.Tree and
// TreeCache.build in trees.go.
//
//	c.Tree(repo, c1)                  // → built from the snapshot as it is now
//	Snapshot(repo, force); c.Tree(repo, c1) // → a new tree: the old build's is never served
//	c.Tree(repo, c1) while each try sees a rebuild // → fails after 3 tries, naming the rebuilds
//	c.Tree(repo, c1) while the clone is replaced by one without c1 // → no tree
//	c.Tree(repo, c1) with treeSetup "exit 3" // → alpha: tree setup failed in <c1> (exit 3, limit 10s), nothing left
//
// The laws. For every tree served, its snapshot is finished, and the tree
// was built from that snapshot as it is now: a rebuilt snapshot gets new
// trees, so a tree of an earlier build is never served after a rebuild, and
// a tree request whose snapshot is rebuilt during each of its 3 tries fails,
// naming the rebuilds (current, and current.clone-replaced for a rebuild
// whose new clone lacks the commit). For every commit of a finished
// snapshot, its tree runs the manifest's treeSetup commands in the tree with
// $SNAP and $TREE set, a command that fails or passes its limit fails the
// tree naming the command and the limit, a pnpm install that wrote its
// marker counts as done with a warning that names the limit, a changed
// treeSetup gets a new tree, and a file a command links into the tree's
// node_modules keeps its mode (setup). For every tree that fails to build,
// the error names the commit and what failed, carries the tool's message,
// and no part of the tree is left in the cache (failure).
//
// A rebuild during a build is a real forced Snapshot, run while the build's
// tree setup waits on a gate file after copying the snapshot's output.
//
// Limits: one commit per request. Rebuilds change the snapshot's output
// through a counter file its setup reads.
package bugsearch

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

// gatedWorld: a snapshot whose setup writes OUT.txt from a counter, and a tree
// setup that copies it and, while a trigger file exists, waits for the driver.
type gatedWorld struct {
	*treeWorld
	gates                             string
	counter, trigger, waiting, resume string
	build                             int
}

func (g *gatedWorld) close() {
	removeTree(g.gates)
	if g.treeWorld != nil {
		g.treeWorld.close()
	}
}

func newGatedWorld() (*gatedWorld, error) {
	dir, err := os.MkdirTemp("", "trees-gated-")
	if err != nil {
		return nil, err
	}
	g := &gatedWorld{gates: dir}
	g.counter, g.trigger, g.waiting, g.resume = filepath.Join(dir, "counter"), filepath.Join(dir, "trigger"), filepath.Join(dir, "waiting"), filepath.Join(dir, "resume")
	if err := os.WriteFile(g.counter, []byte("1"), 0o644); err != nil {
		return nil, err
	}
	gate := fmt.Sprintf(`cp "$SNAP/OUT.txt" "$TREE/out.txt"; if [ -f %q ]; then touch %q; while [ ! -f %q ]; do sleep 0.02; done; rm -f %q; fi`, g.trigger, g.waiting, g.resume, g.resume)
	w, err := newTreeWorld(gate)
	g.treeWorld = w
	if err != nil {
		return g, err
	}
	g.build = 1
	return g, g.rebuild()
}

// rebuild forces a snapshot whose output is the next build number.
func (g *gatedWorld) rebuild() error {
	if err := os.WriteFile(g.counter, []byte(fmt.Sprint(g.build)), 0o644); err != nil {
		return err
	}
	g.repo.Setup = []string{treeDepsSetup, fmt.Sprintf("cat %q > OUT.txt", g.counter)}
	_, err := Snapshot(g.repo, snapOpts(filepath.Join(g.dir, "cache"), true))
	g.build++
	return err
}

// during serves rev while the snapshot is rebuilt during each of n tries.
func (g *gatedWorld) during(rev string, n int, mid func() error) (string, bool, error) {
	if n > 0 {
		if err := os.WriteFile(g.trigger, nil, 0o644); err != nil {
			return "", false, err
		}
	}
	type res struct {
		dir string
		ok  bool
		err error
	}
	out := make(chan res, 1)
	go func() {
		d, ok, err := g.cache.Tree(g.repo, rev)
		out <- res{d, ok, err}
	}()
	for i := range n {
		for !exists(g.waiting) {
			select {
			case r := <-out:
				_ = os.Remove(g.trigger)
				return r.dir, r.ok, r.err
			case <-time.After(10 * time.Millisecond):
			}
		}
		_ = os.Remove(g.waiting)
		if i == n-1 {
			_ = os.Remove(g.trigger)
		}
		if err := mid(); err != nil {
			return "", false, err
		}
		if err := os.WriteFile(g.resume, nil, 0o644); err != nil {
			return "", false, err
		}
	}
	r := <-out
	return r.dir, r.ok, r.err
}

// Ops: 0 ask for c1, 1 rebuild the snapshot, 2 ask with a rebuild during the build, 3 ask with a rebuild
// during each try. An ask whose build already has its tree builds nothing, so no rebuild comes during it.
func currentModel(ops []int) goracle.Trace[[]string] {
	out := []string{}
	b := 1
	built := map[int]bool{}
	for _, op := range ops {
		switch {
		case op == 1:
			b++
		case built[b]:
			out = append(out, fmt.Sprintf("served build %d, the same tree", b))
		case op == 3:
			b += 3
			out = append(out, "refused after 3 tries")
		default:
			if op == 2 {
				b++
			}
			built[b] = true
			out = append(out, fmt.Sprintf("served build %d, a new tree", b))
		}
	}
	return goracle.Trace[[]string]{{Checkpoint: "asks", Value: out}}
}

func currentDriver(ops []int, r *goracle.Recorder[[]string]) error {
	g, err := newGatedWorld()
	if g != nil {
		defer g.close()
	}
	if err != nil {
		return err
	}
	rev := string(g.shas[1])
	out := []string{}
	served := map[string]bool{}
	last := ""
	for _, op := range ops {
		if op == 1 {
			r.Reach("a rebuild between asks")
			if err := g.rebuild(); err != nil {
				return err
			}
			continue
		}
		n := map[int]int{0: 0, 2: 1, 3: 3}[op]
		if n > 0 {
			r.Reach("a rebuild during a build")
		}
		dir, ok, err := g.during(rev, n, g.rebuild)
		switch {
		case err != nil && strings.Contains(err.Error(), "rebuilt during each of 3 tries"):
			out = append(out, "refused after 3 tries")
			continue
		case err != nil:
			return err
		case !ok:
			return errors.New("no tree for a commit")
		}
		real, _ := filepath.EvalSymlinks(dir)
		data, _ := os.ReadFile(filepath.Join(real, "out.txt"))
		which := "a new tree"
		if real == last {
			which = "the same tree"
		} else if served[real] {
			which = "an earlier build's tree"
		}
		served[real], last = true, real
		out = append(out, fmt.Sprintf("served build %s, %s", strings.TrimSpace(string(data)), which))
	}
	r.Observe("asks", out)
	return nil
}

var treesCurrent = goracle.Property[[]int, []string]{
	ID: "bench-trees.current",
	Law: goracle.Law{Name: "current",
		Statement: "For every tree served, its snapshot is finished, and the tree was built from that snapshot as it is now: a rebuilt snapshot gets new trees, so a tree of an earlier build is never served after a rebuild, and a tree request whose snapshot is rebuilt during each of its 3 tries fails, naming the rebuilds.",
		Authority: "trees.go TreeCache.Tree and treeTries docs. docs/bug-search.md, Trees. Upstream decisions (Kyle Mathews, 2026-12-01): a tree built while its snapshot is rebuilt is not served for the new build, and the retries are capped at 3.",
		Limits:    "One commit. A rebuild during a build comes after its tree setup copied the snapshot's output."},
	Owns: []string{"trees.go#TreeCache.Tree", "trees.go#finishedSeal", "trees.go#treeRepoDir"},
	Cases: []goracle.Case[[]int]{
		{Name: "ask, rebuild, ask during, ask", History: []int{0, 1, 2, 0}, Enters: []string{"a rebuild between asks", "a rebuild during a build"}},
		{Name: "rebuilt on every try", History: []int{3}, Enters: []string{"a rebuild during a build"}},
	},
	Generate: func(t *goracle.Tape) []int {
		n := 1 + t.Intn(3)
		out := make([]int, n)
		for i := range out {
			out[i] = t.Intn(3)
		}
		return out
	},
	Runs: 2, Seeds: []uint64{20261201},
	States: []string{"a rebuild between asks", "a rebuild during a build"},
	Constructed: []goracle.Construction[[]int]{
		{Name: "a rebuild then an ask", Enters: []string{"a rebuild between asks"}, Build: func(h []int) []int { return append(append([]int{}, h...), 1, 0) }},
		{Name: "an ask during a rebuild", Enters: []string{"a rebuild during a build"}, Build: func(h []int) []int { return append(append([]int{}, h...), 2) }},
	},
	Model: currentModel, Driver: currentDriver,
	Calibrations: []goracle.Calibration[[]int, []string]{{Name: "the old build's tree served", Case: "ask, rebuild, ask during, ask", Law: "current", Corrupt: func(tr goracle.Trace[[]string]) goracle.Trace[[]string] {
		tr[0].Value = append([]string{}, tr[0].Value...)
		tr[0].Value[1] = "served build 1, an earlier build's tree"
		return tr
	}}},
}

// Kinds: the clone replaced by a finished rebuild from an upstream without the commit, or by one still in its setup.
var replacedKinds = []string{"replaced and finished", "replaced, still in setup"}

func replacedDriver(k int, r *goracle.Recorder[string]) error {
	r.Reach(replacedKinds[k])
	g, err := newGatedWorld()
	if g != nil {
		defer g.close()
	}
	if err != nil {
		return err
	}
	other := filepath.Join(g.dir, "other")
	shas, err := upstreamRepo(other, []upFile{{Path: "package.json", Text: "{}"}, {Path: "packages/ws/index.js", Text: "ws"}})
	if err != nil {
		return err
	}
	hold := filepath.Join(g.dir, "hold")
	var snapDone chan error
	mid := func() error {
		g.repo.URL, g.repo.Cutoff = other, shas[0]
		g.repo.Setup = []string{treeDepsSetup}
		if k == 0 {
			_, err := Snapshot(g.repo, snapOpts(filepath.Join(g.dir, "cache"), true))
			return err
		}
		g.repo.Setup = append(g.repo.Setup, fmt.Sprintf(`while [ ! -f %q ]; do sleep 0.02; done`, hold))
		snapDone = make(chan error, 1)
		go func() {
			_, err := Snapshot(g.repo, snapOpts(filepath.Join(g.dir, "cache"), true))
			snapDone <- err
		}()
		for exists(g.repo.Done) || !exists(g.repo.Snap) {
			time.Sleep(10 * time.Millisecond)
		}
		return nil
	}
	dir, ok, err := g.during(string(g.shas[1]), 1, mid)
	got := "served " + dir
	switch {
	case err != nil && strings.Contains(err.Error(), "is not finished"):
		got = "refused: not finished"
	case err != nil:
		got = "error: " + err.Error()
	case !ok:
		got = "no tree"
	}
	if snapDone != nil {
		_ = os.WriteFile(hold, nil, 0o644)
		if err := <-snapDone; err != nil {
			return err
		}
	}
	r.Observe("tree", got)
	return nil
}

var treesCloneReplaced = goracle.Property[int, string]{
	ID: "bench-trees.current.clone-replaced",
	Law: goracle.Law{Name: "current",
		Statement: "For every tree served, its snapshot is finished, and the tree was built from that snapshot as it is now: a rebuilt snapshot gets new trees, so a tree of an earlier build is never served after a rebuild, and a tree request whose snapshot is rebuilt during each of its 3 tries fails, naming the rebuilds.",
		Authority: "trees.go TreeCache.Tree (each try reads the seal and the clone again). Upstream decision (Kyle Mathews, 2026-12-01).",
		Limits:    "One commit. The rebuild during the build replaces the clone with one of an upstream that lacks the commit, finished or still in its setup."},
	Owns:   []string{"trees.go#TreeCache.Tree"},
	Label:  func(k int) string { return replacedKinds[k] },
	Cases:  []goracle.Case[int]{{Name: replacedKinds[0], History: 0, Enters: []string{replacedKinds[0]}}, {Name: replacedKinds[1], History: 1, Enters: []string{replacedKinds[1]}}},
	States: replacedKinds,
	Model: func(k int) goracle.Trace[string] {
		return goracle.Trace[string]{{Checkpoint: "tree", Value: []string{"no tree", "refused: not finished"}[k]}}
	},
	Driver: replacedDriver,
	Calibrations: []goracle.Calibration[int, string]{{Name: "the old tree served", Case: replacedKinds[0], Law: "current", Corrupt: func(tr goracle.Trace[string]) goracle.Trace[string] {
		tr[0].Value = "served"
		return tr
	}}},
}

func TestBenchTreesCurrent(t *testing.T)       { treesCurrent.Run(t) }
func TestBenchTreesCloneReplaced(t *testing.T) { treesCloneReplaced.Run(t) }

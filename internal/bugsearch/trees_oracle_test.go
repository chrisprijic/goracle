// This oracle owns the tree cache: TreeCache in trees.go, which serves each
// commit's tree for a finished snapshot, with the snapshot's node_modules
// linked in. It owns trees.go#TreeCache.Tree, trees.go#TreeCache.build,
// trees.go#linkDeps and trees.go#depsPlan.
//
//	c.Tree(repo, c1)       // → c1's archive, read-only, node_modules/dep resolving to the snapshot's
//	go c.Tree(repo, c2); c.Tree(repo, c2) // → one complete tree, no reader sees part of it
//	linkDeps(snap, tree, deps) // → node_modules/ws resolves to the tree's packages/ws
//
// The laws. For every commit of a finished snapshot, its tree is that
// commit's archive, read-only outside its node_modules folders, and every
// path under the snapshot's node_modules folders resolves in the tree as in
// the snapshot, except that a link into the snapshot's own source resolves to
// the same path in the tree (content). For every snapshot's node_modules
// folders, linkDeps gives a tree paths that resolve as in the snapshot, with
// the same exception, and a node_modules folder inside a folder the tree
// lacks is left out (deps). A reader never sees a partial tree, and two
// builders of the same tree get the same tree, complete (whole). The reuse
// and no-commit laws are treereuse_oracle_test.go's.
//
// The drivers build a real upstream and a real snapshot whose setup writes
// node_modules with a dependency, a workspace link into packages/ws, and a
// nested node_modules under lib/, which the root commit lacks. The deps law
// runs scanDeps and linkDeps on generated folders without git. A tree setup
// that appends to a log counts the builds.
//
// Limits: three commits. Resolution is judged by each path's real path.
package bugsearch

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

// treeCommits: the root has no lib/, the second adds it, the third edits a.txt.
func treeCommits() [][]upFile {
	c0 := []upFile{{Path: "package.json", Text: "{}"}, {Path: "src/a.txt", Text: "a0"}, {Path: "packages/ws/index.js", Text: "ws"}}
	c1 := append(slices.Clone(c0), upFile{Path: "lib/b.txt", Text: "b"})
	c2 := slices.Clone(c1)
	c2[1].Text = "a2"
	return [][]upFile{c0, c1, c2}
}

const treeDepsSetup = "mkdir -p node_modules/dep lib/node_modules/x && echo d > node_modules/dep/index.js && ln -s ../packages/ws node_modules/ws && echo n > lib/node_modules/x/n.js"

type treeWorld struct {
	dir, log string
	repo     *Repo
	shas     []SHA
	cache    *TreeCache
}

// newTreeWorld snapshots the third commit; each tree build appends a line to log.
func newTreeWorld(treeSetup ...string) (*treeWorld, error) {
	return treeWorldOf([]string{treeDepsSetup}, treeSetup...)
}

// treeWorldOf is newTreeWorld with the snapshot's own setup, under a real path.
func treeWorldOf(snapSetup []string, treeSetup ...string) (*treeWorld, error) {
	dir, err := os.MkdirTemp("", "trees-")
	if err != nil {
		return nil, err
	}
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return nil, err
	}
	w := &treeWorld{dir: dir, log: filepath.Join(dir, "builds.log")}
	up := filepath.Join(dir, "up")
	if w.shas, err = upstreamRepo(up, treeCommits()...); err != nil {
		return w, err
	}
	cache := filepath.Join(dir, "cache")
	w.repo = snapRepo(cache, up, w.shas[2], snapSetup...)
	w.repo.TreeSetup = append([]string{fmt.Sprintf("echo built >> %q", w.log)}, treeSetup...)
	if _, err := Snapshot(w.repo, snapOpts(cache, false)); err != nil {
		return w, err
	}
	w.cache = &TreeCache{Root: filepath.Join(cache, "trees"), Env: func(string) string { return "" }, Log: func(string) {}}
	return w, nil
}

func (w *treeWorld) close() { removeTree(w.dir) }

// treeFiles is the regular files of a tree outside node_modules, by slash path.
func treeFiles(dir string) (map[string]string, error) {
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && d.Name() == "node_modules":
			return fs.SkipDir
		case !d.Type().IsRegular():
			return nil
		}
		data, err := os.ReadFile(p)
		rel, _ := filepath.Rel(dir, p)
		out[filepath.ToSlash(rel)] = string(data)
		return err
	})
	return out, err
}

func (w *treeWorld) builds() int {
	data, _ := os.ReadFile(w.log)
	return strings.Count(string(data), "built")
}

// resolved: where each path under the snapshot's node_modules folders resolves in tree.
func resolved(snap, tree string) (map[string]string, error) {
	snapReal, err := filepath.EvalSymlinks(snap)
	if err != nil {
		return nil, err
	}
	treeReal, err := filepath.EvalSymlinks(tree)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	err = filepath.WalkDir(snap, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(snap, p)
		rel = filepath.ToSlash(rel)
		parts := strings.Split(rel, "/")
		under := slices.Contains(parts, "node_modules")
		if !under {
			return nil
		}
		to, err := filepath.EvalSymlinks(filepath.Join(tree, rel))
		switch {
		case err != nil:
			out[rel] = "missing"
		case within(to, treeReal):
			r, _ := filepath.Rel(treeReal, to)
			out[rel] = "tree:" + filepath.ToSlash(r)
		case within(to, snapReal):
			r, _ := filepath.Rel(snapReal, to)
			out[rel] = "snap:" + filepath.ToSlash(r)
		default:
			out[rel] = "elsewhere"
		}
		return nil
	})
	return out, err
}

type contentSeen struct {
	Files    map[string]string // outside node_modules
	Writable []string
	Resolves map[string]string
}

func treeContentModel(c int) goracle.Trace[contentSeen] {
	files := map[string]string{}
	for _, f := range treeCommits()[c] {
		files[f.Path] = f.Text
	}
	res := map[string]string{"node_modules/dep": "snap:node_modules/dep", "node_modules/dep/index.js": "snap:node_modules/dep/index.js", "node_modules/ws": "tree:packages/ws",
		"lib/node_modules": "missing", "lib/node_modules/x": "missing", "lib/node_modules/x/n.js": "missing"}
	// node_modules holds a workspace link, so it is a real folder of the tree.
	res["node_modules"] = "tree:node_modules"
	if c > 0 {
		res["lib/node_modules"], res["lib/node_modules/x"], res["lib/node_modules/x/n.js"] = "snap:lib/node_modules", "snap:lib/node_modules/x", "snap:lib/node_modules/x/n.js"
	}
	return goracle.Trace[contentSeen]{{Checkpoint: "tree", Value: contentSeen{Files: files, Writable: []string{}, Resolves: res}}}
}

func treeContentDriver(c int, r *goracle.Recorder[contentSeen]) error {
	if c == 0 {
		r.Reach("a tree that lacks a folder holding node_modules")
	}
	w, err := newTreeWorld()
	if w != nil {
		defer w.close()
	}
	if err != nil {
		return err
	}
	tree, ok, err := w.cache.Tree(w.repo, string(w.shas[c]))
	if err != nil || !ok {
		return fmt.Errorf("no tree: %v", err)
	}
	// A served tree is a link to the folder it was built in.
	if tree, err = filepath.EvalSymlinks(tree); err != nil {
		return err
	}
	s := contentSeen{Files: map[string]string{}, Writable: []string{}}
	err = filepath.WalkDir(tree, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(tree, p)
		rel = filepath.ToSlash(rel)
		if d.Name() == "node_modules" && p != tree {
			return fs.SkipDir
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink == 0 && info.Mode()&0o222 != 0 {
			s.Writable = append(s.Writable, rel)
		}
		if d.Type().IsRegular() {
			data, err := os.ReadFile(p)
			s.Files[rel] = string(data)
			return err
		}
		return nil
	})
	if err != nil {
		return err
	}
	if s.Resolves, err = resolved(w.repo.Snap, tree); err != nil {
		return err
	}
	r.Observe("tree", s)
	return nil
}

var treesContent = goracle.Property[int, contentSeen]{
	ID: "bench-trees.content",
	Law: goracle.Law{Name: "content",
		Statement: "For every commit of a finished snapshot, its tree is that commit's archive, read-only outside its node_modules folders (which are left as built), and every path under the snapshot's node_modules folders (its own, and one in any folder the tree has) resolves in the tree as in the snapshot, except that a link into the snapshot's own source (outside every node_modules folder) resolves to the same path in the tree.",
		Authority: "trees.go TreeCache.build and depsPlan docs. docs/bug-search.md, Trees and their node_modules. Upstream decision (Kyle Mathews, 2026-11-24).",
		Limits:    "Three commits of one upstream, the root lacking lib/. One dependency, one workspace link, one nested node_modules."},
	Owns:   []string{"trees.go#TreeCache.Tree", "trees.go#TreeCache.build", "trees.go#linkDeps", "git.go#archiveInto"},
	Cases:  []goracle.Case[int]{{Name: "the root", History: 0, Enters: []string{"a tree that lacks a folder holding node_modules"}}, {Name: "the second", History: 1}, {Name: "the cutoff", History: 2}},
	States: []string{"a tree that lacks a folder holding node_modules"},
	Model:  treeContentModel, Driver: treeContentDriver,
	Calibrations: []goracle.Calibration[int, contentSeen]{{Name: "the workspace link into the snapshot", Case: "the second", Law: "content", Corrupt: func(tr goracle.Trace[contentSeen]) goracle.Trace[contentSeen] {
		tr[0].Value.Resolves["node_modules/ws"] = "snap:packages/ws"
		return tr
	}}},
}

// A deps history: per node_modules folder (at the root, under a/, under b/), its entries; the tree has a/ only.
type depsPlanH struct {
	Folders [3]bool
	Kinds   [3][]int // 0 a package folder, 1 a file, 2 a workspace link into src/, 3 a link to another package
}

var depsHomes = []string{"", "a", "b"}

func depsModel(h depsPlanH) goracle.Trace[map[string]string] {
	out := map[string]string{}
	for i, on := range h.Folders {
		if !on {
			continue
		}
		nm := strings.TrimPrefix(depsHomes[i]+"/node_modules", "/")
		in := depsHomes[i] != "b"
		ws := slices.Contains(h.Kinds[i], 2)
		set := func(p, where string) {
			if !in {
				where = "missing"
			}
			out[p] = where
		}
		set(nm, map[bool]string{true: "tree:" + nm, false: "snap:" + nm}[ws])
		for j, k := range h.Kinds[i] {
			p := fmt.Sprintf("%s/e%d", nm, j)
			switch k {
			case 0:
				set(p, "snap:"+p)
				set(p+"/index.js", "snap:"+p+"/index.js")
			case 1:
				set(p, "snap:"+p)
			case 2:
				set(p, "tree:src")
			case 3:
				set(p, "snap:"+p+"-pkg")
				set(p+"-pkg", "snap:"+p+"-pkg")
			}
		}
	}
	return goracle.Trace[map[string]string]{{Checkpoint: "deps", Value: out}}
}

func depsDriver(h depsPlanH, r *goracle.Recorder[map[string]string]) error {
	dir, err := os.MkdirTemp("", "deps-")
	if err != nil {
		return err
	}
	defer removeTree(dir)
	snap, tree := filepath.Join(dir, "snap"), filepath.Join(dir, "tree")
	for _, d := range []string{filepath.Join(snap, "src"), filepath.Join(tree, "src"), filepath.Join(tree, "a"), filepath.Join(snap, "a"), filepath.Join(snap, "b")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	for i, on := range h.Folders {
		if !on {
			continue
		}
		if i == 2 {
			r.Reach("a node_modules in a folder the tree lacks")
		}
		nm := filepath.Join(snap, depsHomes[i], "node_modules")
		if err := os.MkdirAll(nm, 0o755); err != nil {
			return err
		}
		for j, k := range h.Kinds[i] {
			p := filepath.Join(nm, fmt.Sprintf("e%d", j))
			switch k {
			case 0:
				err = errorsJoin(os.MkdirAll(p, 0o755), os.WriteFile(filepath.Join(p, "index.js"), []byte("x"), 0o644))
			case 1:
				err = os.WriteFile(p, []byte("x"), 0o644)
			case 2:
				r.Reach("a workspace link")
				rel, _ := filepath.Rel(nm, filepath.Join(snap, "src"))
				err = os.Symlink(rel, p)
			case 3:
				err = errorsJoin(os.MkdirAll(p+"-pkg", 0o755), os.Symlink(filepath.Base(p)+"-pkg", p))
			}
			if err != nil {
				return err
			}
		}
	}
	deps, err := scanDeps(snap)
	if err != nil {
		return err
	}
	if err := linkDeps(snap, tree, deps); err != nil {
		return err
	}
	res, err := resolved(snap, tree)
	if err != nil {
		return err
	}
	r.Observe("deps", res)
	return nil
}

func genDeps(t *goracle.Tape) depsPlanH {
	var h depsPlanH
	for i := range h.Folders {
		h.Folders[i] = t.Intn(3) > 0
		n := t.Intn(4)
		for range n {
			h.Kinds[i] = append(h.Kinds[i], t.Intn(4))
		}
	}
	return h
}

var depsWitness = depsPlanH{Folders: [3]bool{true, true, true}, Kinds: [3][]int{{0, 2, 3}, {1, 0}, {0}}}

var treesDeps = goracle.Property[depsPlanH, map[string]string]{
	ID: "bench-trees.deps",
	Law: goracle.Law{Name: "deps",
		Statement: "For every snapshot's node_modules folders, linkDeps gives a tree paths that resolve as in the snapshot, except that a link into the snapshot's own source (outside every node_modules folder) resolves to the same path in the tree, and a node_modules folder inside a folder the tree lacks is left out.",
		Authority: "trees.go depsPlan, scanDeps and linkDeps docs. docs/bug-search.md, Trees and their node_modules.",
		Limits:    "Folders at the root, under a/ (in the tree) and under b/ (not in the tree), each with up to three entries: a package folder, a file, a workspace link into src/, a link to another package."},
	Owns:     []string{"trees.go#linkDeps", "trees.go#depsPlan", "trees.go#scanDeps"},
	Cases:    []goracle.Case[depsPlanH]{{Name: "every kind", History: depsWitness, Enters: []string{"a workspace link", "a node_modules in a folder the tree lacks"}}},
	Generate: genDeps, Runs: 40, Seeds: []uint64{20261124},
	States: []string{"a workspace link", "a node_modules in a folder the tree lacks"},
	Constructed: []goracle.Construction[depsPlanH]{{Name: "a workspace link at the root and b/", Enters: []string{"a workspace link", "a node_modules in a folder the tree lacks"}, Build: func(h depsPlanH) depsPlanH {
		h.Folders[0], h.Folders[2] = true, true
		h.Kinds[0] = append(slices.Clone(h.Kinds[0]), 2)
		return h
	}}},
	Model: depsModel, Driver: depsDriver,
	Calibrations: []goracle.Calibration[depsPlanH, map[string]string]{{Name: "b's node_modules linked in", Case: "every kind", Law: "deps", Corrupt: func(tr goracle.Trace[map[string]string]) goracle.Trace[map[string]string] {
		tr[0].Value["b/node_modules"] = "snap:b/node_modules"
		return tr
	}}},
}

type wholeSeen struct {
	SamePath, Complete, PartialSeen bool
	Builds                          int
	Leftovers                       []string
}

func wholeDriver(n int, r *goracle.Recorder[wholeSeen]) error {
	r.Reach("builders at once")
	w, err := newTreeWorld("sleep 0.2")
	if w != nil {
		defer w.close()
	}
	if err != nil {
		return err
	}
	want := treeContentModel(1)[0].Value.Files
	paths := make([]string, n)
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			paths[i], _, errs[i] = w.cache.Tree(w.repo, string(w.shas[1]))
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	partial := false
	dirOf := filepath.Join(treeRepoDir(w.cache.Root, w.repo, func() string { d, _ := readSnapDone(w.repo); return d.Seal }()), string(w.shas[1]))
	for polling := true; polling; {
		select {
		case <-done:
			polling = false
		case <-time.After(2 * time.Millisecond):
			if real, err := filepath.EvalSymlinks(dirOf); err == nil {
				got, _ := treeFiles(real)
				for k, v := range want {
					if got[k] != v {
						partial = true
					}
				}
			}
		}
	}
	if err := errorsJoin(errs...); err != nil {
		return err
	}
	real, err := filepath.EvalSymlinks(paths[0])
	if err != nil {
		return err
	}
	got, _ := treeFiles(real)
	s := wholeSeen{SamePath: !slices.ContainsFunc(paths, func(p string) bool { return p != paths[0] }), Complete: true, PartialSeen: partial, Builds: 0, Leftovers: []string{}}
	for k, v := range want {
		if got[k] != v {
			s.Complete = false
		}
	}
	// The published link points at the winner's build folder: any other build folder is left over.
	left, _ := filepath.Glob(dirOf + ".b-*")
	for _, l := range left {
		if lr, _ := filepath.EvalSymlinks(l); lr != real {
			s.Leftovers = append(s.Leftovers, filepath.Base(l))
		}
	}
	r.Observe("trees", s)
	return nil
}

var treesWhole = goracle.Property[int, wholeSeen]{
	ID: "bench-trees.whole",
	Law: goracle.Law{Name: "whole",
		Statement: "For every commit of a finished snapshot, a reader never sees a partial tree, and two builders of the same tree get the same tree, complete.",
		Authority: "trees.go TreeCache.build (built aside, published by a link, a builder that loses serves the winner's). Upstream decision (Kyle Mathews, 2026-12-01).",
		Limits:    "Two or three builders in one process, a tree setup that sleeps 0.2 s, a reader that polls every 2 ms."},
	Owns:   []string{"trees.go#TreeCache.Tree", "trees.go#TreeCache.build"},
	Cases:  []goracle.Case[int]{{Name: "two builders", History: 2, Enters: []string{"builders at once"}}, {Name: "three builders", History: 3, Enters: []string{"builders at once"}}},
	States: []string{"builders at once"},
	Model: func(int) goracle.Trace[wholeSeen] {
		return goracle.Trace[wholeSeen]{{Checkpoint: "trees", Value: wholeSeen{SamePath: true, Complete: true, Leftovers: []string{}}}}
	},
	Driver: wholeDriver,
	Calibrations: []goracle.Calibration[int, wholeSeen]{{Name: "a reader that saw half a tree", Case: "two builders", Law: "whole", Corrupt: func(tr goracle.Trace[wholeSeen]) goracle.Trace[wholeSeen] {
		tr[0].Value.PartialSeen = true
		return tr
	}}},
}

func TestBenchTreesContent(t *testing.T) { treesContent.Run(t) }
func TestBenchTreesDeps(t *testing.T)    { treesDeps.Run(t) }
func TestBenchTreesWhole(t *testing.T)   { treesWhole.Run(t) }

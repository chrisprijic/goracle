// This oracle owns a tree build's own commands and failures: the treeSetup
// commands TreeCache.build runs in each tree, and what a failed build says
// and leaves. It owns trees.go#TreeCache.build, setup.go#runSetup and
// git.go#archiveInto.
//
//	c.Tree(repo{treeSetup `cp "$SNAP/..." "$TREE/..."`}, c2) // → the copy, in the served tree
//	c.Tree(repo{treeSetup "echo out-$((40+2)); exit 3"}, c2) // → alpha: tree setup failed in <c2> (exit 3, limit 10s), out-42
//	c.Tree(repo{treeSetup "pnpm install --mode=fresh"}, c2)  // → served, a warning that names the 1s limit
//	c.Tree(repo, broken)                                      // → git archive <broken> failed: <git's words>, nothing left
//
// The laws. For every commit of a finished snapshot, its tree runs the
// manifest's treeSetup commands in the tree with $SNAP and $TREE set, a
// command that fails or passes its limit fails the tree, naming the command
// and the limit, a pnpm install that wrote its marker counts as done, with a
// warning that names the limit, a changed treeSetup gets a new tree, and a
// file a command links into the tree's node_modules keeps its mode (setup).
// For every tree that fails to build, the error names the commit and what
// failed (git archive, or the tree-setup command), carries the underlying
// tool's own message (git's error, or the command's exit and the end of its
// output), and no part of the tree is left in the cache (failure).
//
// The served files are each file and link outside node_modules, read
// through the served path, with the tree's own real path written <tree>.
// pnpm is a stand-in on PATH that writes its marker and hangs. The driver
// asks git itself for its message, with the same command on the same clone.
// A clone gone during the archive is moved away by a git stand-in that waits
// at the archive.
//
// Limits: one command per tree, limits of 0.2 s (a hang), 1 s (pnpm) and
// 10 s. The lost object is a blob of a commit made in the clone with git
// mktree --missing, where upstream deletes a loose blob of c2.
package bugsearch

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

const (
	treeSaid = "out-42"
	treeSays = "echo out-$((40+2))"
)

var treeSetupKinds = []string{"copies from the snapshot", "writes its own path", "exits", "times out", "pnpm hang", "changed", "links store files"}

type treeSetupSeen struct {
	Files   []string // path=what, sorted; nil when refused
	Missing []string // what the refusal does not carry; nil when served
	Left    []string // what a refusal left under the tree root
	Warned  bool
	NewPath bool
	Store   []string
}

// servedFiles: each file and link outside node_modules, as path=file:text or path=link:target.
func servedFiles(dir string) ([]string, error) {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	err = filepath.WalkDir(real, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == real {
			return err
		}
		rel, _ := filepath.Rel(real, p)
		switch {
		case d.Name() == "node_modules":
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		case d.Type()&fs.ModeSymlink != 0:
			to, err := os.Readlink(p)
			out = append(out, rel+"=link:"+strings.ReplaceAll(to, real, "<tree>"))
			return err
		case d.Type().IsRegular():
			data, err := os.ReadFile(p)
			out = append(out, rel+"=file:"+strings.ReplaceAll(string(data), real, "<tree>"))
			return err
		}
		return nil
	})
	slices.Sort(out)
	return out, err
}

// leftUnder: every path under root below the repo's own folder of trees.
func leftUnder(root string, kept func(string) bool) []string {
	out := []string{}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if err == nil && strings.Contains(rel, "/") && !kept(rel) {
			out = append(out, rel)
		}
		return nil
	})
	return out
}

func treeSetupModel(k int) goracle.Trace[treeSetupSeen] {
	var files []string
	for _, f := range treeCommits()[2] {
		files = append(files, f.Path+"=file:"+f.Text)
	}
	plus := func(extra ...string) []string {
		return slices.Sorted(slices.Values(append(slices.Clone(files), extra...)))
	}
	s := treeSetupSeen{}
	switch treeSetupKinds[k] {
	case "copies from the snapshot":
		s.Files = plus("from-snap.txt=file:d\n", "here.txt=file:same\n")
	case "writes its own path":
		s.Files = plus("gen.txt=file:g\n", "abs-link=link:<tree>/gen.txt", "where.txt=file:<tree>\n", "read.txt=file:g\n")
	case "exits", "times out":
		s.Missing, s.Left = []string{}, []string{}
	case "pnpm hang":
		s.Files, s.Warned = plus("node_modules/.modules.yaml=file:x\n"), true
	case "changed":
		s.Files, s.NewPath = plus("t.txt=file:B\n"), true
	case "links store files":
		s.Files, s.Store = plus(), []string{"-r--r--r--", "-rw-r--r--"}
	}
	return goracle.Trace[treeSetupSeen]{{Checkpoint: "tree", Value: s}}
}

const fakePnpm = "#!/bin/sh\nmkdir -p node_modules && echo x > node_modules/.modules.yaml\nexec sleep 30\n"

func treeSetupDriver(k int, r *goracle.Recorder[treeSetupSeen]) error {
	kind := treeSetupKinds[k]
	r.Reach(kind)
	// A snapshot without node_modules, so the tree's node_modules is a folder of its own.
	snapSetup := []string{treeDepsSetup}
	if kind == "pnpm hang" || kind == "links store files" {
		snapSetup = nil
	}
	w, err := treeWorldOf(snapSetup)
	if w != nil {
		defer w.close()
	}
	if err != nil {
		return err
	}
	bin, store := filepath.Join(w.dir, "bin"), filepath.Join(w.dir, "store")
	if err := errorsJoin(os.MkdirAll(bin, 0o755), os.MkdirAll(store, 0o755)); err != nil {
		return err
	}
	if err := errorsJoin(os.WriteFile(filepath.Join(bin, "pnpm"), []byte(fakePnpm), 0o755),
		os.WriteFile(filepath.Join(store, "ro.js"), []byte("ro\n"), 0o444), os.WriteFile(filepath.Join(store, "rw.js"), []byte("rw\n"), 0o644)); err != nil {
		return err
	}
	oldPath := os.Getenv("PATH")
	os.Setenv("PATH", bin+string(os.PathListSeparator)+oldPath)
	defer os.Setenv("PATH", oldPath)
	cmd := map[string]string{
		"copies from the snapshot": `cp "$SNAP/node_modules/dep/index.js" "$TREE/from-snap.txt" && [ "$PWD" = "$TREE" ] && echo same > here.txt`,
		"writes its own path":      `echo g > gen.txt && ln -s "$TREE/gen.txt" abs-link && pwd -P > where.txt`,
		"exits":                    treeSays + "; exit 3",
		"times out":                treeSays + "; sleep 30",
		"pnpm hang":                "pnpm install --mode=fresh",
		"changed":                  "echo A > t.txt",
		"links store files":        fmt.Sprintf("mkdir -p node_modules/dep && ln %q node_modules/dep/ro.js && ln %q node_modules/dep/rw.js", filepath.Join(store, "ro.js"), filepath.Join(store, "rw.js")),
	}[kind]
	w.repo.TreeSetup = []string{cmd}
	w.repo.SetupTimeoutSec = map[string]float64{"times out": 0.2, "pnpm hang": 1}[kind]
	if w.repo.SetupTimeoutSec == 0 {
		w.repo.SetupTimeoutSec = 10
	}
	var logs []string
	w.cache.Log = func(s string) { logs = append(logs, s) }
	rev := string(w.shas[2])
	first := ""
	if kind == "changed" {
		if first, _, err = w.cache.Tree(w.repo, rev); err != nil {
			return err
		}
		w.repo.TreeSetup = []string{"echo B > t.txt"}
	}
	dir, _, err := w.cache.Tree(w.repo, rev)
	s := treeSetupSeen{}
	if err != nil {
		owed := map[string][]string{
			"exits":     {"tree setup failed in " + rev, "exit 3", "limit 10s", cmd},
			"times out": {"tree setup timed out in " + rev, "after 0.2s", cmd},
		}[kind]
		s.Missing = []string{}
		for _, part := range owed {
			if !strings.Contains(err.Error(), part) {
				s.Missing = append(s.Missing, part)
			}
		}
		if owed == nil {
			s.Missing = append(s.Missing, "served: "+err.Error())
		}
		s.Left = leftUnder(w.cache.Root, func(string) bool { return false })
		r.Observe("tree", s)
		return nil
	}
	if s.Files, err = servedFiles(dir); err != nil {
		return err
	}
	switch kind {
	case "writes its own path":
		// A file read through the absolute link, after the tree is served.
		read, err := os.ReadFile(filepath.Join(dir, "abs-link"))
		if err != nil {
			read = []byte("missing")
		}
		s.Files = slices.Sorted(slices.Values(append(s.Files, "read.txt=file:"+string(read))))
	case "pnpm hang":
		marker, _ := os.ReadFile(filepath.Join(dir, "node_modules", ".modules.yaml"))
		s.Files = slices.Sorted(slices.Values(append(s.Files, "node_modules/.modules.yaml=file:"+string(marker))))
		s.Warned = slices.ContainsFunc(logs, func(l string) bool { return strings.Contains(l, "pnpm did not exit within 1s") })
	case "changed":
		s.NewPath = dir != first
	case "links store files":
		for _, n := range []string{"ro.js", "rw.js"} {
			st, err := os.Stat(filepath.Join(store, n))
			if err != nil {
				return err
			}
			s.Store = append(s.Store, st.Mode().String())
		}
	}
	r.Observe("tree", s)
	return nil
}

var treesSetup = goracle.Property[int, treeSetupSeen]{
	ID: "bench-trees.setup",
	Law: goracle.Law{Name: "setup",
		Statement: "For every commit of a finished snapshot, its tree runs the manifest's treeSetup commands in the tree with $SNAP and $TREE set, a command that fails or passes its limit fails the tree, naming the command and the limit, a pnpm install that wrote its marker counts as done, with a warning that names the limit, a changed treeSetup gets a new tree, and a file a command links into the tree's node_modules keeps its mode.",
		Authority: "trees.go TreeCache.build and treeRepoDir (the tree setup is part of a tree's folder), setup.go runSetup, seal.go makeReadOnly (node_modules left as built). docs/bug-search.md, Trees and Setup time limits. Upstream decisions (Kyle Mathews, 2026-11-25 and 2026-12-02).",
		Limits:    "One command per tree. Limits of 0.2 s, 1 s and 10 s. pnpm is a stand-in on PATH, run in a tree whose snapshot has no node_modules."},
	Owns: []string{"trees.go#TreeCache.build", "trees.go#treeRepoDir", "setup.go#runSetup"},
	Cases: func() []goracle.Case[int] {
		var cs []goracle.Case[int]
		for i, n := range treeSetupKinds {
			cs = append(cs, goracle.Case[int]{Name: n, History: i, Enters: []string{n}})
		}
		return cs
	}(),
	States: treeSetupKinds,
	Model:  treeSetupModel, Driver: treeSetupDriver,
	Calibrations: []goracle.Calibration[int, treeSetupSeen]{
		{Name: "a store file made read-only", Case: "links store files", Law: "setup", Corrupt: func(tr goracle.Trace[treeSetupSeen]) goracle.Trace[treeSetupSeen] {
			tr[0].Value.Store = []string{"-r--r--r--", "-r--r--r--"}
			return tr
		}},
		{Name: "a refusal without its limit", Case: "exits", Law: "setup", Corrupt: func(tr goracle.Trace[treeSetupSeen]) goracle.Trace[treeSetupSeen] {
			tr[0].Value.Missing = []string{"limit 10s"}
			return tr
		}},
	},
}

var treeFailKinds = []string{"git archive", "a tree-setup command", "a file at the tree's path", "a tree-setup command that removes its own tree", "a clone that is gone when the tree is archived"}

type treeFailSeen struct {
	Probe   string // git's own words for a failing archive: failed and said something
	Missing []string
	Left    []string
}

func treeFailModel(k int) goracle.Trace[treeFailSeen] {
	s := treeFailSeen{Missing: []string{}, Left: []string{}}
	if k == 0 {
		s.Probe = "failed, said something"
	}
	return goracle.Trace[treeFailSeen]{{Checkpoint: "failure", Value: s}}
}

// realGit: git's own words for args on dir, and whether it failed.
func realGit(bin, dir string, args ...string) (said string, failed bool) {
	cmd := exec.Command(bin, append([]string{"-C", dir}, args...)...)
	var errb strings.Builder
	cmd.Stderr = &errb
	failed = cmd.Run() != nil
	return strings.TrimSpace(errb.String()), failed
}

func treeFailDriver(k int, r *goracle.Recorder[treeFailSeen]) error {
	kind := treeFailKinds[k]
	r.Reach(kind)
	w, err := newTreeWorld()
	if w != nil {
		defer w.close()
	}
	if err != nil {
		return err
	}
	rev, full := string(w.shas[2]), w.repo.Full
	s := treeFailSeen{Missing: []string{}}
	kept := func(string) bool { return false }
	var said string
	switch kind {
	case "git archive":
		// A commit of the clone whose one blob the clone lacks; git's own words for archiving it.
		cmd := exec.Command("git", "-C", full, "mktree", "--missing")
		cmd.Stdin = strings.NewReader("100644 blob 0123456789abcdef0123456789abcdef01234567\tx.txt\n")
		tree, err := cmd.Output()
		if err != nil {
			return err
		}
		if rev, err = oracleGit(full, "commit-tree", strings.TrimSpace(string(tree)), "-m", "broken"); err != nil {
			return err
		}
		var failed bool
		said, failed = realGit("git", full, "archive", "--format=tar", "-o", filepath.Join(w.dir, "probe.tar"), rev)
		if failed && said != "" {
			s.Probe = "failed, said something"
		}
	case "a tree-setup command":
		w.repo.TreeSetup, w.repo.SetupTimeoutSec = []string{treeSays + "; exit 3"}, 10
	case "a tree-setup command that removes its own tree":
		w.repo.TreeSetup, w.repo.SetupTimeoutSec = []string{`chmod -R u+w "$TREE"; rm -rf "$TREE"; ` + treeSays + "; exit 3"}, 10
	case "a file at the tree's path":
		// A tree of c1 shows where the repo's trees go; a file then takes c2's place.
		c1, _, err := w.cache.Tree(w.repo, string(w.shas[1]))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(filepath.Dir(c1), rev), []byte("not a tree\n"), 0o644); err != nil {
			return err
		}
		home, _ := filepath.EvalSymlinks(c1)
		repoDir := filepath.Base(filepath.Dir(c1))
		own := []string{filepath.Base(c1), filepath.Base(home), rev}
		kept = func(p string) bool {
			return slices.ContainsFunc(own, func(o string) bool { o = repoDir + "/" + o; return p == o || strings.HasPrefix(p, o+"/") })
		}
	}
	request := func() error { _, _, err := w.cache.Tree(w.repo, rev); return err }
	var got error
	if kind == "a clone that is gone when the tree is archived" {
		if got, said, err = treeDuringArchive(w.dir, full, rev, request); err != nil {
			return err
		}
	} else {
		got = request()
	}
	owed := map[string][]string{
		"git archive":          {"git archive " + rev + " failed", said},
		"a tree-setup command": {"tree setup failed in " + rev, "exit 3", treeSays + "; exit 3", treeSaid},
		"a tree-setup command that removes its own tree": {"tree setup failed in " + rev, "exit 3", `rm -rf "$TREE"; ` + treeSays + "; exit 3", treeSaid},
		"a file at the tree's path":                      {rev},
		"a clone that is gone when the tree is archived": {"git archive " + rev + " failed", said},
	}[kind]
	msg := ""
	if got != nil {
		msg = got.Error()
	}
	for _, part := range owed {
		if got == nil || part == "" || !strings.Contains(msg, part) {
			s.Missing = append(s.Missing, part)
		}
	}
	s.Left = leftUnder(w.cache.Root, kept)
	r.Observe("failure", s)
	return nil
}

// treeDuringArchive runs request with a git stand-in that waits at the archive,
// moves the clone away there, and brings it back once the request ends.
func treeDuringArchive(dir, full, rev string, request func() error) (got error, said string, err error) {
	git, err := exec.LookPath("git")
	if err != nil {
		return nil, "", err
	}
	bin, at, goOn := filepath.Join(dir, "gate"), filepath.Join(dir, "at-archive"), filepath.Join(dir, "go-on")
	script := fmt.Sprintf("#!/bin/sh\ncase \" $* \" in *' archive '*) : > %q; while [ ! -e %q ]; do sleep 0.01; done;; esac\nexec %q \"$@\"\n", at, goOn, git)
	if err := errorsJoin(os.MkdirAll(bin, 0o755), os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755)); err != nil {
		return nil, "", err
	}
	oldPath := os.Getenv("PATH")
	os.Setenv("PATH", bin+string(os.PathListSeparator)+oldPath)
	defer os.Setenv("PATH", oldPath)
	done := make(chan error, 1)
	go func() { done <- request() }()
	away := full + ".away"
	defer func() {
		if exists(away) {
			_ = os.Rename(away, full)
		}
	}()
	for deadline := time.Now().Add(20 * time.Second); !exists(at); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			_ = os.WriteFile(goOn, nil, 0o644)
			<-done
			return nil, "", fmt.Errorf("the request never reached git archive")
		}
	}
	if err := os.Rename(full, away); err != nil {
		_ = os.WriteFile(goOn, nil, 0o644)
		<-done
		return nil, "", err
	}
	said, _ = realGit(git, full, "archive", "--format=tar", rev)
	if err := os.WriteFile(goOn, nil, 0o644); err != nil {
		return nil, "", err
	}
	return <-done, said, nil
}

var treesFailure = goracle.Property[int, treeFailSeen]{
	ID: "bench-trees.failure",
	Law: goracle.Law{Name: "failure",
		Statement: "For every tree that fails to build, the error names the commit and what failed (git archive, or the tree-setup command), carries the underlying tool's own message (git's error, or the command's exit and the end of its output), and no part of the tree is left in the cache.",
		Authority: "trees.go TreeCache.build (a failed build removes its folder), git.go archiveInto and must, setup.go setupFailure. Upstream decision (Kyle Mathews, 2026-11-25): every failure names what failed and includes the underlying tool's message.",
		Limits:    "A commit whose blob the clone lacks, a tree setup that exits 3 after printing (also one that first removes its own tree), a file at the tree's path (the link's own error, which names the path), and a clone moved away at the archive."},
	Owns: []string{"trees.go#TreeCache.build", "git.go#archiveInto", "setup.go#setupFailure"},
	Cases: func() []goracle.Case[int] {
		var cs []goracle.Case[int]
		for i, n := range treeFailKinds {
			cs = append(cs, goracle.Case[int]{Name: n, History: i, Enters: []string{n}})
		}
		return cs
	}(),
	States: treeFailKinds,
	Model:  treeFailModel, Driver: treeFailDriver,
	Calibrations: []goracle.Calibration[int, treeFailSeen]{
		{Name: "an archive error without git's own message", Case: "git archive", Law: "failure", Corrupt: func(tr goracle.Trace[treeFailSeen]) goracle.Trace[treeFailSeen] {
			tr[0].Value.Missing = []string{"fatal: ..."}
			return tr
		}},
		{Name: "a half-built tree left", Case: "a tree-setup command", Law: "failure", Corrupt: func(tr goracle.Trace[treeFailSeen]) goracle.Trace[treeFailSeen] {
			tr[0].Value.Left = []string{"alpha-<hash>/<c2>.b-1-1"}
			return tr
		}},
	},
}

func TestBenchTreesSetup(t *testing.T)   { treesSetup.Run(t) }
func TestBenchTreesFailure(t *testing.T) { treesFailure.Run(t) }

package bugsearch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

// A tree is `git archive <sha>` of the clone with the snapshot's
// node_modules folders linked in, then the treeSetup, then read-only. It is
// built in a folder of its own, <sha>.b-<pid>-<n>, and published by a link at
// <sha>, made last and at once. Trees are keyed by the snapshot's path, seal
// and treeSetup, so a rebuilt snapshot gets new trees.

// TreeSource resolves revisions to tree folders.
type TreeSource interface {
	// Tree is the folder of rev's tree; ok is false when rev names no commit.
	Tree(ctx context.Context, repo *Repo, rev string) (dir string, ok bool, err error)
	// Has reports whether rev names a commit, without building its tree.
	Has(ctx context.Context, repo *Repo, rev string) (bool, error)
}

// treeTries bounds the tries a request makes while its snapshot keeps being rebuilt.
const treeTries = 3

// TreeCache builds and serves trees under Root.
type TreeCache struct {
	Root string
	Env  Env
	Log  func(string)
}

var buildCounter atomic.Int64

func finishedSeal(repo *Repo) (string, error) {
	done, err := readSnapDone(repo)
	if err != nil {
		return "", err
	}
	if done == nil || !isDir(repo.Snap) {
		return "", fmt.Errorf("%s: its snapshot is not finished, so no tree of it is served; run: goracle bug-search snapshot %s", repo.Name, repo.Name)
	}
	return done.Seal, nil
}

// treeRepoDir is the folder of a repo's trees for one build of its snapshot.
func treeRepoDir(root string, repo *Repo, seal string) string {
	snap, _ := filepath.Abs(repo.Snap)
	h := sha256.Sum256([]byte(snap + "\x00" + jsonText(repo.TreeSetup) + "\x00" + seal))
	return filepath.Join(root, repo.Name+"-"+hex.EncodeToString(h[:])[:8])
}

// Has reports whether rev names a commit of the clone.
func (c *TreeCache) Has(ctx context.Context, repo *Repo, rev string) (bool, error) {
	sha, err := revParse(ctx, repo.Full, rev)
	return sha != "", err
}

// Tree serves rev's tree for the snapshot as it is now, building it when needed.
func (c *TreeCache) Tree(ctx context.Context, repo *Repo, rev string) (string, bool, error) {
	for range treeTries {
		seal, err := finishedSeal(repo)
		if err != nil {
			return "", false, err
		}
		sha, err := revParse(ctx, repo.Full, rev)
		if sha == "" || err != nil {
			return "", false, err
		}
		dir := filepath.Join(treeRepoDir(c.Root, repo, seal), string(sha))
		if !isDir(dir) {
			if err := c.build(ctx, repo, sha, dir, seal); err != nil {
				// A build that failed while its snapshot was rebuilt starts over.
				if d, _ := readSnapDone(repo); d != nil && d.Seal == seal {
					return "", false, err
				}
				continue
			}
		}
		if now, err := finishedSeal(repo); err == nil && now == seal {
			return dir, true, nil
		}
	}
	return "", false, fmt.Errorf("%s: the snapshot was rebuilt during each of %d tries to build its tree of %s; ask again when no snapshot run of it is going", repo.Name, treeTries, rev)
}

func (c *TreeCache) build(ctx context.Context, repo *Repo, sha SHA, dir, seal string) (err error) {
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	home := fmt.Sprintf("%s.b-%d-%d", dir, os.Getpid(), buildCounter.Add(1))
	if err := os.Mkdir(home, 0o755); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = removeTree(home)
		}
	}()
	if err := archiveInto(ctx, repo.Full, sha, home); err != nil {
		return err
	}
	deps, err := snapshotDeps(repo.Snap, seal)
	if err != nil {
		return err
	}
	if err := linkDeps(repo.Snap, home, deps); err != nil {
		return err
	}
	if len(repo.TreeSetup) > 0 {
		timeout, err := setupTimeoutSec(repo, c.Env)
		if err != nil {
			return err
		}
		env := environ(nil, "SNAP="+repo.Snap, "TREE="+home)
		if err := runSetup(ctx, repo.TreeSetup, home, repo.Name+": tree setup", " in "+string(sha), timeout, env, c.Log); err != nil {
			return err
		}
	}
	if err := makeReadOnly(ctx, home); err != nil {
		return err
	}
	// A stopped run publishes nothing, even a tree that is ready.
	if err := context.Cause(ctx); err != nil {
		return err
	}
	if err := os.Symlink(home, dir); err != nil {
		switch {
		case isDir(dir): // another builder published first: serve its tree
			return removeTree(home)
		case isSymlink(dir): // a link whose folder is gone: replace it at once
			if err := os.Symlink(home, home+".link"); err != nil {
				return err
			}
			return os.Rename(home+".link", dir)
		default:
			return err
		}
	}
	return nil
}

func isSymlink(p string) bool {
	st, err := os.Lstat(p)
	return err == nil && st.Mode()&os.ModeSymlink != 0
}

// SnapshotDeps is the snapshot's node_modules folders outside any other,
// and the links under them that resolve into the snapshot's own source
// (workspace packages), each as [path, target] relative to snap/.
type SnapshotDeps struct {
	Folders   []string
	Workspace [][2]string
}

// DepsPlan is what a tree makes of the snapshot's node_modules, by tree path.
type DepsPlan struct {
	// Folders the tree gets (a tracked one gives way); Whole are linked whole.
	Folders, Whole []string
	// Dirs are real folders, each after its parent; Links point at the snapshot's same path.
	Dirs, Links []string
	// Local are links into the tree: [path, relative link text].
	Local [][2]string
}

// depsPlan: a folder with no workspace link under it is linked whole; else
// the folders down to each workspace link are real, the link points into the
// tree, and every other entry links to the snapshot's.
func depsPlan(deps SnapshotDeps, listDir func(string) []string, inTree func(string) bool) DepsPlan {
	var plan DepsPlan
	for _, f := range deps.Folders {
		if !inTree(path.Dir(f)) {
			continue
		}
		plan.Folders = append(plan.Folders, f)
		mine := map[string]string{}
		for _, w := range deps.Workspace {
			if strings.HasPrefix(w[0], f+"/") {
				mine[w[0]] = w[1]
			}
		}
		if len(mine) == 0 {
			plan.Whole = append(plan.Whole, f)
			continue
		}
		dirs := []string{f}
		for _, p := range sortedKeys(mine) {
			parts := strings.Split(p, "/")
			for i := len(strings.Split(f, "/")) + 1; i < len(parts); i++ {
				if d := strings.Join(parts[:i], "/"); !slices.Contains(dirs, d) {
					dirs = append(dirs, d)
				}
			}
		}
		for _, d := range dirs {
			plan.Dirs = append(plan.Dirs, d)
			for _, name := range listDir(d) {
				p := d + "/" + name
				if to, ok := mine[p]; ok {
					rel, _ := filepath.Rel(path.Dir(p), to)
					plan.Local = append(plan.Local, [2]string{p, path.Clean(filepath.ToSlash(rel))})
				} else if !slices.Contains(dirs, p) {
					plan.Links = append(plan.Links, p)
				}
			}
		}
	}
	return plan
}

func within(to, home string) bool {
	return to == home || strings.HasPrefix(to, home+string(filepath.Separator))
}

// scanDeps reads the snapshot's node_modules folders and workspace links.
// A node_modules that is a link to a folder counts; only real folders are walked.
func scanDeps(snap string) (SnapshotDeps, error) {
	var deps SnapshotDeps
	real, err := filepath.EvalSymlinks(snap)
	if err != nil {
		return deps, err
	}
	var homes []string
	var links [][2]string
	var walkDeps func(dir string) error
	walkDeps = func(dir string) error {
		entries, err := os.ReadDir(filepath.Join(snap, dir))
		if err != nil {
			return err
		}
		for _, e := range entries {
			p := dir + "/" + e.Name()
			if e.IsDir() {
				if err := walkDeps(p); err != nil {
					return err
				}
			} else if e.Type()&os.ModeSymlink != 0 {
				if to, err := filepath.EvalSymlinks(filepath.Join(snap, p)); err == nil {
					links = append(links, [2]string{p, to})
				}
			}
		}
		return nil
	}
	var walk func(dir string) error
	walk = func(dir string) error {
		entries, err := os.ReadDir(filepath.Join(snap, dir))
		if err != nil {
			return err
		}
		for _, e := range entries {
			p := path.Join(dir, e.Name())
			if e.Name() == skippedDir && isDir(filepath.Join(snap, p)) {
				deps.Folders = append(deps.Folders, p)
				home, err := filepath.EvalSymlinks(filepath.Join(snap, p))
				if err != nil {
					return err
				}
				homes = append(homes, home)
				if err := walkDeps(p); err != nil {
					return err
				}
			} else if e.IsDir() {
				if err := walk(p); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(""); err != nil {
		return deps, err
	}
	for _, l := range links {
		rel, _ := filepath.Rel(real, l[1])
		rel = filepath.ToSlash(rel)
		if within(l[1], real) && !slices.Contains(strings.Split(rel, "/"), skippedDir) &&
			!slices.ContainsFunc(homes, func(h string) bool { return within(l[1], h) }) {
			deps.Workspace = append(deps.Workspace, [2]string{l[0], rel})
		}
	}
	return deps, nil
}

var scanned sync.Map

// snapshotDeps reads the snapshot's deps once per build (its path and seal).
func snapshotDeps(snap, seal string) (SnapshotDeps, error) {
	abs, _ := filepath.Abs(snap)
	key := abs + "\x00" + seal
	if d, ok := scanned.Load(key); ok {
		return d.(SnapshotDeps), nil
	}
	d, err := scanDeps(snap)
	if err == nil {
		scanned.Store(key, d)
	}
	return d, err
}

// linkDeps links the snapshot's node_modules into a tree as depsPlan says.
func linkDeps(snap, tree string, deps SnapshotDeps) error {
	own := func(d string) bool {
		parts := strings.Split(d, "/")
		for i := range parts {
			st, err := os.Lstat(filepath.Join(tree, filepath.Join(parts[:i+1]...)))
			if err != nil || !st.IsDir() {
				return false
			}
		}
		return true
	}
	plan := depsPlan(deps, func(d string) []string {
		entries, _ := os.ReadDir(filepath.Join(snap, d))
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		return names
	}, own)
	for _, f := range plan.Folders {
		if err := removeTree(filepath.Join(tree, f)); err != nil {
			return err
		}
	}
	for _, f := range plan.Whole {
		if err := os.Symlink(filepath.Join(snap, f), filepath.Join(tree, f)); err != nil {
			return err
		}
	}
	for _, d := range plan.Dirs {
		if err := os.Mkdir(filepath.Join(tree, d), 0o755); err != nil {
			return err
		}
	}
	for _, p := range plan.Links {
		if err := os.Symlink(filepath.Join(snap, p), filepath.Join(tree, p)); err != nil {
			return err
		}
	}
	for _, l := range plan.Local {
		if err := os.Symlink(l[1], filepath.Join(tree, l[0])); err != nil {
			return err
		}
	}
	return nil
}

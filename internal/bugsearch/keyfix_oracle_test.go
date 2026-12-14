// This oracle owns which fix commits a key's bugs name and where they are
// looked for: the hex words that start a commit of the clone, each paired with
// its parent, and the one fetch of origin a key with a missing fix causes. It
// owns key.go#keyClasses, key.go#fixShas and key.go#keyCommits.
//
//	keyClasses(repo, order, trees, bugs, lines) // → A1: fix 1a2b3c4 paired with its parent's tree
//	keyClasses(repo, order, trees, bugs, lines) // → B2 unusable "only a root commit"
//	keyClasses(repo, order, trees, bugs, lines) // → C3 unusable "no fix sha found in the key line"
//	keyCommits(full, key, warn) // → HEAD's history, no fetch, when every line names a local commit
//	keyCommits(full, key, warn) // → origin fetched once when a line's fix was pushed after the clone
//
// Why would a key line naming a real upstream fix read as unusable? The clone
// is made once, with the snapshot. A fix merged later, or on another branch,
// is not in HEAD's history, so the scorer sees no commit for it. Fetching on
// every run costs the network each time; never fetching leaves the bug
// unusable until someone deletes the clone.
//
// Two parts carry it: the word rule (lowercase hex, 7 to 40 characters, a
// prefix of a commit in clone order, deduplicated) and the fetch (one
// `git fetch origin` when some line names no local commit, after which
// origin's branches count too).
//
// The laws. For every bug, its fixes are its hex words that start a commit of
// the clone, first appearance first, each paired with its parent; a bug with
// none, or whose fixes are all roots, is unusable with that reason (fixes).
// For every key, a local fix is found with no fetch; when a line names no
// local commit, origin is fetched once and a fix pushed since the clone or on
// another branch is found; a sha nowhere stays missing; a failed fetch keeps
// the local history and warns with git's words (fetch).
//
// The fixes model reads the plan: commits with parents and words with their
// length, case and target. Its driver parses the rendered key and passes a
// parent map as the tree source. The fetch driver builds a real upstream and
// clone and counts fetches through a git shim first on PATH.
//
// Limits: up to five commits and four bugs; no word prefixes two commits. The
// fetch cases are fixed: one clone, one upstream, full shas.
package bugsearch

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

// fixSHAs: distinct first characters, so no 7-character word names two.
var fixSHAs = []SHA{
	"1a2b3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b", "2b3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c",
	"3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d", "4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e",
	"5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f", "6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a",
}

var fixLens = []int{6, 7, 12, 40}

type fixWord struct {
	Commit, Len int
	Upper       bool
}

type fixPlan struct {
	// Parents[i] is commit i's parent, or -1 for a root.
	Parents []int
	Bugs    [][]fixWord
}

func (p fixPlan) text() string {
	var b strings.Builder
	for i, words := range p.Bugs {
		fmt.Fprintf(&b, "%s | fix", keyIDs[i])
		for _, w := range words {
			s := string(fixSHAs[w.Commit])[:fixLens[w.Len]]
			if w.Upper {
				s = strings.ToUpper(s)
			}
			b.WriteString(" " + s)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// parentTrees resolves sha and sha^ through the plan's parent map.
type parentTrees struct{ p fixPlan }

func (t parentTrees) Tree(_ *Repo, rev string) (string, bool, error) {
	sha, up := strings.CutSuffix(rev, "^")
	i := slices.Index(fixSHAs[:len(t.p.Parents)], SHA(sha))
	if up {
		i = t.p.Parents[i]
	}
	if i < 0 {
		return "", false, nil
	}
	return "tree-" + string(fixSHAs[i])[:4], true, nil
}

func (t parentTrees) Has(*Repo, string) bool { return true }

// fixesModel: the word rule, then the parent rule, per bug.
func fixesModel(p fixPlan) goracle.Trace[KeyClasses] {
	var want KeyClasses
	for i, words := range p.Bugs {
		id := BugID(keyIDs[i])
		var shas []int
		for _, w := range words {
			if !w.Upper && fixLens[w.Len] >= 7 && w.Commit < len(p.Parents) && !slices.Contains(shas, w.Commit) {
				shas = append(shas, w.Commit)
			}
		}
		var pairs []KeyPair
		for _, c := range shas {
			if p.Parents[c] >= 0 {
				pairs = append(pairs, KeyPair{fixSHAs[c], "tree-" + string(fixSHAs[p.Parents[c]])[:4], "tree-" + string(fixSHAs[c])[:4]})
			}
		}
		switch {
		case len(shas) == 0:
			want.Unusable = append(want.Unusable, Unusable{id, "no fix sha found in the key line"})
		case len(pairs) == 0:
			want.Unusable = append(want.Unusable, Unusable{id, "only a root commit"})
		default:
			want.Classes = append(want.Classes, KeyClass{id, pairs})
		}
	}
	return goracle.Trace[KeyClasses]{{Checkpoint: "classes", Value: want}}
}

func fixesDriver(p fixPlan, r *goracle.Recorder[KeyClasses]) error {
	for _, v := range fixesModel(p)[0].Value.Unusable {
		r.Reach("unusable: " + v.Reason)
	}
	k, err := ParseKey(p.text())
	if err != nil {
		return err
	}
	kc, err := keyClasses(&Repo{}, fixSHAs[:len(p.Parents)], parentTrees{p}, k.Bugs, k.Lines)
	if err != nil {
		return err
	}
	kc.Lines = nil
	r.Observe("classes", kc)
	return nil
}

var fixWitness = fixPlan{Parents: []int{-1, 0, 1, -1}, Bugs: [][]fixWord{
	{{Commit: 1, Len: 1}, {Commit: 2, Len: 3}, {Commit: 1, Len: 2}},
	{{Commit: 0, Len: 1}, {Commit: 3, Len: 2}},
	{{Commit: 2, Len: 0}, {Commit: 1, Len: 1, Upper: true}, {Commit: 5, Len: 1}},
}}

var keyFixes = goracle.Property[fixPlan, KeyClasses]{
	ID: "bug-search.key.fixes",
	Law: goracle.Law{Name: "fixes",
		Statement: "For every bug, its fixes are the 7-to-40 character lowercase hex words on its line that name a commit in the clone, each paired with its parent; a bug with no such fix, or whose only fix is a root commit, is listed as unusable with the reason.",
		Authority: "docs/bug-search.md, Answer keys (a word counts when it is the prefix of a commit in the clone; a bug is unusable when no word names a commit, or when every fix is a root commit); upstream bug-search.key.fixes.",
		Limits:    "Up to five commits of a parent map and four bugs; no word prefixes two commits."},
	Owns:  []string{"key.go#keyClasses", "key.go#fixShas"},
	Cases: []goracle.Case[fixPlan]{{Name: "witness", History: fixWitness, Enters: []string{"unusable: only a root commit", "unusable: no fix sha found in the key line"}}},
	Generate: func(t *goracle.Tape) fixPlan {
		p := fixPlan{Parents: []int{-1}}
		n := 1 + t.Intn(5)
		for i := 1; i < n; i++ {
			p.Parents = append(p.Parents, t.Intn(i+1)-1)
		}
		for range 1 + t.Intn(4) {
			var words []fixWord
			for range t.Intn(4) {
				words = append(words, fixWord{Commit: t.Intn(len(fixSHAs)), Len: t.Intn(len(fixLens)), Upper: t.Intn(5) == 0})
			}
			p.Bugs = append(p.Bugs, words)
		}
		return p
	},
	Runs: 100, Seeds: []uint64{20261124},
	States: []string{"unusable: only a root commit", "unusable: no fix sha found in the key line"},
	Constructed: []goracle.Construction[fixPlan]{
		{Name: "root only", Enters: []string{"unusable: only a root commit"}, Build: func(p fixPlan) fixPlan {
			p.Bugs = append(p.Bugs[:min(len(p.Bugs), 3)], []fixWord{{Commit: 0, Len: 2}})
			return p
		}},
		{Name: "no word", Enters: []string{"unusable: no fix sha found in the key line"}, Build: func(p fixPlan) fixPlan {
			p.Bugs = append(p.Bugs[:min(len(p.Bugs), 3)], []fixWord{{Commit: 0, Len: 0}, {Commit: 5, Len: 3}})
			return p
		}},
	},
	Model: fixesModel, Driver: fixesDriver,
	Calibrations: []goracle.Calibration[fixPlan, KeyClasses]{
		{Name: "root kept as a fix", Case: "witness", Law: "fixes", Corrupt: func(tr goracle.Trace[KeyClasses]) goracle.Trace[KeyClasses] {
			tr[0].Value.Classes = append(tr[0].Value.Classes, KeyClass{"B2", []KeyPair{{SHA: fixSHAs[0]}}})
			return tr
		}},
		{Name: "duplicate fix", Case: "witness", Law: "fixes", Corrupt: func(tr goracle.Trace[KeyClasses]) goracle.Trace[KeyClasses] {
			c := &tr[0].Value.Classes[0]
			c.Pairs = append(c.Pairs, c.Pairs[0])
			return tr
		}},
	},
}

// oracleGit runs git with no user or system config and a fixed identity and date.
func oracleGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=o", "GIT_AUTHOR_EMAIL=o@invalid", "GIT_COMMITTER_NAME=o", "GIT_COMMITTER_EMAIL=o@invalid",
		"GIT_AUTHOR_DATE=2026-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2026-01-01T00:00:00Z")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out)), nil
}

// oracleCommit writes one file and commits it, returning the sha.
func oracleCommit(dir, file, text string) (SHA, error) {
	if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, file)), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
		return "", err
	}
	if _, err := oracleGit(dir, "add", "-A"); err != nil {
		return "", err
	}
	if _, err := oracleGit(dir, "commit", "--quiet", "--no-gpg-sign", "-m", file+" "+text); err != nil {
		return "", err
	}
	sha, err := oracleGit(dir, "rev-parse", "HEAD")
	return SHA(sha), err
}

// Where a key line's fix lives.
const (
	fetchLocal  = "HEAD's history"
	fetchPushed = "pushed after the clone"
	fetchBranch = "another upstream branch"
	fetchNone   = "nowhere"
)

type fetchHistory struct {
	Fixes     []string
	FetchFail bool
}

type fetchSeen struct {
	Found    []bool
	Fetches  int
	Warned   bool
	GitWords bool
}

// fetchModel: local fixes need no fetch; any other line costs one fetch, after
// which pushed and branch fixes count, unless the fetch fails.
func fetchModel(h fetchHistory) goracle.Trace[fetchSeen] {
	want := fetchSeen{Found: []bool{}}
	needs := slices.ContainsFunc(h.Fixes, func(f string) bool { return f != fetchLocal })
	for _, f := range h.Fixes {
		want.Found = append(want.Found, f == fetchLocal || (f != fetchNone && !h.FetchFail))
	}
	if needs {
		want.Fetches = 1
		want.Warned, want.GitWords = h.FetchFail, h.FetchFail
	}
	return goracle.Trace[fetchSeen]{{Checkpoint: "fetch", Value: want}}
}

func fetchDriver(h fetchHistory, r *goracle.Recorder[fetchSeen]) error {
	root, err := os.MkdirTemp("", "fetch-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	up, full := filepath.Join(root, "up"), filepath.Join(root, "full")
	if _, err := oracleGit(root, "init", "--quiet", "-b", "main", up); err != nil {
		return err
	}
	shas := make([]SHA, len(h.Fixes))
	for i, f := range h.Fixes {
		if f == fetchLocal {
			if shas[i], err = oracleCommit(up, "local.txt", fmt.Sprint(i)); err != nil {
				return err
			}
		}
	}
	if _, err := oracleCommit(up, "base.txt", "base"); err != nil {
		return err
	}
	if _, err := oracleGit(root, "clone", "--no-checkout", "--quiet", up, full); err != nil {
		return err
	}
	for i, f := range h.Fixes {
		switch f {
		case fetchPushed:
			shas[i], err = oracleCommit(up, "pushed.txt", fmt.Sprint(i))
		case fetchBranch:
			if _, err = oracleGit(up, "checkout", "--quiet", "-B", "side"); err == nil {
				shas[i], err = oracleCommit(up, "side.txt", fmt.Sprint(i))
			}
			if err == nil {
				_, err = oracleGit(up, "checkout", "--quiet", "main")
			}
		case fetchNone:
			shas[i] = "0bad0bad0bad0bad0bad0bad0bad0bad0bad0bad"
		}
		if err != nil {
			return err
		}
	}
	if h.FetchFail {
		r.Reach("a failed fetch")
		if _, err := oracleGit(full, "remote", "set-url", "origin", filepath.Join(root, "gone")); err != nil {
			return err
		}
	}
	var key Key
	for i, s := range shas {
		key.Bugs = append(key.Bugs, Bug{ID: BugID(keyIDs[i]), HexWords: []string{string(s)}})
	}
	// The shim counts fetches, then runs the real git.
	real, err := exec.LookPath("git")
	if err != nil {
		return err
	}
	shim, log := filepath.Join(root, "bin"), filepath.Join(root, "fetches")
	script := fmt.Sprintf("#!/bin/sh\n[ \"$3\" = fetch ] && echo x >> '%s'\nexec '%s' \"$@\"\n", log, real)
	if err := os.MkdirAll(shim, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(shim, "git"), []byte(script), 0o755); err != nil {
		return err
	}
	path := os.Getenv("PATH")
	defer os.Setenv("PATH", path)
	os.Setenv("PATH", shim+string(os.PathListSeparator)+path)
	var warnings []string
	order, err := keyCommits(full, key, func(s string) { warnings = append(warnings, s) })
	if err != nil {
		return err
	}
	got := fetchSeen{Found: []bool{}, Warned: len(warnings) > 0}
	for _, b := range key.Bugs {
		got.Found = append(got.Found, len(fixShas(b, order)) > 0)
	}
	got.GitWords = got.Warned && strings.Contains(warnings[0], "fatal")
	data, _ := os.ReadFile(log)
	got.Fetches = strings.Count(string(data), "x")
	if got.Fetches > 0 {
		r.Reach("a fetch")
	}
	r.Observe("fetch", got)
	return nil
}

var keyFetch = goracle.Property[fetchHistory, fetchSeen]{
	ID: "bug-search.key.fetch",
	Law: goracle.Law{Name: "fetch",
		Statement: "For every key, a fix sha in HEAD's history is found with no fetch; when a key line names no commit there, origin is fetched once, and a fix pushed upstream since the clone, or on another upstream branch, is found; a sha no upstream commit has is still not found; and when the fetch fails, the run goes on with HEAD's history and warns with git's own words.",
		Authority: "docs/bug-search.md, Snapshots and sealing (the clone fetches what is missing); key.go keyCommits doc; upstream bug-search.key.fetch.",
		Limits:    "One clone of one upstream, up to three key lines with full shas. git's words are recognized by its fatal prefix."},
	Owns: []string{"key.go#keyCommits", "git.go#revList", "git.go#fetchOrigin"},
	Cases: []goracle.Case[fetchHistory]{
		{Name: "local only", History: fetchHistory{Fixes: []string{fetchLocal, fetchLocal}}},
		{Name: "pushed and branch", History: fetchHistory{Fixes: []string{fetchLocal, fetchPushed, fetchBranch}}, Enters: []string{"a fetch"}},
		{Name: "nowhere", History: fetchHistory{Fixes: []string{fetchNone, fetchLocal}}, Enters: []string{"a fetch"}},
		{Name: "fetch fails", History: fetchHistory{Fixes: []string{fetchPushed, fetchLocal}, FetchFail: true}, Enters: []string{"a fetch", "a failed fetch"}},
	},
	States: []string{"a fetch", "a failed fetch"},
	Model:  fetchModel, Driver: fetchDriver,
	Calibrations: []goracle.Calibration[fetchHistory, fetchSeen]{
		{Name: "fetch every run", Case: "local only", Law: "fetch", Corrupt: func(tr goracle.Trace[fetchSeen]) goracle.Trace[fetchSeen] {
			tr[0].Value.Fetches = 1
			return tr
		}},
		{Name: "branch not fetched", Case: "pushed and branch", Law: "fetch", Corrupt: func(tr goracle.Trace[fetchSeen]) goracle.Trace[fetchSeen] {
			tr[0].Value.Found[2] = false
			return tr
		}},
	},
}

func TestKeyFixes(t *testing.T) { keyFixes.Run(t) }
func TestKeyFetch(t *testing.T) { keyFetch.Run(t) }

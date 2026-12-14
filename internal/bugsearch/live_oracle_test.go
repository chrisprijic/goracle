// This oracle owns the live chain: buildLive in git.go, which applies a
// manifest's live patches as a chain of commits on a base and points
// refs/bug-search/live at the last, and the snapshot command that builds or
// clears it. It owns git.go#buildLive and git.go#clearLive.
//
//	buildLive(full, {base, [L1, L2]}) // → L1 on base, L2 on L1, refs/bug-search/live at L2, no branch live
//	buildLive(full, same, polluted)   // → the same shas, whatever the environment or config
//	buildLive(full, {base, [broken]}) // → live patch broken (<file>) does not apply on <base>: <git's reason>
//	Snapshot(repo without live, o)    // → the ref is gone, the chain no longer listed
//
// The laws. For every live-fix list, built by buildLive or by the snapshot
// command, fix k applies on fix k-1 with the base first, so each commit's
// parent is the commit before it and its files hold the base and the fixes
// up to it, the live ref names the last commit (the clone gets no branch
// live), the clone's commits list the chain after the base, and once the
// manifest drops its live fixes the next snapshot removes the ref (chain).
// For every live-fix list, the shas depend only on the base, the patches and
// their order, with identity and date fixed (shas). A patch that does not
// apply fails the build, naming that patch and carrying git's reason
// (patch). The build's scratch folder lies under the cache, is gone when the
// build ends, and the build does not depend on the temporary directory
// (scratch).
//
// The patches are made by git diff in a separate repo that holds the model's
// states, so the model is the list of states.
//
// Limits: appends to two files and creations of a third, up to three fixes.
// The documented identity is bug-search <bug-search@invalid> at 2026-11-14
// (git.go liveIdentity).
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

var liveBase = []upFile{{Path: "a.txt", Text: "a0\n"}, {Path: "b.txt", Text: "b0\n"}}

// liveStates: the base, then each fix's whole tree. Edit 0 appends to a.txt, 1 to b.txt, 2 creates c<k>.txt.
func liveStates(edits []int) [][]upFile {
	states := [][]upFile{liveBase}
	for k, e := range edits {
		t := slices.Clone(states[len(states)-1])
		switch e {
		case 0, 1:
			t[e].Text += fmt.Sprintf("fix %d\n", k+1)
		case 2:
			t = append(t, upFile{Path: fmt.Sprintf("c%d.txt", k+1), Text: "new\n"})
		}
		states = append(states, t)
	}
	return states
}

type liveWorld struct {
	dir, full string
	base      SHA
	patches   []LivePatch
}

// liveSetup makes an upstream with the base, a clone of it, and one patch per fix.
func liveSetup(edits []int) (*liveWorld, error) {
	dir, err := os.MkdirTemp("", "live-")
	if err != nil {
		return nil, err
	}
	w := &liveWorld{dir: dir, full: filepath.Join(dir, "cache", "repos", "alpha", "full")}
	states := liveStates(edits)
	maker := filepath.Join(dir, "maker")
	shas, err := upstreamRepo(maker, states...)
	if err != nil {
		return w, err
	}
	w.base = shas[0]
	if err := os.MkdirAll(filepath.Dir(w.full), 0o755); err != nil {
		return w, err
	}
	if _, err := oracleGit("", "clone", "--quiet", "--no-checkout", maker, w.full); err != nil {
		return w, err
	}
	// The clone has only the base: the fixes reach it as patches.
	if _, err := oracleGit(w.full, "update-ref", "refs/heads/main", string(w.base)); err != nil {
		return w, err
	}
	for _, ref := range []string{"refs/remotes/origin/main", "refs/remotes/origin/HEAD"} {
		_, _ = oracleGit(w.full, "update-ref", "-d", ref)
	}
	for k := range edits {
		diff, err := oracleGit(maker, "diff", string(shas[k]), string(shas[k+1]))
		if err != nil {
			return w, err
		}
		file := filepath.Join(dir, "keys", "live", fmt.Sprintf("L%d.patch", k+1))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return w, err
		}
		if err := os.WriteFile(file, []byte(diff+"\n"), 0o644); err != nil {
			return w, err
		}
		w.patches = append(w.patches, LivePatch{ID: BugID(fmt.Sprintf("L%d", k+1)), File: file})
	}
	return w, nil
}

type chainSeen struct {
	Trees     []map[string]string // each chain commit's files, base first
	Linked    bool                // each commit's parent is the one before
	RefAtLast bool
	Branch    bool // a branch named live
	Listed    int  // chain commits the clone's commit list holds after the base
	Cleared   bool // after a snapshot without live fixes: no ref, the chain no longer listed
}

func chainModel(edits []int) goracle.Trace[chainSeen] {
	var trees []map[string]string
	for _, t := range liveStates(edits) {
		m := map[string]string{}
		for _, f := range t {
			m[f.Path] = f.Text
		}
		trees = append(trees, m)
	}
	return goracle.Trace[chainSeen]{{Checkpoint: "chain", Value: chainSeen{Trees: trees, Linked: true, RefAtLast: true, Listed: len(edits), Cleared: true}}}
}

func chainDriver(edits []int, r *goracle.Recorder[chainSeen]) error {
	if len(edits) > 1 {
		r.Reach("a chain of several fixes")
	}
	w, err := liveSetup(edits)
	if w != nil {
		defer removeTree(w.dir)
	}
	if err != nil {
		return err
	}
	if err := buildLive(w.full, &LiveFixes{Base: w.base, Patches: w.patches}); err != nil {
		return err
	}
	last := revParse(w.full, LiveRef)
	var chain []SHA
	for c := last; c != "" && c != w.base; c = revParse(w.full, string(c)+"^") {
		chain = append([]SHA{c}, chain...)
	}
	chain = append([]SHA{w.base}, chain...)
	s := chainSeen{Linked: len(chain) == len(edits)+1 && chain[0] == w.base, RefAtLast: last != "" && last == chain[len(chain)-1]}
	for _, c := range chain {
		names, err := oracleGit(w.full, "ls-tree", "-r", "--name-only", string(c))
		if err != nil {
			return err
		}
		m := map[string]string{}
		for _, n := range strings.Fields(names) {
			text, _ := oracleGit(w.full, "show", string(c)+":"+n)
			m[n] = text + "\n"
		}
		s.Trees = append(s.Trees, m)
	}
	branches, _ := oracleGit(w.full, "branch", "--list", "live")
	s.Branch = branches != ""
	listed, err := revList(w.full, false)
	if err != nil {
		return err
	}
	for _, c := range chain[1:] {
		if slices.Contains(listed, c) {
			s.Listed++
		}
	}
	// The manifest drops its live fixes: the next snapshot clears the ref.
	cache := filepath.Join(w.dir, "cache")
	repo := snapRepo(cache, filepath.Join(w.dir, "maker"), w.base)
	if err := oracleGit2(w.full, "remote", "set-url", "origin", repo.URL); err != nil {
		return err
	}
	if _, err := Snapshot(repo, snapOpts(cache, false)); err != nil {
		return err
	}
	after, err := revList(w.full, false)
	s.Cleared = revParse(w.full, LiveRef) == "" && !slices.ContainsFunc(chain[1:], func(c SHA) bool { return slices.Contains(after, c) })
	r.Observe("chain", s)
	return err
}

func oracleGit2(dir string, args ...string) error {
	_, err := oracleGit(dir, args...)
	return err
}

func genEdits(t *goracle.Tape) []int {
	n := 1 + t.Intn(3)
	out := make([]int, n)
	for i := range out {
		out[i] = t.Intn(3)
	}
	return out
}

var liveChain = goracle.Property[[]int, chainSeen]{
	ID: "bench-live.chain",
	Law: goracle.Law{Name: "chain",
		Statement: "For every live-fix list, built by buildLive or by the snapshot command, fix k applies on fix k-1 with the base first, so each commit's parent is the commit before it and its files hold the base and the fixes up to it, the ref refs/bug-search/live names the last commit (the clone gets no branch live), and the clone's commits list the chain after the base, and once the manifest drops its live fixes, the next snapshot removes the ref, and the chain is no longer listed.",
		Authority: "git.go buildLive and clearLive docs, revList (the live chain when the clone has it). docs/bug-search.md, Live fixes. Upstream decision (Kyle Mathews, 2026-11-24).",
		Limits:    "Appends to two files and creations of a third, lists of up to three fixes. A patch that does not apply is bench-live.patch's."},
	Owns:     []string{"git.go#buildLive", "git.go#clearLive", "git.go#revList", "snapshot.go#ensureClone"},
	Cases:    []goracle.Case[[]int]{{Name: "append, create, append", History: []int{0, 2, 1}, Enters: []string{"a chain of several fixes"}}},
	Generate: genEdits, Runs: 2, Seeds: []uint64{20261124},
	States: []string{"a chain of several fixes"},
	Constructed: []goracle.Construction[[]int]{{Name: "one more fix", Enters: []string{"a chain of several fixes"}, Build: func(h []int) []int {
		return append(slices.Clone(h[:min(2, len(h))]), 0)
	}}},
	Model: chainModel, Driver: chainDriver,
	Calibrations: []goracle.Calibration[[]int, chainSeen]{{Name: "a branch named live", Case: "append, create, append", Law: "chain", Corrupt: func(tr goracle.Trace[chainSeen]) goracle.Trace[chainSeen] {
		tr[0].Value.Branch = true
		return tr
	}}},
}

type shasSeen struct {
	SameAnywhere, PrefixSame bool
	Messages                 []string
	Identities               []string
}

const liveWho = "bug-search <bug-search@invalid> 1794614400 +0000"

func shasModel(edits []int) goracle.Trace[shasSeen] {
	s := shasSeen{SameAnywhere: true, PrefixSame: true}
	for k := range edits {
		s.Messages = append(s.Messages, fmt.Sprintf("live fix L%d", k+1))
		s.Identities = append(s.Identities, liveWho+" | "+liveWho)
	}
	return goracle.Trace[shasSeen]{{Checkpoint: "shas", Value: s}}
}

func chainOf(full string) []string {
	out, _ := oracleGit(full, "log", "--reverse", "--format=%H", "refs/bug-search/live", "--not", "refs/heads/main")
	return strings.Fields(out)
}

func shasDriver(edits []int, r *goracle.Recorder[shasSeen]) error {
	if len(edits) > 1 {
		r.Reach("a prefix of a longer list")
	}
	var chains [][]string
	var w0 *liveWorld
	for build := range 3 {
		w, err := liveSetup(edits)
		if w != nil {
			defer removeTree(w.dir)
		}
		if err != nil {
			return err
		}
		patches := w.patches
		switch build {
		case 1: // relative paths, a polluted environment and a clone config that would change a sha
			cwd, _ := os.Getwd()
			patches = slices.Clone(patches)
			for i := range patches {
				patches[i].File, _ = filepath.Rel(cwd, patches[i].File)
			}
			cfg := filepath.Join(w.dir, "gitconfig")
			if err := os.WriteFile(cfg, []byte("[commit]\n\tgpgsign = true\n[user]\n\tname = Polluted\n  bad line\n"), 0o644); err != nil {
				return err
			}
			for _, kv := range [][2]string{{"core.whitespace", "trailing-space"}, {"apply.whitespace", "fix"}, {"i18n.commitEncoding", "ISO-8859-1"}} {
				if _, err := oracleGit(w.full, "config", kv[0], kv[1]); err != nil {
					return err
				}
			}
			for k, v := range map[string]string{"GIT_AUTHOR_NAME": "Polluted", "GIT_AUTHOR_DATE": "2001-01-01T00:00:00Z", "GIT_CONFIG_GLOBAL": cfg, "GIT_CONFIG_SYSTEM": cfg, "GIT_DIR": filepath.Join(w.dir, "nowhere")} {
				old, had := os.LookupEnv(k)
				os.Setenv(k, v)
				if had {
					defer os.Setenv(k, old)
				} else {
					defer os.Unsetenv(k)
				}
			}
		case 2: // the first fix alone
			patches = patches[:1]
		}
		err = buildLive(w.full, &LiveFixes{Base: w.base, Patches: patches})
		if build == 1 {
			for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_DATE", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "GIT_DIR"} {
				os.Unsetenv(k)
			}
		}
		if err != nil {
			return err
		}
		chains = append(chains, chainOf(w.full))
		if build == 0 {
			w0 = w
		}
	}
	s := shasSeen{SameAnywhere: slices.Equal(chains[0], chains[1]), PrefixSame: len(chains[2]) == 1 && len(chains[0]) > 0 && chains[2][0] == chains[0][0]}
	for _, c := range chains[0] {
		msg, _ := oracleGit(w0.full, "log", "-1", "--format=%s", c)
		who, _ := oracleGit(w0.full, "log", "-1", "--format=%an <%ae> %ad | %cn <%ce> %cd", "--date=raw", c)
		s.Messages, s.Identities = append(s.Messages, msg), append(s.Identities, who)
	}
	r.Observe("shas", s)
	return nil
}

var liveShas = goracle.Property[[]int, shasSeen]{
	ID: "bench-live.shas",
	Law: goracle.Law{Name: "shas",
		Statement: "For every live-fix list, the commit shas depend only on the base, the patches and their order, with identity and date fixed: the same list gives the same shas with absolute or relative patch paths and under any environment or git config, a prefix of the list gives the prefix's shas, and every commit carries the fixed identity, date and message.",
		Authority: "git.go liveIdentity and livePinned docs, buildLive (a rebuild gives the same shas). Upstream decision (Kyle Mathews, 2026-11-24).",
		Limits:    "The polluted run sets another author and date, a global and a system config that ask for a signature (with a malformed line), a GIT_DIR that names no repository, and in the clone a whitespace policy and another commit encoding. The prefix is the first fix. The environment is restored before the next build."},
	Owns:     []string{"git.go#buildLive", "git.go#isolatedGitEnv", "git.go#liveGit"},
	Cases:    []goracle.Case[[]int]{{Name: "two appends and a creation", History: []int{0, 1, 2}, Enters: []string{"a prefix of a longer list"}}},
	Generate: genEdits, Runs: 2, Seeds: []uint64{20261124},
	Measured: []string{"a prefix of a longer list"},
	Model:    shasModel, Driver: shasDriver,
	Calibrations: []goracle.Calibration[[]int, shasSeen]{{Name: "the polluted author used", Case: "two appends and a creation", Law: "shas", Corrupt: func(tr goracle.Trace[shasSeen]) goracle.Trace[shasSeen] {
		tr[0].Value.SameAnywhere = false
		return tr
	}}},
}

type patchSeen struct {
	Refused, NamesFix, NamesFile, GitSaid, NoRef bool
}

// patchDriver breaks fix b, an append to a.txt: its context line is one a.txt never had.
func patchDriver(h []int, r *goracle.Recorder[patchSeen]) error {
	b := h[0]
	edits := slices.Clone(h[1:])
	edits[b] = 0
	if b > 0 {
		r.Reach("a broken fix after a good one")
	}
	w, err := liveSetup(edits)
	if w != nil {
		defer removeTree(w.dir)
	}
	if err != nil {
		return err
	}
	data, err := os.ReadFile(w.patches[b].File)
	if err != nil {
		return err
	}
	broken := strings.Replace(string(data), "\n a0\n", "\n no such line\n", 1)
	if err := os.WriteFile(w.patches[b].File, []byte(broken), 0o644); err != nil {
		return err
	}
	err = buildLive(w.full, &LiveFixes{Base: w.base, Patches: w.patches})
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	r.Observe("build", patchSeen{Refused: err != nil, NamesFix: strings.Contains(msg, fmt.Sprintf("live patch L%d ", b+1)),
		NamesFile: strings.Contains(msg, w.patches[b].File), GitSaid: strings.Contains(msg, "error: patch failed: a.txt"), NoRef: revParse(w.full, LiveRef) == ""})
	return nil
}

var livePatch = goracle.Property[[]int, patchSeen]{
	ID: "bench-live.patch",
	Law: goracle.Law{Name: "patch",
		Statement: "For every live-fix list, a patch that does not apply fails the build, and the error names that patch and carries git's own reason.",
		Authority: "git.go buildLive (live patch <id> (<file>) does not apply on <parent>). Upstream decision (Kyle Mathews, 2026-11-24).",
		Limits:    "The broken patch is an append to a.txt whose context line does not exist. git's reason is its patch failed line."},
	Owns:  []string{"git.go#buildLive"},
	Cases: []goracle.Case[[]int]{{Name: "the second of three", History: []int{1, 2, 0, 1}, Enters: []string{"a broken fix after a good one"}}, {Name: "the only one", History: []int{0, 0}}},
	Generate: func(t *goracle.Tape) []int {
		e := genEdits(t)
		return append([]int{t.Intn(len(e))}, e...)
	},
	Runs: 3, Seeds: []uint64{20261124},
	Measured: []string{"a broken fix after a good one"},
	Model: func([]int) goracle.Trace[patchSeen] {
		return goracle.Trace[patchSeen]{{Checkpoint: "build", Value: patchSeen{true, true, true, true, true}}}
	},
	Driver: patchDriver,
	Calibrations: []goracle.Calibration[[]int, patchSeen]{{Name: "git's reason dropped", Case: "the second of three", Law: "patch", Corrupt: func(tr goracle.Trace[patchSeen]) goracle.Trace[patchSeen] {
		tr[0].Value.GitSaid = false
		return tr
	}}},
}

type scratchSeen struct {
	Built, UnderCache, Gone bool
}

// scratchDriver runs buildLive with TMPDIR missing and git behind a shim that logs each GIT_INDEX_FILE.
func scratchDriver(edits []int, r *goracle.Recorder[scratchSeen]) error {
	r.Reach("a build with no temporary directory")
	w, err := liveSetup(edits)
	if w != nil {
		defer removeTree(w.dir)
	}
	if err != nil {
		return err
	}
	real, err := exec.LookPath("git")
	if err != nil {
		return err
	}
	bin, log := filepath.Join(w.dir, "bin"), filepath.Join(w.dir, "index.log")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		return err
	}
	shim := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"$GIT_INDEX_FILE\" >> %q\nexec %q \"$@\"\n", log, real)
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(shim), 0o755); err != nil {
		return err
	}
	for k, v := range map[string]string{"PATH": bin + string(os.PathListSeparator) + os.Getenv("PATH"), "TMPDIR": filepath.Join(w.dir, "no-tmp")} {
		old, had := os.LookupEnv(k)
		os.Setenv(k, v)
		if had {
			defer os.Setenv(k, old)
		} else {
			defer os.Unsetenv(k)
		}
	}
	err = buildLive(w.full, &LiveFixes{Base: w.base, Patches: w.patches})
	data, _ := os.ReadFile(log)
	cache := filepath.Dir(w.full)
	s := scratchSeen{Built: err == nil, UnderCache: len(strings.TrimSpace(string(data))) > 0}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if !strings.HasPrefix(line, filepath.Join(cache, ".live-")) {
			s.UnderCache = false
		}
	}
	left, _ := filepath.Glob(filepath.Join(cache, ".live-*"))
	s.Gone = len(left) == 0
	r.Observe("scratch", s)
	return nil
}

var liveScratch = goracle.Property[[]int, scratchSeen]{
	ID: "bench-live.scratch",
	Law: goracle.Law{Name: "scratch",
		Statement: "For every live-fix list, the build's scratch folder lies under the cache and is gone when the build ends, and the build does not depend on the temporary directory.",
		Authority: "git.go buildLive (a scratch folder beside the clone, removed at the end). Upstream decision (Kyle Mathews, 2026-11-24).",
		Limits:    "TMPDIR names a folder that does not exist. The location is judged by the git index file each git command is given, logged by a git shim on PATH."},
	Owns:     []string{"git.go#buildLive"},
	Cases:    []goracle.Case[[]int]{{Name: "two fixes", History: []int{0, 2}, Enters: []string{"a build with no temporary directory"}}},
	Generate: genEdits, Runs: 2, Seeds: []uint64{20261124},
	Measured: []string{"a build with no temporary directory"},
	Model: func([]int) goracle.Trace[scratchSeen] {
		return goracle.Trace[scratchSeen]{{Checkpoint: "scratch", Value: scratchSeen{true, true, true}}}
	},
	Driver: scratchDriver,
	Calibrations: []goracle.Calibration[[]int, scratchSeen]{{Name: "a scratch folder left", Case: "two fixes", Law: "scratch", Corrupt: func(tr goracle.Trace[scratchSeen]) goracle.Trace[scratchSeen] {
		tr[0].Value.Gone = false
		return tr
	}}},
}

func TestBenchLiveChain(t *testing.T)   { liveChain.Run(t) }
func TestBenchLiveShas(t *testing.T)    { liveShas.Run(t) }
func TestBenchLivePatch(t *testing.T)   { livePatch.Run(t) }
func TestBenchLiveScratch(t *testing.T) { liveScratch.Run(t) }

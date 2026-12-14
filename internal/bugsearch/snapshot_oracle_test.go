// This oracle owns the snapshot command's builds: Snapshot in snapshot.go,
// which clones a manifest URL, archives its cutoff into snap/, and refuses to
// replace a snapshot whose inputs changed. It owns snapshot.go#Snapshot and
// snapshot.go#ensureClone.
//
//	Snapshot(repo{url U0, cutoff a1}, o) // → created: snap/ is a1's tree, the clone's origin U0
//	Snapshot(repo{url U0, cutoff a1}, o) // → up-to-date: nothing touched, still read-only
//	Snapshot(repo{url U1, cutoff b1}, o) // → refused: made from another url, cutoff or setup
//	Snapshot(repo{url U1, cutoff b1}, force) // → created from a new clone of U1
//	Snapshot(repo{url "/nowhere"}, o)    // → alpha: git clone failed: <git's words>, no partial clone
//
// The laws. For every manifest repo, snapshot makes snap/ the archive of its
// cutoff from a clone of its manifest URL, and a URL change makes a new
// clone (clone). For every finished snapshot, snapshot with the same url,
// cutoff and setup reports up-to-date, changes nothing and leaves it
// read-only, and with another url, cutoff or setup, or over a setup that
// never finished (a torn marker included), it refuses, naming why, and
// leaves the clone as it was (its origin and its live fixes), until --force
// rebuilds it (rebuild). For every snapshot that fails, the error names the
// repo and what failed and carries the tool's own message, a failed clone
// leaves no partial clone, and a failed archive no partial snapshot
// (failure).
//
// The drivers build real upstreams and run the real Snapshot. The clone law
// marks the clone after each step to see whether the next step made a new
// one. The model reads the plan.
//
// Limits: three small upstreams, the third gaining a commit after the first
// step, on its branch or on a ref that is no branch. Setups are shell one
// liners. A blob is removed from a clone made with loose objects.
package bugsearch

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

// cloneTrees: per upstream, its commits' trees. U2's second commit comes after the first step.
func cloneTrees(u, c int) []upFile {
	return []upFile{{Path: "who.txt", Text: fmt.Sprintf("U%d commit %d", u, c)}, {Path: "src/main.txt", Text: fmt.Sprintf("main %d.%d", u, c)}}
}

type cloneStep struct{ URL, Cutoff int }

type clonePlan struct {
	Steps  []cloneStep
	OnRefs bool // U2's late commit is on a ref that is no branch
}

type cloneSeen struct {
	Status string
	Files  map[string]string
	Origin string
	Fresh  bool
}

func cloneModel(p clonePlan) goracle.Trace[cloneSeen] {
	var tr goracle.Trace[cloneSeen]
	for i, s := range p.Steps {
		status := Created
		if i > 0 && p.Steps[i-1] == s {
			status = UpToDate
		}
		files := map[string]string{}
		for _, f := range cloneTrees(s.URL, s.Cutoff) {
			files[f.Path] = f.Text
		}
		tr = append(tr, goracle.Observation[cloneSeen]{Checkpoint: fmt.Sprintf("step %d", i), Value: cloneSeen{
			Status: string(status), Files: files, Origin: fmt.Sprintf("U%d", s.URL), Fresh: i == 0 || p.Steps[i-1].URL != s.URL}})
	}
	return tr
}

func snapFiles(snap string) (map[string]string, error) {
	out := map[string]string{}
	err := filepath.WalkDir(snap, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		rel, _ := filepath.Rel(snap, path)
		out[filepath.ToSlash(rel)] = string(data)
		return err
	})
	return out, err
}

func cloneDriver(p clonePlan, r *goracle.Recorder[cloneSeen]) error {
	dir, err := os.MkdirTemp("", "snap-clone-")
	if err != nil {
		return err
	}
	defer removeTree(dir)
	var ups []string
	var shas [][]SHA
	for u := range 3 {
		up := filepath.Join(dir, fmt.Sprintf("U%d", u))
		trees := [][]upFile{cloneTrees(u, 0), cloneTrees(u, 1)}
		if u == 2 {
			trees = trees[:1]
		}
		s, err := upstreamRepo(up, trees...)
		if err != nil {
			return err
		}
		ups, shas = append(ups, up), append(shas, s)
	}
	cache := filepath.Join(dir, "cache")
	for i, s := range p.Steps {
		if i == 1 {
			// U2 gains a commit after the first step.
			_, err := oracleCommit(ups[2], "who.txt", cloneTrees(2, 1)[0].Text)
			if err == nil {
				_, err = oracleCommit(ups[2], "src/main.txt", cloneTrees(2, 1)[1].Text)
			}
			if err != nil {
				return err
			}
			head, _ := oracleGit(ups[2], "rev-parse", "HEAD")
			shas[2] = append(shas[2], SHA(head))
			if p.OnRefs {
				if _, err := oracleGit(ups[2], "update-ref", "refs/other/late", head); err != nil {
					return err
				}
				if _, err := oracleGit(ups[2], "reset", "--quiet", "--hard", string(shas[2][0])); err != nil {
					return err
				}
			}
		}
		if s.URL == 2 && s.Cutoff == 1 {
			r.Reach(map[bool]string{false: "a cutoff added on the branch after a clone", true: "a cutoff on a ref that is no branch"}[p.OnRefs])
		}
		if i > 0 && p.Steps[i-1].URL != s.URL {
			r.Reach("a url change")
		}
		repo := snapRepo(cache, ups[s.URL], shas[s.URL][s.Cutoff])
		force := i > 0 && p.Steps[i-1] != s
		status, err := Snapshot(repo, snapOpts(cache, force))
		if err != nil {
			return err
		}
		// The previous step marked its clone: a new clone has no mark.
		fresh := !exists(filepath.Join(repo.Full, ".git", "oracle-mark"))
		files, err := snapFiles(repo.Snap)
		if err != nil {
			return err
		}
		origin, _ := oracleGit(repo.Full, "config", "--get", "remote.origin.url")
		label := map[string]string{ups[0]: "U0", ups[1]: "U1", ups[2]: "U2"}[origin]
		r.Observe(fmt.Sprintf("step %d", i), cloneSeen{Status: string(status), Files: files, Origin: label, Fresh: fresh})
		if err := os.WriteFile(filepath.Join(repo.Full, ".git", "oracle-mark"), nil, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func genClone(t *goracle.Tape) clonePlan {
	p := clonePlan{OnRefs: t.Intn(2) == 0}
	n := 1 + t.Intn(4)
	for range n {
		u := t.Intn(3)
		c := t.Intn(2)
		if u == 2 && len(p.Steps) == 0 {
			c = 0
		}
		p.Steps = append(p.Steps, cloneStep{URL: u, Cutoff: c})
	}
	return p
}

var snapshotClone = goracle.Property[clonePlan, cloneSeen]{
	ID: "bench-snapshot.clone",
	Law: goracle.Law{Name: "clone",
		Statement: "For every manifest repo, snapshot makes snap/ the archive of its cutoff from a clone of its manifest URL, and a URL change makes a new clone.",
		Authority: "snapshot.go Snapshot and ensureClone docs (a new clone when the URL changed, a missing cutoff fetched by sha). docs/bug-search.md, snapshot. Upstream decision (Kyle Mathews, 2026-11-24).",
		Limits:    "Three small upstreams, the third gaining a commit after the first step. A step that changes its inputs forces the rebuild, by the refusal rule. Setup is empty."},
	Owns: []string{"snapshot.go#Snapshot", "snapshot.go#ensureClone", "git.go#archiveInto"},
	Cases: []goracle.Case[clonePlan]{
		{Name: "url change, then a late cutoff on a ref", History: clonePlan{OnRefs: true, Steps: []cloneStep{{0, 0}, {0, 0}, {1, 1}, {2, 1}}}, Enters: []string{"a url change", "a cutoff on a ref that is no branch"}},
		{Name: "a late cutoff on the branch", History: clonePlan{Steps: []cloneStep{{2, 0}, {2, 1}}}, Enters: []string{"a cutoff added on the branch after a clone"}},
	},
	Generate: genClone, Runs: 4, Seeds: []uint64{20261124},
	States: []string{"a url change"}, Measured: []string{"a cutoff on a ref that is no branch", "a cutoff added on the branch after a clone"},
	Constructed: []goracle.Construction[clonePlan]{{Name: "a url change", Enters: []string{"a url change"}, Build: func(p clonePlan) clonePlan {
		last := p.Steps[len(p.Steps)-1]
		p.Steps = append(slices.Clone(p.Steps), cloneStep{URL: (last.URL + 1) % 2, Cutoff: 0})
		return p
	}}},
	Model: cloneModel, Driver: cloneDriver,
	Calibrations: []goracle.Calibration[clonePlan, cloneSeen]{
		{Name: "the old clone kept on a url change", Case: "url change, then a late cutoff on a ref", Law: "clone", Corrupt: func(tr goracle.Trace[cloneSeen]) goracle.Trace[cloneSeen] {
			tr[2].Value.Fresh, tr[2].Value.Origin = false, "U0"
			return tr
		}},
		{Name: "the branch tip archived", Case: "a late cutoff on the branch", Law: "clone", Corrupt: func(tr goracle.Trace[cloneSeen]) goracle.Trace[cloneSeen] {
			tr[1].Value.Files = tr[0].Value.Files
			return tr
		}},
	},
}

// A rebuild history: a first run, a marker maybe torn, a second run maybe forced.
type rebuildRun struct {
	URL, Cutoff int
	Fail, Live  bool // setup exit 3, a live patch on the cutoff
}

type rebuildPlan struct {
	First, Second rebuildRun
	Torn, Force   bool
}

type rebuildSeen struct {
	Result    string
	Origin    string
	Live      bool
	Untouched bool // for an up-to-date run: no mtime under the repo's cache folder changed, the snapshot read-only
}

func (r rebuildRun) setup() []string {
	if r.Fail {
		return []string{"exit 3"}
	}
	return []string{"echo ok"}
}

func rebuildModel(p rebuildPlan) goracle.Trace[rebuildSeen] {
	finished := !p.First.Fail && !p.Torn
	same := finished && p.First.URL == p.Second.URL && p.First.Cutoff == p.Second.Cutoff && p.First.Fail == p.Second.Fail
	s := rebuildSeen{Origin: fmt.Sprintf("U%d", p.First.URL), Live: p.First.Live}
	switch {
	case !same && !p.Force && !finished:
		s.Result = "refused: its setup never finished"
	case !same && !p.Force:
		s.Result = "refused: was made from another url, cutoff or setup"
	case same && !p.Force:
		s.Result, s.Untouched = "up-to-date", true
	default:
		s.Origin, s.Live = fmt.Sprintf("U%d", p.Second.URL), p.Second.Live
		s.Result = map[bool]string{false: "created", true: "setup failed"}[p.Second.Fail]
	}
	return goracle.Trace[rebuildSeen]{{Checkpoint: "second run", Value: s}}
}

func cacheTimes(root string) map[string]time.Time {
	out := map[string]time.Time{}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err == nil {
			if info, ierr := d.Info(); ierr == nil {
				out[path] = info.ModTime()
			}
		}
		return nil
	})
	return out
}

func rebuildDriver(p rebuildPlan, r *goracle.Recorder[rebuildSeen]) error {
	dir, err := os.MkdirTemp("", "snap-rebuild-")
	if err != nil {
		return err
	}
	defer removeTree(dir)
	var ups []string
	var shas [][]SHA
	for u := range 2 {
		up := filepath.Join(dir, fmt.Sprintf("U%d", u))
		s, err := upstreamRepo(up, cloneTrees(u, 0), cloneTrees(u, 1))
		if err != nil {
			return err
		}
		ups, shas = append(ups, up), append(shas, s)
	}
	patch := filepath.Join(dir, "keys", "live", "L1.patch")
	if err := os.MkdirAll(filepath.Dir(patch), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(patch, []byte("diff --git a/LIVE.txt b/LIVE.txt\nnew file mode 100644\n--- /dev/null\n+++ b/LIVE.txt\n@@ -0,0 +1 @@\n+live\n"), 0o644); err != nil {
		return err
	}
	cache := filepath.Join(dir, "cache")
	repoOf := func(run rebuildRun) *Repo {
		repo := snapRepo(cache, ups[run.URL], shas[run.URL][run.Cutoff], run.setup()...)
		if run.Live {
			repo.LiveFixes = &LiveFixes{Base: repo.Cutoff, Patches: []LivePatch{{ID: "L1", File: patch}}}
		}
		return repo
	}
	first := repoOf(p.First)
	if _, err := Snapshot(first, snapOpts(cache, false)); (err != nil) != p.First.Fail {
		return fmt.Errorf("first run: %v", err)
	}
	if p.Torn && !p.First.Fail {
		r.Reach("a torn marker")
		data, err := os.ReadFile(first.Done)
		if err != nil {
			return err
		}
		if err := os.WriteFile(first.Done, data[:len(data)/2], 0o644); err != nil {
			return err
		}
	}
	second := repoOf(p.Second)
	before := cacheTimes(filepath.Join(cache, "repos"))
	status, err := Snapshot(second, snapOpts(cache, p.Force))
	s := rebuildSeen{Result: string(status)}
	switch {
	case err != nil && strings.Contains(err.Error(), "rerun with --force"):
		r.Reach("a refused run")
		s.Result = "refused: " + strings.TrimSuffix(strings.SplitN(err.Error(), " exists but ", 2)[1], "; rerun with --force to rebuild it")
	case err != nil && strings.Contains(err.Error(), "setup command failed"):
		s.Result = "setup failed"
	case err != nil:
		return err
	}
	if status == UpToDate {
		r.Reach("an up-to-date run")
		writable := false
		_ = filepath.WalkDir(second.Snap, func(_ string, d fs.DirEntry, err error) error {
			if info, ierr := d.Info(); err == nil && ierr == nil && d.Type()&fs.ModeSymlink == 0 && info.Mode()&0o222 != 0 {
				writable = true
			}
			return nil
		})
		s.Untouched = fmt.Sprint(before) == fmt.Sprint(cacheTimes(filepath.Join(cache, "repos"))) && !writable
	}
	origin, _ := oracleGit(second.Full, "config", "--get", "remote.origin.url")
	s.Origin = map[string]string{ups[0]: "U0", ups[1]: "U1"}[origin]
	s.Live = revParse(second.Full, LiveRef) != ""
	r.Observe("second run", s)
	return nil
}

func genRebuild(t *goracle.Tape) rebuildPlan {
	run := func() rebuildRun {
		return rebuildRun{URL: t.Intn(2), Cutoff: t.Intn(2), Fail: t.Intn(5) == 0, Live: t.Intn(2) == 0}
	}
	p := rebuildPlan{First: run(), Torn: t.Intn(5) == 0, Force: t.Intn(3) == 0}
	p.Second = p.First
	if t.Intn(2) == 0 {
		p.Second = run()
	}
	// An up-to-date run rebuilds the live chain in the clone (as upstream does), so whether it
	// changes nothing with live fixes is not settled: such runs have none.
	if p.Second.URL == p.First.URL && p.Second.Cutoff == p.First.Cutoff && p.Second.Fail == p.First.Fail {
		p.Second.Live = p.First.Live
		if !p.Force {
			p.First.Live, p.Second.Live = false, false
		}
	}
	return p
}

var snapshotRebuild = goracle.Property[rebuildPlan, rebuildSeen]{
	ID: "bench-snapshot.rebuild",
	Law: goracle.Law{Name: "rebuild",
		Statement: "For every finished snapshot, snapshot with the same url, cutoff and setup reports up-to-date, changes nothing and leaves it read-only, and with another url, cutoff or setup, or over a setup that never finished (a marker cut off mid-write included), it refuses, naming why, and leaves the clone as it was (its origin and its live fixes), until --force rebuilds it.",
		Authority: "snapshot.go Snapshot doc (a refused run changes nothing) and snapshotLocked. docs/bug-search.md, snapshot --force. Upstream decision (Kyle Mathews, 2026-11-24).",
		Limits:    "Upstreams U0 and U1, two cutoffs each, setups of echo ok and exit 3, one live patch on the cutoff. Untouched compares the modification times under the repo's cache folder. An up-to-date run with live fixes rebuilds the live chain (Go and upstream alike), so up-to-date runs here have none."},
	Owns: []string{"snapshot.go#Snapshot", "snapshot.go#snapshotLocked", "seal.go#readSnapDone"},
	Cases: []goracle.Case[rebuildPlan]{
		{Name: "same inputs", History: rebuildPlan{First: rebuildRun{}, Second: rebuildRun{}}, Enters: []string{"an up-to-date run"}},
		{Name: "another url with live fixes", History: rebuildPlan{First: rebuildRun{Live: true}, Second: rebuildRun{URL: 1}}, Enters: []string{"a refused run"}},
		{Name: "a torn marker", History: rebuildPlan{First: rebuildRun{}, Second: rebuildRun{}, Torn: true}, Enters: []string{"a refused run", "a torn marker"}},
		{Name: "forced over another cutoff", History: rebuildPlan{First: rebuildRun{Live: true}, Second: rebuildRun{Cutoff: 1}, Force: true}},
	},
	Generate: genRebuild, Runs: 5, Seeds: []uint64{20261124},
	States: []string{"an up-to-date run", "a refused run"}, Measured: []string{"a torn marker"},
	Constructed: []goracle.Construction[rebuildPlan]{
		{Name: "the same again", Enters: []string{"an up-to-date run"}, Build: func(p rebuildPlan) rebuildPlan {
			p.First.Fail, p.First.Live, p.Torn, p.Force = false, false, false, false
			p.Second = rebuildRun{URL: p.First.URL, Cutoff: p.First.Cutoff}
			return p
		}},
		{Name: "another url unforced", Enters: []string{"a refused run"}, Build: func(p rebuildPlan) rebuildPlan {
			p.Force, p.Second.URL = false, 1-p.First.URL
			return p
		}},
	},
	Model: rebuildModel, Driver: rebuildDriver,
	Calibrations: []goracle.Calibration[rebuildPlan, rebuildSeen]{
		{Name: "a refusal that dropped the live fixes", Case: "another url with live fixes", Law: "rebuild", Corrupt: func(tr goracle.Trace[rebuildSeen]) goracle.Trace[rebuildSeen] {
			tr[0].Value.Live = false
			return tr
		}},
		{Name: "a torn marker read as finished", Case: "a torn marker", Law: "rebuild", Corrupt: func(tr goracle.Trace[rebuildSeen]) goracle.Trace[rebuildSeen] {
			tr[0].Value = rebuildSeen{Result: "up-to-date", Origin: "U0", Untouched: true}
			return tr
		}},
	},
}

func TestBenchSnapshotClone(t *testing.T)   { snapshotClone.Run(t) }
func TestBenchSnapshotRebuild(t *testing.T) { snapshotRebuild.Run(t) }

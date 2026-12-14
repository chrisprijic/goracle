// This oracle owns the seal of a snapshot: the digest the snapshot command
// records, the write bits it removes, and the refusal of a snapshot changed
// after its seal. It owns seal.go#digestSnapshot, seal.go#makeReadOnly and
// seal.go#assertSnapshotIntact, through snapshot.go#Snapshot.
//
//	Snapshot(repo, o)    // → snap.done.json lists a.txt as file:0:<sha256>, bin/run.sh as file:1:..., ln as link:a.txt
//	Snapshot(repo, o)    // → nothing outside node_modules keeps a write bit, node_modules as the setup left it
//	Verify(repo, o)      // → after a.txt changed: refusing to score, changed: a.txt
//	Prefix(o)            // → the same refusal, before anything runs
//
// The laws. For every finished snapshot, each file and symlink outside
// node_modules directories (a file named node_modules included) is in its
// digest with its path, its content or target, and its execute bit, so two
// snapshots have the same digest exactly when those agree (digest). For every
// finished snapshot, nothing outside node_modules directories, its root
// included, keeps a write bit after the seal (symlinks aside), and neither
// the seal, an up-to-date run, nor a forced rebuild changes the mode of a
// file in a node_modules directory (read-only). For every sealed snapshot
// changed after sealing, verify and prefix refuse it and name every changed,
// added and removed path, a removed snapshot is refused with every sealed
// path removed, and a snapshot with no marker or a marker without its digest
// is refused as not finished, naming the snapshot command (intact, and for
// verify alone, sealed).
//
// The drivers build a real upstream with git fast-import, run the real
// Snapshot from a clone of it, and edit the snapshot as an operator who
// made it writable again would. The model reads the plan: it computes each
// entry's sha256 itself.
//
// Limits: single edits of one fixed tree for the digest. The read-only
// setups write node_modules with a read-only and a writable file hard-linked
// from a store outside the snapshot, an empty directory, a nested
// node_modules, and a named pipe.
package bugsearch

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

// upFile is one entry of an upstream tree. Mode: 0 a file, 1 an executable, 2 a symlink to Text.
type upFile struct {
	Path, Text string
	Mode       int
}

// upstreamRepo makes a repo at dir with one commit per tree, each tree whole.
func upstreamRepo(dir string, trees ...[]upFile) ([]SHA, error) {
	if _, err := oracleGit("", "init", "--quiet", "-b", "main", dir); err != nil {
		return nil, err
	}
	var s strings.Builder
	for i, tree := range trees {
		msg := fmt.Sprintf("t%d", i)
		fmt.Fprintf(&s, "commit refs/heads/main\ncommitter o <o@invalid> %d +0000\ndata %d\n%s\ndeleteall\n", 1767225600+i, len(msg), msg)
		for _, f := range tree {
			fmt.Fprintf(&s, "M %s inline %s\ndata %d\n%s\n", []string{"100644", "100755", "120000"}[f.Mode], f.Path, len(f.Text), f.Text)
		}
		s.WriteString("\n")
	}
	cmd := exec.Command("git", "fast-import", "--quiet")
	cmd.Dir, cmd.Stdin = dir, strings.NewReader(s.String())
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("fast-import: %v: %s", err, out)
	}
	out, err := oracleGit(dir, "rev-list", "--reverse", "main")
	var shas []SHA
	for _, f := range strings.Fields(out) {
		shas = append(shas, SHA(f))
	}
	return shas, err
}

// snapRepo is a repo named alpha whose cache is cache.
func snapRepo(cache, url string, cutoff SHA, setup ...string) *Repo {
	at := filepath.Join(cache, "repos", "alpha")
	return &Repo{Manifest: Manifest{Name: "alpha", URL: url, Cutoff: cutoff, Setup: setup},
		Full: filepath.Join(at, "full"), Snap: filepath.Join(at, "snap"), Done: filepath.Join(at, "snap.done.json"),
		Key: filepath.Join(cache, "keys", "ANSWER-KEY.md"), KeyReproDir: filepath.Join(cache, "keys", "repro")}
}

func snapOpts(cache string, force bool) SnapshotOptions {
	return SnapshotOptions{Cache: cache, Force: force, Env: func(string) string { return "" }, Log: func(string) {}}
}

var sealBase = []upFile{
	{Path: "a.txt", Text: "alpha"}, {Path: "bin/run.sh", Text: "echo run", Mode: 1}, {Path: "ln", Text: "a.txt", Mode: 2},
	{Path: "long.txt", Text: strings.Repeat("x", 4000) + "y"}, {Path: "dir/node_modules", Text: "a file"},
	{Path: "node_modules/pkg/index.js", Text: "module"},
}

var sealEdits = []string{"none", "content", "exec bit", "retarget", "add", "remove", "node_modules only", "last byte", "file named node_modules", "file to link"}

func sealEdited(e int) []upFile {
	t := slices.Clone(sealBase)
	switch e {
	case 1:
		t[0].Text = "beta"
	case 2:
		t[1].Mode = 0
	case 3:
		t[2].Text = "long.txt"
	case 4:
		t = append(t, upFile{Path: "new.txt", Text: "new"})
	case 5:
		t = t[1:]
	case 6:
		t[5].Text = "module 2"
	case 7:
		t[3].Text = strings.Repeat("x", 4000) + "z"
	case 8:
		t[4].Text = "another file"
	case 9:
		t[0] = upFile{Path: "a.txt", Text: "alpha", Mode: 2}
	}
	return t
}

// sealEntries is the digest the plan owes: every entry outside a node_modules directory.
func sealEntries(t []upFile) map[string]string {
	out := map[string]string{}
	for _, f := range t {
		if slices.Contains(strings.Split(filepath.Dir(f.Path), "/"), "node_modules") {
			continue
		}
		if f.Mode == 2 {
			out[f.Path] = "link:" + f.Text
			continue
		}
		h := sha256.Sum256([]byte(f.Text))
		out[f.Path] = fmt.Sprintf("file:%d:%s", f.Mode, hex.EncodeToString(h[:]))
	}
	return out
}

type digestSeen struct {
	Base, Next map[string]string
	Equal      bool
}

func digestModel(e int) goracle.Trace[digestSeen] {
	b, n := sealEntries(sealBase), sealEntries(sealEdited(e))
	return goracle.Trace[digestSeen]{{Checkpoint: "digests", Value: digestSeen{Base: b, Next: n, Equal: fmt.Sprint(b) == fmt.Sprint(n)}}}
}

func digestDriver(e int, r *goracle.Recorder[digestSeen]) error {
	if e == 6 {
		r.Reach("an edit inside node_modules")
	} else if e > 0 {
		r.Reach("an edit outside node_modules")
	}
	dir, err := os.MkdirTemp("", "seal-digest-")
	if err != nil {
		return err
	}
	defer removeTree(dir)
	up := filepath.Join(dir, "up")
	shas, err := upstreamRepo(up, sealBase, sealEdited(e))
	if err != nil {
		return err
	}
	var done [2]*SnapDone
	for i, sha := range shas {
		cache := filepath.Join(dir, fmt.Sprintf("cache%d", i))
		repo := snapRepo(cache, up, sha)
		if _, err := Snapshot(repo, snapOpts(cache, false)); err != nil {
			return err
		}
		if done[i], err = readSnapDone(repo); err != nil || done[i] == nil {
			return fmt.Errorf("no marker after the snapshot: %v", err)
		}
	}
	r.Observe("digests", digestSeen{Base: done[0].Files, Next: done[1].Files, Equal: done[0].ContentHash == done[1].ContentHash})
	return nil
}

var sealDigest = goracle.Property[int, digestSeen]{
	ID: "bench-seal.digest",
	Law: goracle.Law{Name: "digest",
		Statement: "For every finished snapshot, each file and symlink outside node_modules directories (a file or symlink named node_modules included) is in its digest with its path, its content or target, and its execute bit, so two snapshots have the same digest exactly when those agree.",
		Authority: "seal.go header (hashed when setup finishes, node_modules neither hashed nor re-moded) and SnapDone.Files doc. docs/bug-search.md, Sealed snapshots. Upstream decision (Kyle Mathews, 2026-11-24): execute bits are part of the seal.",
		Limits:    "Single edits of one fixed tree, and a long file that differs only at its last byte. Directories and node_modules are not entries."},
	Owns:  []string{"seal.go#digestSnapshot", "seal.go#hashFiles", "snapshot.go#Snapshot"},
	Label: func(e int) string { return sealEdits[e] },
	Cases: func() []goracle.Case[int] {
		var cs []goracle.Case[int]
		for i, name := range sealEdits {
			enters := []string{"an edit outside node_modules"}
			if i == 0 {
				enters = nil
			} else if i == 6 {
				enters = []string{"an edit inside node_modules"}
			}
			cs = append(cs, goracle.Case[int]{Name: name, History: i, Enters: enters})
		}
		return cs
	}(),
	States: []string{"an edit outside node_modules", "an edit inside node_modules"},
	Model:  digestModel, Driver: digestDriver,
	Calibrations: []goracle.Calibration[int, digestSeen]{
		{Name: "the execute bit left out", Case: "exec bit", Law: "digest", Corrupt: func(tr goracle.Trace[digestSeen]) goracle.Trace[digestSeen] {
			tr[0].Value.Equal = true
			return tr
		}},
		{Name: "a file named node_modules skipped", Case: "file named node_modules", Law: "digest", Corrupt: func(tr goracle.Trace[digestSeen]) goracle.Trace[digestSeen] {
			delete(tr[0].Value.Next, "dir/node_modules")
			return tr
		}},
	},
}

// A read-only history: which kinds the setup adds, and the runs after the seal.
type roPlan struct {
	Store, Empty, Nested, Pipe bool
	Then                       int // 0 the seal only, 1 then an up-to-date run, 2 then a forced rebuild
}

type roSeen struct {
	Writable   []string // write bits outside node_modules
	NMReadOnly []string // files in node_modules without the owner's write bit
	Store      []string // the store's file modes
}

func roModel(p roPlan) goracle.Trace[roSeen] {
	s := roSeen{Writable: []string{}, NMReadOnly: []string{}, Store: []string{}}
	if p.Store {
		s.NMReadOnly, s.Store = []string{"node_modules/dep/ro.js"}, []string{"-r--r--r--", "-rw-r--r--"}
	}
	return goracle.Trace[roSeen]{{Checkpoint: "modes", Value: s}}
}

func roDriver(p roPlan, r *goracle.Recorder[roSeen]) error {
	r.Reach([]string{"sealed once", "an up-to-date run after the seal", "a forced rebuild after the seal"}[p.Then])
	if p.Store {
		r.Reach("node_modules files linked from a store")
	}
	dir, err := os.MkdirTemp("", "seal-ro-")
	if err != nil {
		return err
	}
	defer removeTree(dir)
	store := filepath.Join(dir, "store")
	if err := os.MkdirAll(store, 0o755); err != nil {
		return err
	}
	for name, mode := range map[string]os.FileMode{"ro.js": 0o444, "rw.js": 0o644} {
		if err := os.WriteFile(filepath.Join(store, name), []byte(name), mode); err != nil {
			return err
		}
	}
	setup := []string{"mkdir -p node_modules/dep && echo d > node_modules/dep/index.js"}
	if p.Store {
		setup = append(setup, fmt.Sprintf("ln %s/ro.js node_modules/dep/ro.js && ln %s/rw.js node_modules/dep/rw.js", store, store))
	}
	if p.Empty {
		setup = append(setup, "mkdir emptydir")
	}
	if p.Nested {
		setup = append(setup, "mkdir -p lib/node_modules/x && echo n > lib/node_modules/x/n.js")
	}
	if p.Pipe {
		setup = append(setup, "mkfifo pipe")
	}
	up := filepath.Join(dir, "up")
	shas, err := upstreamRepo(up, sealBase)
	if err != nil {
		return err
	}
	cache := filepath.Join(dir, "cache")
	repo := snapRepo(cache, up, shas[0], setup...)
	if _, err := Snapshot(repo, snapOpts(cache, false)); err != nil {
		return err
	}
	if p.Then > 0 {
		if _, err := Snapshot(repo, snapOpts(cache, p.Then == 2)); err != nil {
			return err
		}
	}
	s := roSeen{Writable: []string{}, NMReadOnly: []string{}, Store: []string{}}
	err = filepath.WalkDir(repo.Snap, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.Type()&fs.ModeSymlink != 0 {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(repo.Snap, path)
		// A file named node_modules is outside: only a directory of that name holds node_modules entries.
		parts := strings.Split(rel, string(filepath.Separator))
		if !d.IsDir() {
			parts = parts[:len(parts)-1]
		}
		inNM := slices.Contains(parts, "node_modules")
		switch {
		case !inNM && info.Mode()&0o222 != 0:
			s.Writable = append(s.Writable, rel)
		case inNM && !d.IsDir() && info.Mode()&0o200 == 0:
			s.NMReadOnly = append(s.NMReadOnly, filepath.ToSlash(rel))
		}
		return nil
	})
	if p.Store {
		for _, name := range []string{"ro.js", "rw.js"} {
			st, err := os.Stat(filepath.Join(store, name))
			if err != nil {
				return err
			}
			s.Store = append(s.Store, st.Mode().String())
		}
	}
	r.Observe("modes", s)
	return err
}

var roAll = roPlan{Store: true, Empty: true, Nested: true, Pipe: true}

var sealReadOnly = goracle.Property[roPlan, roSeen]{
	ID: "bench-seal.read-only",
	Law: goracle.Law{Name: "read-only",
		Statement: "For every finished snapshot, no file or directory in it outside node_modules directories, its root included, keeps a write bit after the seal (symlinks aside), the seal leaves node_modules directories and their files as the setup left them, and neither the seal, an up-to-date run, nor a forced rebuild changes the mode of a file in one, so a file an installer links from a store that other projects share keeps its mode.",
		Authority: "seal.go header and makeReadOnly doc (write bits removed outside node_modules, execute bits stay). Upstream decisions (Kyle Mathews, 2026-11-24 and 2026-12-02).",
		Limits:    "Setups that add node_modules files hard-linked from a store, an empty directory, a nested node_modules, and a named pipe, followed by nothing, an up-to-date run, or a forced rebuild."},
	Owns: []string{"seal.go#makeReadOnly", "seal.go#makeWritable", "snapshot.go#Snapshot"},
	Cases: []goracle.Case[roPlan]{
		{Name: "every kind", History: roAll, Enters: []string{"sealed once", "node_modules files linked from a store"}},
		{Name: "every kind, up to date", History: roPlan{Store: true, Empty: true, Nested: true, Pipe: true, Then: 1}, Enters: []string{"an up-to-date run after the seal", "node_modules files linked from a store"}},
		{Name: "every kind, forced", History: roPlan{Store: true, Empty: true, Nested: true, Pipe: true, Then: 2}, Enters: []string{"a forced rebuild after the seal", "node_modules files linked from a store"}},
		{Name: "plain", History: roPlan{}, Enters: []string{"sealed once"}},
	},
	Generate: func(t *goracle.Tape) roPlan {
		return roPlan{Store: t.Intn(2) == 0, Empty: t.Intn(2) == 0, Nested: t.Intn(2) == 0, Pipe: t.Intn(2) == 0, Then: t.Intn(3)}
	},
	Runs: 4, Seeds: []uint64{20261202},
	Measured: []string{"sealed once", "an up-to-date run after the seal", "a forced rebuild after the seal", "node_modules files linked from a store"},
	Model:    roModel, Driver: roDriver,
	Calibrations: []goracle.Calibration[roPlan, roSeen]{
		{Name: "the root left writable", Case: "every kind", Law: "read-only", Corrupt: func(tr goracle.Trace[roSeen]) goracle.Trace[roSeen] {
			tr[0].Value.Writable = []string{"."}
			return tr
		}},
		{Name: "a store file made read-only", Case: "every kind, forced", Law: "read-only", Corrupt: func(tr goracle.Trace[roSeen]) goracle.Trace[roSeen] {
			tr[0].Value.Store = []string{"-r--r--r--", "-r--r--r--"}
			return tr
		}},
	},
}

func TestBenchSealDigest(t *testing.T)   { sealDigest.Run(t) }
func TestBenchSealReadOnly(t *testing.T) { sealReadOnly.Run(t) }

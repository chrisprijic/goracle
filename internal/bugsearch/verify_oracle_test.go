// This oracle owns verify's verdicts: Verify in verify.go, which checks a
// benchmark repo's key under the scorer's conditions. Its promise is the row
// printed for each key class, OK exactly when the repro exits 1 on the
// snapshot and, for some fix, exits 1 on fix^ and 0 on fix, the reason on
// each unusable bug, the warning on each lookalike line, and the cap on
// repros running at once. It owns verify.go#Verify and verify.go#verifyReport.
//
//	Verify(repo, o) // → V1 OK: the snapshot exits 1, and a fix exits 1 on fix^ and 0 on fix
//	Verify(repo, o) // → V1 FAIL with its exits: the snapshot exits 0
//	Verify(repo, o) // → a root-only bug FAIL with its reason: only a root commit
//	Verify(repo, o) // → a WARN, not a failure, for an indented line that looks like a bug
//	Verify(repo, o) // → at most o.Parallel repros at once, rows in key order
//
// Why is a root-only bug a failure with a reason and not a bare row? Its only
// fix has no parent, so no repro can exit 1 on fix^. A reader sees a FAIL
// with no cause otherwise.
//
// The laws. For every bug, verify says OK exactly when its repro exits 1 on
// the snapshot and, for some fix, exits 1 on fix^ and 0 on fix, otherwise
// FAIL, with the exits that break the rule (verdict). For every key, each
// unusable bug (no fix sha found in the key line, only a root commit, or a
// missing repro) is a FAIL with its reason, verify builds no tree for a bug
// whose repro is missing, and each indented or bulleted line that looks like
// a bug gets a warning (unusable). For every verify run, at most Parallel
// repros run at once, and the results come back in key order (concurrency).
//
// A history is a key plan: up to five classes, each a fix with one or two
// fix commits, a root-only bug, a bug with no commit in the clone, or a fix
// whose repro file is missing, up to two lookalike lines, an optional byte
// order mark, and the lanes. The driver builds a real clone with git
// fast-import, seals a real snapshot, writes the key and repro files, and
// runs Verify with a tree source that names each tree by its revision and a
// runner that serves the plan's exits, counts repros in flight, and holds
// earlier classes longer so they finish last. The model reads the plan only.
//
// Limits: the key's own parse is the key oracles'. Real repro processes on
// real folders are bug-search.verify.wiring's.
package bugsearch

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

const (
	vFix = iota
	vRoot
	vNowhere
	vMissing
)

var vExits = []ExitStatus{{Code: 0}, {Code: 1}, {Code: 2}, {TimedOut: true}}

type vClass struct {
	Kind  int
	Snap  int
	Pairs [][2]int // per fix: its exits on fix^ and on fix, by index into vExits
}

type verifyPlan struct {
	Classes []vClass
	Looks   []int // 0 indented, 1 bulleted
	BOM     bool
	Procs   int
}

type verifyRun struct {
	Lines      []string
	Trees      []string
	Max, Procs int
}

const lookWarn = "\tWARN\tlooks like a bug line, but it is indented or bulleted, so it is not checked"

// lookLine is the i-th lookalike line of a kind.
func lookLine(i, kind int) string {
	return fmt.Sprintf([]string{"  V%d | an indented lookalike | x |", "- V%d | a bulleted lookalike | x |"}[kind], 7+i)
}

// fastCommits makes n empty commits on main in a new repo at dir, root first.
func fastCommits(dir string, n int) ([]SHA, error) {
	if _, err := oracleGit("", "init", "--quiet", "-b", "main", dir); err != nil {
		return nil, err
	}
	var s strings.Builder
	for i := range n {
		msg := fmt.Sprintf("c%d", i)
		fmt.Fprintf(&s, "commit refs/heads/main\ncommitter o <o@invalid> %d +0000\ndata %d\n%s\n\n", 1767225600+i, len(msg), msg)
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

// sealSnap writes files under snap and seals them as the setup does.
func sealSnap(repo *Repo, files map[string]string) error {
	for name, text := range files {
		p := filepath.Join(repo.Snap, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			return err
		}
	}
	digest, hash, err := digestSnapshot(repo.Snap)
	if err != nil {
		return err
	}
	return writeJSON(repo.Done, SnapDone{URL: repo.URL, Cutoff: repo.Cutoff, ContentHash: hash, Files: digest, Seal: "seal-1"})
}

// labelTrees names each tree by its revision and records every tree asked for.
type labelTrees struct {
	mu    sync.Mutex
	root  SHA
	label map[string]string
	shas  map[string]bool
	trees []string
}

func (l *labelTrees) Tree(_ *Repo, rev string) (string, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	base, parent := strings.CutSuffix(rev, "^")
	l.trees = append(l.trees, l.label[base]+map[bool]string{true: "^"}[parent])
	if parent && SHA(base) == l.root {
		return "", false, nil
	}
	return "tree:" + rev, true, nil
}

func (l *labelTrees) Has(_ *Repo, rev string) bool {
	base, parent := strings.CutSuffix(rev, "^")
	return l.shas[base] && !(parent && SHA(base) == l.root)
}

func runVerify(p verifyPlan) (verifyRun, error) {
	dir, err := os.MkdirTemp("", "verify-")
	if err != nil {
		return verifyRun{}, err
	}
	defer os.RemoveAll(dir)
	shas, err := fastCommits(filepath.Join(dir, "full"), 11)
	if err != nil {
		return verifyRun{}, err
	}
	repo := &Repo{Manifest: Manifest{Name: "alpha", Cutoff: shas[10]}, Full: filepath.Join(dir, "full"), Snap: filepath.Join(dir, "snap"),
		Done: filepath.Join(dir, "snap.done.json"), Key: filepath.Join(dir, "keys", "ANSWER-KEY.md"), KeyReproDir: filepath.Join(dir, "keys", "repro")}
	if err := os.MkdirAll(repo.KeyReproDir, 0o755); err != nil {
		return verifyRun{}, err
	}
	if err := sealSnap(repo, map[string]string{"a.txt": "a"}); err != nil {
		return verifyRun{}, err
	}
	trees := &labelTrees{root: shas[0], label: map[string]string{string(shas[0]): "R"}, shas: map[string]bool{}}
	for _, s := range shas {
		trees.shas[string(s)] = true
	}
	exits := map[string]ExitStatus{}
	var key strings.Builder
	if p.BOM {
		key.WriteString("\xef\xbb\xbf")
	}
	for i, l := range p.Looks {
		key.WriteString(lookLine(i, l) + "\n")
	}
	for i, c := range p.Classes {
		id := fmt.Sprintf("V%d", i+1)
		words := []string{"abcdef9"}
		switch c.Kind {
		case vRoot:
			words = []string{string(shas[0][:7])}
		case vFix, vMissing:
			words = nil
			for j, pair := range c.Pairs {
				sha := shas[1+2*i+j]
				trees.label[string(sha)] = fmt.Sprintf("%sf%d", id, j)
				words = append(words, string(sha[:7]))
				exits[id+" tree:"+string(sha)+"^"], exits[id+" tree:"+string(sha)] = vExits[pair[0]], vExits[pair[1]]
			}
		}
		exits[id+" "+repo.Snap] = vExits[c.Snap]
		fmt.Fprintf(&key, "%s | bug %d | x | %s | 2024\n", id, i+1, strings.Join(words, " "))
		if c.Kind != vMissing {
			if err := os.WriteFile(filepath.Join(repo.KeyReproDir, id+".mjs"), []byte("exit 0"), 0o644); err != nil {
				return verifyRun{}, err
			}
		}
	}
	if err := os.WriteFile(repo.Key, []byte(key.String()), 0o644); err != nil {
		return verifyRun{}, err
	}
	var mu sync.Mutex
	running, most := 0, 0
	run := func(_ *Repo, repro, root string) (ExitStatus, error) {
		id := strings.TrimSuffix(filepath.Base(repro), ".mjs")
		mu.Lock()
		running++
		most = max(most, running)
		mu.Unlock()
		var n int
		fmt.Sscanf(id, "V%d", &n)
		time.Sleep(time.Duration(6-n) * time.Millisecond)
		mu.Lock()
		running--
		mu.Unlock()
		st, ok := exits[id+" "+root]
		if !ok {
			return ExitStatus{}, fmt.Errorf("no exit planned for %s on %s", id, root)
		}
		return st, nil
	}
	rep, err := Verify(repo, VerifyOptions{Trees: trees, RunRepro: run, Parallel: p.Procs, Warn: func(string) {}})
	if err != nil {
		return verifyRun{}, err
	}
	out := verifyRun{Max: most, Procs: p.Procs, Trees: trees.trees}
	for _, l := range rep.Lines {
		out.Lines = append(out.Lines, strings.ReplaceAll(l, repo.KeyReproDir, "<repros>"))
	}
	slices.Sort(out.Trees)
	if out.Trees == nil {
		out.Trees = []string{}
	}
	return out, nil
}

// verifyRows is the rule, read from the plan: each class's row, the warnings, the total.
func verifyRows(p verifyPlan) (rows []string, ok, bad int) {
	for i, c := range p.Classes {
		id := fmt.Sprintf("V%d", i+1)
		switch {
		case c.Kind == vNowhere:
			rows, bad = append(rows, id+"\tFAIL\tno fix sha found in the key line"), bad+1
		case c.Kind == vRoot:
			rows, bad = append(rows, id+"\tFAIL\tonly a root commit"), bad+1
		case c.Kind == vMissing:
			rows, bad = append(rows, id+"\tFAIL\tmissing <repros>/"+id+".{go,mjs}"), bad+1
		default:
			show := func(e int, quote bool) string {
				if e == 3 && quote {
					return "'T'"
				}
				if e == 3 {
					return "T"
				}
				return fmt.Sprint(e)
			}
			var pairs []string
			pass := false
			for _, pr := range c.Pairs {
				pairs = append(pairs, fmt.Sprintf("(%s, %s)", show(pr[0], true), show(pr[1], true)))
				pass = pass || pr[0] == 1 && pr[1] == 0
			}
			verdict := "FAIL"
			if pass && c.Snap == 1 {
				verdict, ok = "OK", ok+1
			} else {
				bad++
			}
			rows = append(rows, fmt.Sprintf("%s\t%s\tsnap=%s pairs=[%s]", id, verdict, show(c.Snap, false), strings.Join(pairs, ", ")))
		}
	}
	for i, l := range p.Looks {
		rows = append(rows, strings.TrimSpace(lookLine(i, l))+lookWarn)
	}
	total := "FAIL"
	if bad == 0 {
		total = "OK"
	}
	return append(rows, fmt.Sprintf("%s %d ok, %d failing", total, ok, bad)), ok, bad
}

func genVerify(t *goracle.Tape) verifyPlan {
	p := verifyPlan{BOM: t.Intn(2) == 0, Procs: 1 + t.Intn(3)}
	n := 1 + t.Intn(5)
	for range n {
		c := vClass{Kind: []int{vFix, vFix, vFix, vRoot, vNowhere, vMissing}[t.Intn(6)], Snap: []int{1, 1, 0, 2, 3}[t.Intn(5)]}
		k := 1 + t.Intn(2)
		for range k {
			c.Pairs = append(c.Pairs, [2]int{[]int{1, 1, 0, 2, 3}[t.Intn(5)], []int{0, 0, 1, 2, 3}[t.Intn(5)]})
		}
		p.Classes = append(p.Classes, c)
	}
	m := t.Intn(3)
	for range m {
		p.Looks = append(p.Looks, t.Intn(2))
	}
	return p
}

func verifyReach(p verifyPlan, r interface{ Reach(string) }) {
	for _, c := range p.Classes {
		if c.Kind == vFix && c.Snap == 1 && len(c.Pairs) == 2 && !(c.Pairs[0][0] == 1 && c.Pairs[0][1] == 0) && c.Pairs[1][0] == 1 && c.Pairs[1][1] == 0 {
			r.Reach("a bug that passes on its second fix")
		}
		if c.Kind == vRoot || c.Kind == vNowhere || c.Kind == vMissing {
			r.Reach("an unusable bug")
		}
	}
	if p.BOM && len(p.Looks) > 0 {
		r.Reach("a lookalike right after the byte order mark")
	}
	if len(p.Classes) > p.Procs {
		r.Reach("more classes than lanes")
	}
}

var verifyWitness = verifyPlan{Procs: 2, BOM: true, Looks: []int{0, 1}, Classes: []vClass{
	{Kind: vFix, Snap: 1, Pairs: [][2]int{{0, 0}, {1, 0}}},
	{Kind: vFix, Snap: 0, Pairs: [][2]int{{1, 0}}},
	{Kind: vRoot, Snap: 1},
	{Kind: vMissing, Snap: 1, Pairs: [][2]int{{1, 0}}},
	{Kind: vFix, Snap: 3, Pairs: [][2]int{{3, 0}}},
}}

var verifyStates = []string{"a bug that passes on its second fix", "an unusable bug", "a lookalike right after the byte order mark", "more classes than lanes"}

var verifyConstructions = []goracle.Construction[verifyPlan]{{Name: "the witness's classes added", Enters: verifyStates, Build: func(p verifyPlan) verifyPlan {
	p.Classes = append(slices.Clone(verifyWitness.Classes[:4]), p.Classes[:min(1, len(p.Classes))]...)
	p.BOM, p.Looks, p.Procs = true, append([]int{1}, p.Looks[:min(1, len(p.Looks))]...), min(p.Procs, 2)
	return p
}}}

// verifyDriver observes a projection of a real Verify run, after reaching the plan's states.
func verifyDriver(law string, project func(verifyRun) []string) func(verifyPlan, *goracle.Recorder[[]string]) error {
	return func(p verifyPlan, r *goracle.Recorder[[]string]) error {
		verifyReach(p, r)
		got, err := runVerify(p)
		if err != nil {
			return err
		}
		r.Observe(law, project(got))
		return nil
	}
}

var verifyCases = []goracle.Case[verifyPlan]{{Name: "witness", History: verifyWitness, Enters: verifyStates}}

const verifyAuthority = "verify.go header (each bug's repro exits 1 on the snapshot, and for some listed fix 1 on fix^ and 0 on fix). docs/bug-search.md, verify. Upstream decision (Kyle Mathews, 2026-11-24)."

func verifyVerdictModel(p verifyPlan) goracle.Trace[[]string] {
	rows, _, _ := verifyRows(p)
	var out []string
	for i, row := range rows[:len(p.Classes)] {
		if p.Classes[i].Kind == vFix {
			out = append(out, row)
		}
	}
	return goracle.Trace[[]string]{{Checkpoint: "verdict", Value: append(out, rows[len(rows)-1])}}
}

func verifyVerdictProject(run verifyRun) []string {
	var out []string
	for _, l := range run.Lines {
		if strings.Contains(l, "\tsnap=") || !strings.Contains(l, "\t") {
			out = append(out, l)
		}
	}
	return out
}

var verifyVerdict = goracle.Property[verifyPlan, []string]{
	ID:       "bug-search.verify.verdict",
	Law:      goracle.Law{Name: "verdict", Statement: "For every bug, verify says OK exactly when its repro exits 1 on the snapshot and, for some fix, exits 1 on fix^ and 0 on fix, otherwise it says FAIL, with the exits that break the rule.", Authority: verifyAuthority, Limits: "Up to five classes with up to two fixes each. A repro's exit is taken as the runner gives it."},
	Owns:     []string{"verify.go#Verify", "verify.go#verifyReport"},
	Cases:    verifyCases,
	Generate: genVerify, Runs: 12, Seeds: []uint64{20261124},
	States: verifyStates, Constructed: verifyConstructions,
	Model:  verifyVerdictModel,
	Driver: verifyDriver("verdict", verifyVerdictProject),
	Calibrations: []goracle.Calibration[verifyPlan, []string]{{Name: "a broken verdict", Case: "witness", Law: "verdict", Corrupt: func(tr goracle.Trace[[]string]) goracle.Trace[[]string] {
		tr[0].Value = slices.Clone(tr[0].Value)
		tr[0].Value[0] = strings.Replace(tr[0].Value[0], "\tOK\t", "\tFAIL\t", 1)
		return tr
	}}},
}

func verifyUnusableModel(p verifyPlan) goracle.Trace[[]string] {
	rows, _, _ := verifyRows(p)
	var out []string
	var trees []string
	for i, row := range rows[:len(rows)-1] {
		if i >= len(p.Classes) || p.Classes[i].Kind != vFix {
			out = append(out, row)
		}
		if i < len(p.Classes) && p.Classes[i].Kind == vFix {
			for j := range p.Classes[i].Pairs {
				trees = append(trees, fmt.Sprintf("V%df%d", i+1, j), fmt.Sprintf("V%df%d^", i+1, j))
			}
		}
		if i < len(p.Classes) && p.Classes[i].Kind == vRoot {
			trees = append(trees, "R^")
		}
	}
	slices.Sort(trees)
	return goracle.Trace[[]string]{{Checkpoint: "unusable", Value: append(out, "trees: "+strings.Join(trees, " "))}}
}

func verifyUnusableProject(run verifyRun) []string {
	var out []string
	for _, l := range run.Lines {
		if strings.Contains(l, "\t") && !strings.Contains(l, "\tsnap=") {
			out = append(out, l)
		}
	}
	return append(out, "trees: "+strings.Join(run.Trees, " "))
}

var verifyUnusable = goracle.Property[verifyPlan, []string]{
	ID:       "bug-search.verify.unusable",
	Law:      goracle.Law{Name: "unusable", Statement: "For every key, each unusable bug (no fix sha found in the key line, only a root commit, or a missing repro) is a FAIL with its reason, verify builds no tree for a bug whose repro is missing, and each indented or bulleted line that looks like a bug gets a warning.", Authority: verifyAuthority, Limits: "The key's parse and its unusable reasons are key.go's. A lookalike is indented or bulleted and starts with a bug id and a bar. The trees observed are those Verify asks its tree source for."},
	Owns:     []string{"verify.go#Verify", "verify.go#verifyReport"},
	Cases:    verifyCases,
	Generate: genVerify, Runs: 12, Seeds: []uint64{20261124},
	States: verifyStates, Constructed: verifyConstructions,
	Model:  verifyUnusableModel,
	Driver: verifyDriver("unusable", verifyUnusableProject),
	Calibrations: []goracle.Calibration[verifyPlan, []string]{{Name: "a broken unusable", Case: "witness", Law: "unusable", Corrupt: func(tr goracle.Trace[[]string]) goracle.Trace[[]string] {
		v := slices.Clone(tr[0].Value)
		tr[0].Value = append(v[:len(v)-1], v[len(v)-1]+" V4f0 V4f0^")
		return tr
	}}},
}

func verifyConcurrencyModel(p verifyPlan) goracle.Trace[[]string] {
	var ids []string
	for i := range p.Classes {
		ids = append(ids, fmt.Sprintf("V%d", i+1))
	}
	for i, l := range p.Looks {
		ids = append(ids, strings.Fields(lookLine(i, l))[0])
	}
	return goracle.Trace[[]string]{{Checkpoint: "concurrency", Value: append(ids, "within the lanes")}}
}

func verifyConcurrencyProject(run verifyRun) []string {
	var ids []string
	for _, l := range run.Lines[:len(run.Lines)-1] {
		ids = append(ids, strings.Fields(l)[0])
	}
	if run.Max > run.Procs {
		return append(ids, fmt.Sprintf("%d at once", run.Max))
	}
	return append(ids, "within the lanes")
}

var verifyConcurrency = goracle.Property[verifyPlan, []string]{
	ID:       "bug-search.verify.concurrency",
	Law:      goracle.Law{Name: "concurrency", Statement: "For every verify run, at most Parallel repros run at once (BUG_SEARCH_REPRO_PROCS from the CLI), and the results come back in key order.", Authority: verifyAuthority, Limits: "At most is the law: a serial run meets it. Earlier classes are held longer, so they finish last."},
	Owns:     []string{"verify.go#Verify", "verify.go#verifyReport"},
	Cases:    verifyCases,
	Generate: genVerify, Runs: 12, Seeds: []uint64{20261124},
	States: verifyStates, Constructed: verifyConstructions,
	Model:  verifyConcurrencyModel,
	Driver: verifyDriver("concurrency", verifyConcurrencyProject),
	Calibrations: []goracle.Calibration[verifyPlan, []string]{{Name: "a broken concurrency", Case: "witness", Law: "concurrency", Corrupt: func(tr goracle.Trace[[]string]) goracle.Trace[[]string] {
		v := slices.Clone(tr[0].Value)
		v[0], v[1] = v[1], v[0]
		tr[0].Value = v
		return tr
	}}},
}

func TestVerifyVerdict(t *testing.T)     { verifyVerdict.Run(t) }
func TestVerifyUnusable(t *testing.T)    { verifyUnusable.Run(t) }
func TestVerifyConcurrency(t *testing.T) { verifyConcurrency.Run(t) }

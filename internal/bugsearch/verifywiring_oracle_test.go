// This oracle owns verify's wiring: Verify with NewReproRunner's real repro
// processes on real trees of a real snapshot. It owns verify.go#Verify and
// repro.go#NewReproRunner.
//
//	Verify(V1 exits snap 1, fix^ 1, fix 0)  // → V1	OK	snap=1 pairs=[(1, 0)]
//	Verify(V2 exits snap 2, fix^ 1, fix 0)  // → V2	FAIL	snap=2 pairs=[(1, 0)]
//
// The law. For every bug on real trees, verify's verdict is the one the rule
// of bug-search.verify.verdict (verifyRows) gives on the exits its real repro
// processes return (wiring).
//
// Each commit holds exits.json, the exit each bug's repro makes on its tree.
// The repros are node scripts that read it from the tree they are given and
// exit with it, printing BUG for 1 as a repro does.
//
// Limits: two bugs, each with one fix whose parent is not the snapshot's
// commit, and exits 0, 1 and 2 on the snapshot, on fix^ and on fix. Real
// node processes. The rule itself is judged by bug-search.verify.verdict.
package bugsearch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

// wiringH: per bug, its exits on the snapshot, on fix^ and on fix.
type wiringH [2][3]int

const wiringRepro = `import { readFileSync } from 'node:fs'
const id = process.argv[1].split('/').pop().replace('.mjs', '')
const code = JSON.parse(readFileSync(process.argv[2] + '/exits.json', 'utf8'))[id]
if (code === 1) console.log('BUG: shown')
if (code === 2) console.error('setup: the tree lacks what the repro needs')
process.exit(code)
`

func wiringModel(h wiringH) goracle.Trace[[]string] {
	p := verifyPlan{Procs: 2}
	for _, b := range h {
		p.Classes = append(p.Classes, vClass{Kind: vFix, Snap: b[0], Pairs: [][2]int{{b[1], b[2]}}})
	}
	rows, _, _ := verifyRows(p)
	return goracle.Trace[[]string]{{Checkpoint: "report", Value: rows}}
}

func wiringDriver(h wiringH, r *goracle.Recorder[[]string]) error {
	for _, b := range h {
		if b[0] == 1 && b[1] == 1 && b[2] == 0 {
			r.Reach("a bug its repro shows")
		} else {
			r.Reach("a bug its repro does not show")
		}
	}
	dir, err := os.MkdirTemp("", "wiring-")
	if err != nil {
		return err
	}
	defer removeTree(dir)
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return err
	}
	exits := func(v map[string]int) upFile {
		data, _ := json.Marshal(v)
		return upFile{Path: "exits.json", Text: string(data)}
	}
	// root, cutoff (the snapshot), V1's parent, V1's fix (V2's parent), V2's fix.
	commits := [][]upFile{
		{exits(map[string]int{"V1": 0, "V2": 0}), {Path: "a.txt", Text: "0"}},
		{exits(map[string]int{"V1": h[0][0], "V2": h[1][0]}), {Path: "a.txt", Text: "1"}},
		{exits(map[string]int{"V1": h[0][1], "V2": 0}), {Path: "a.txt", Text: "2"}},
		{exits(map[string]int{"V1": h[0][2], "V2": h[1][1]}), {Path: "a.txt", Text: "3"}},
		{exits(map[string]int{"V1": 0, "V2": h[1][2]}), {Path: "a.txt", Text: "4"}},
	}
	up, cache := filepath.Join(dir, "up"), filepath.Join(dir, "cache")
	shas, err := upstreamRepo(up, commits...)
	if err != nil {
		return err
	}
	repo := snapRepo(cache, up, shas[1])
	if _, err := Snapshot(repo, snapOpts(cache, false)); err != nil {
		return err
	}
	files := map[string]string{
		repo.Key: "# key\n\nV1 | one | x | " + string(shas[3]) + " |\nV2 | two | x | " + string(shas[4]) + " |\n",
		filepath.Join(repo.KeyReproDir, "V1.mjs"): wiringRepro, filepath.Join(repo.KeyReproDir, "V2.mjs"): wiringRepro,
	}
	for p, text := range files {
		if err := errorsJoin(os.MkdirAll(filepath.Dir(p), 0o755), os.WriteFile(p, []byte(text), 0o644)); err != nil {
			return err
		}
	}
	runner, err := NewReproRunner(30*time.Second, "node", filepath.Join(cache, "tmp", "repro"))
	if err != nil {
		return err
	}
	rep, err := Verify(repo, VerifyOptions{Trees: &TreeCache{Root: filepath.Join(cache, "trees"), Env: func(string) string { return "" }, Log: func(string) {}},
		RunRepro: runner, Parallel: 2, Warn: func(string) {}})
	if err != nil {
		return err
	}
	r.Observe("report", rep.Lines)
	return nil
}

var verifyWiring = goracle.Property[wiringH, []string]{
	ID: "bug-search.verify.wiring",
	Law: goracle.Law{Name: "wiring",
		Statement: "For every bug on real trees, verify's verdict is the one the rule of bug-search.verify.verdict gives on the exits its real repro processes return.",
		Authority: "verify.go Verify and repro.go NewReproRunner (node runs an .mjs repro on the tree it is given). docs/bug-search.md, verify.",
		Limits:    "Two bugs with one fix each, exits 0, 1 and 2, real node processes on real trees. The rule is judged by bug-search.verify.verdict."},
	Owns: []string{"verify.go#Verify", "repro.go#NewReproRunner"},
	Cases: []goracle.Case[wiringH]{
		{Name: "one shown, one not", History: wiringH{{1, 1, 0}, {2, 1, 0}}, Enters: []string{"a bug its repro shows", "a bug its repro does not show"}},
	},
	Generate: func(t *goracle.Tape) wiringH {
		var h wiringH
		for i := range h {
			for j := range h[i] {
				h[i][j] = t.Intn(3)
			}
		}
		return h
	},
	Runs: 4, Seeds: []uint64{20261201},
	Measured: []string{"a bug its repro shows", "a bug its repro does not show"},
	Model:    wiringModel, Driver: wiringDriver,
	Calibrations: []goracle.Calibration[wiringH, []string]{{Name: "a setup exit on the snapshot counts as shown", Case: "one shown, one not", Law: "wiring", Corrupt: func(tr goracle.Trace[[]string]) goracle.Trace[[]string] {
		rows, _, _ := verifyRows(verifyPlan{Classes: []vClass{{Kind: vFix, Snap: 1, Pairs: [][2]int{{1, 0}}}, {Kind: vFix, Snap: 1, Pairs: [][2]int{{1, 0}}}}})
		tr[0].Value = rows
		return tr
	}}},
}

func TestVerifyWiring(t *testing.T) { verifyWiring.Run(t) }

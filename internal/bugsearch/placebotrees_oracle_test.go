// This oracle owns which fix^^ trees a placebo prefix run builds. It owns
// prefix.go#PrefixOptions.run and plan.go#placebo.
//
//	Prefix(--placebo, B1 fix c3, B2 fix c4) // → c3^^ built, c4^^ not (c4^ is B1's fix)
//
// The law. For every placebo plan, prefix builds the fix^^ tree of exactly
// the pairs that are not confounded (fix^ is no key fix, and fix^ is no root
// commit), and gives the placebo rule each fix's parent and, for those pairs,
// that tree (placebo-trees).
//
// The driver runs Prefix with Placebo on a real snapshot of a six-commit
// history, through a tree source that records each fix^^ tree the real tree
// cache serves. go is a stand-in for go test that reports a passing test.
//
// Limits: up to three bugs whose fixes are commits 1 to 5, commit 0 the root
// and commit 1 the cutoff. What the placebo rule does with the trees is
// bug-search.prefix.placebo's.
package bugsearch

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

// recordingTrees serves the real tree cache's trees and records each fix^^ tree it serves.
type recordingTrees struct {
	*TreeCache
	shas  []SHA
	built []string
}

func (t *recordingTrees) Tree(repo *Repo, rev string) (string, bool, error) {
	dir, ok, err := t.TreeCache.Tree(repo, rev)
	if base, cut := strings.CutSuffix(rev, "^^"); cut && ok {
		t.built = append(t.built, fmt.Sprintf("c%d^^", slices.Index(t.shas, SHA(base))))
	}
	return dir, ok, err
}

func placeboTreesModel(fixes []int) goracle.Trace[[]string] {
	built := []string{}
	for _, f := range fixes {
		name := fmt.Sprintf("c%d^^", f)
		if !slices.Contains(fixes, f-1) && f-1 > 0 && !slices.Contains(built, name) {
			built = append(built, name)
		}
	}
	slices.Sort(built)
	return goracle.Trace[[]string]{{Checkpoint: "fix^^ trees", Value: built}}
}

func placeboTreesDriver(fixes []int, r *goracle.Recorder[[]string]) error {
	for _, f := range fixes {
		switch {
		case slices.Contains(fixes, f-1):
			r.Reach("a fix whose parent is a key fix")
		case f == 1:
			r.Reach("a fix whose parent is the root")
		default:
			r.Reach("a pair not confounded")
		}
	}
	dir, err := os.MkdirTemp("", "placebo-trees-")
	if err != nil {
		return err
	}
	defer removeTree(dir)
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return err
	}
	var commits [][]upFile
	for i := range 6 {
		commits = append(commits, []upFile{{Path: "go.mod", Text: "module example.com/lib\n\ngo 1.23\n"}, {Path: "a.txt", Text: fmt.Sprint(i)}})
	}
	up, cache, oracle := filepath.Join(dir, "up"), filepath.Join(dir, "cache"), filepath.Join(dir, "oracle")
	shas, err := upstreamRepo(up, commits...)
	if err != nil {
		return err
	}
	repo := snapRepo(cache, up, shas[1])
	if _, err := Snapshot(repo, snapOpts(cache, false)); err != nil {
		return err
	}
	key := "# key\n\n"
	for i, f := range fixes {
		key += fmt.Sprintf("B%d | bug %d | x | %s |\n", i+1, i+1, shas[f])
	}
	for p, text := range map[string]string{repo.Key: key, filepath.Join(oracle, "q", "q_oracle_test.go"): "package q\n"} {
		if err := errorsJoin(os.MkdirAll(filepath.Dir(p), 0o755), os.WriteFile(p, []byte(text), 0o644)); err != nil {
			return err
		}
	}
	_, restore, err := fakeGo(dir, `echo '{"Action":"pass","Package":"m/q","Test":"TestQ"}'; echo '{"Action":"pass","Package":"m/q"}'`)
	if err != nil {
		return err
	}
	defer restore()
	framework, err := FrameworkDir(func(string) string { return "" })
	if err != nil {
		return err
	}
	trees := &recordingTrees{TreeCache: &TreeCache{Root: filepath.Join(cache, "trees"), Env: func(string) string { return "" }, Log: func(string) {}}, shas: shas}
	if _, err := Prefix(PrefixOptions{Repo: repo, OracleRoot: oracle, OracleFiles: []string{"q/q_oracle_test.go"}, StagedFiles: []string{"q/q_oracle_test.go"},
		Trees: trees, Placebo: true, Seed: 1, TestLimit: 10 * time.Second, CacheRoot: filepath.Join(cache, "prefix"), Framework: framework, Warn: func(string) {}}); err != nil {
		return err
	}
	slices.Sort(trees.built)
	r.Observe("fix^^ trees", slices.Compact(append([]string{}, trees.built...)))
	return nil
}

var prefixPlaceboTrees = goracle.Property[[]int, []string]{
	ID: "bug-search.prefix.placebo-trees",
	Law: goracle.Law{Name: "placebo-trees",
		Statement: "For every placebo plan, prefix builds the fix^^ tree of exactly the pairs that are not confounded, and gives the placebo rule each fix's parent and, for those pairs, that tree.",
		Authority: "prefix.go run (fix^^ asked for only when fix^ is no key fix) and plan.go placebo. docs/bug-search.md, prefix --placebo.",
		Limits:    "Up to three bugs on a six-commit history, a real tree cache. go is a stand-in for go test."},
	Owns: []string{"prefix.go#PrefixOptions.run", "plan.go#placebo"},
	Cases: []goracle.Case[[]int]{
		{Name: "one clean, one confounded, one at the root", History: []int{3, 4, 1}, Enters: []string{"a pair not confounded", "a fix whose parent is a key fix", "a fix whose parent is the root"}},
	},
	Generate: func(t *goracle.Tape) []int {
		out := make([]int, 1+t.Intn(3))
		for i := range out {
			out[i] = 1 + t.Intn(5)
		}
		return out
	},
	Runs: 3, Seeds: []uint64{20261201},
	Measured: []string{"a pair not confounded", "a fix whose parent is a key fix", "a fix whose parent is the root"},
	Model:    placeboTreesModel, Driver: placeboTreesDriver,
	Calibrations: []goracle.Calibration[[]int, []string]{{Name: "a confounded pair's fix^^ built", Case: "one clean, one confounded, one at the root", Law: "placebo-trees", Corrupt: func(tr goracle.Trace[[]string]) goracle.Trace[[]string] {
		tr[0].Value = append(slices.Clone(tr[0].Value), "c4^^")
		return tr
	}}},
}

func TestPrefixPlaceboTrees(t *testing.T) { prefixPlaceboTrees.Run(t) }

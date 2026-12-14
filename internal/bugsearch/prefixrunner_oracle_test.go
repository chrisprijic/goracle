// This oracle owns the oracle runner end to end: OracleRun.Run with the real
// go test and the goracle framework, on real trees. It owns
// gotest.go#OracleRun.Run, gotest.go#OracleRun.runJob and
// gotest.go#OracleRun.workspace.
//
//	Run(explore buggy, explore fixed)    // → admission and cap failures on buggy, none on fixed
//	Run(replay each on buggy and fixed)  // → fail on buggy, pass on fixed, each selecting its own test
//	Run(an oracle file that does not build) // → couldn't run: load failed, with the compiler's words
//
// The law. For every bench run, Run runs each job on its own version with
// its own selection only (whatever ORACLE_ variables the runner inherits)
// and with every file of the oracle folder beside its oracle files (so a
// helper an oracle file uses loads), and leaves no scratch folder and no
// test process behind: a failure found on the buggy version carries its
// law, shrunk history and values, and replays as a failure there and as a
// pass on the correct version (by its replay token, for a campaign and for a
// fixed case, whatever its name holds), an oracle file that does not build
// and an error outside any test make the job couldn't-run with that reason,
// a test that runs past the test limit makes it couldn't-run by the time
// limit, and no tree changes, and nothing is written in the folder it runs
// from (runner).
//
// Limits: one scenario on the quota library of the bench fixture. The stall
// margin (60 s) is not exercised, and go test always reports a package's
// end, so a run that ends without a report is the cache law's stand-in.
package bugsearch

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/internal/evidence"
)

const runnerOracle = `package quota

import (
	"testing"

	"github.com/chrisprijic/goracle"
)

var allowed = goracle.Property[int, bool]{
	ID:       "allowed",
	Law:      goracle.Law{Name: "admission", Statement: "Only positive counts are allowed."},
	Generate: func(t *goracle.Tape) int { return t.Intn(41) - 20 },
	Runs:     40,
	Owns:     []string{"quota.go#Allowed"},
	Model:    func(n int) goracle.Trace[bool] { return goracle.Trace[bool]{{Checkpoint: "allowed", Value: positive(n)}} },
	Driver:   func(n int, r *goracle.Recorder[bool]) error { r.Observe("allowed", Allowed(n)); return nil },
}

var clamp = goracle.Property[int, int]{
	ID:     "clamp [cap] (a.b)",
	Law:    goracle.Law{Name: "cap", Statement: "Clamp never exceeds ten."},
	Cases:  []goracle.Case[int]{{Name: "eleven + one", History: 11}, {Name: "three", History: 3}},
	Owns:   []string{"quota.go#Clamp"},
	Model:  func(n int) goracle.Trace[int] { return goracle.Trace[int]{{Checkpoint: "clamped", Value: min(n, 10)}} },
	Driver: func(n int, r *goracle.Recorder[int]) error { r.Observe("clamped", Clamp(n)); return nil },
}

func TestQuota(t *testing.T) {
	allowed.Run(t)
	clamp.Run(t)
}
`

var runnerOracles = map[string]map[string]string{
	"good":    {"quota/quota_oracle_test.go": runnerOracle, "quota/helpers_test.go": "package quota\n\nfunc positive(n int) bool { return n > 0 }\n", "NOTES.md": "not Go\n"},
	"broken":  {"quota/quota_oracle_test.go": "package quota\n\nimport \"testing\"\n\nfunc TestQuota(t *testing.T) { Nope() }\n"},
	"outside": {"quota/quota_oracle_test.go": "package quota\n\nimport \"testing\"\n\nfunc TestMain(m *testing.M) { m.Run(); panic(\"outside any test\") }\n\nfunc TestOK(t *testing.T) {}\n"},
	"hang": {"quota/quota_oracle_test.go": `package quota

import (
    "os"
    "strconv"
    "testing"
    "time"
)

func TestHang(t *testing.T) {
    if err := os.WriteFile(os.Getenv("HANG_PID_FILE"), []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
        t.Fatal(err)
    }
    time.Sleep(30 * time.Second)
}
`},
}

type runnerWorld struct {
	dir, framework, scratch string
	trees                   map[string]string
}

func (w runnerWorld) run(oracle string, limit time.Duration, jobs []OracleJob) (map[string]RunRecord, error) {
	root := filepath.Join(w.dir, "oracle-"+oracle)
	var files, staged []string
	for name, text := range runnerOracles[oracle] {
		if err := errorsJoin(os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o755), os.WriteFile(filepath.Join(root, name), []byte(text), 0o644)); err != nil {
			return nil, err
		}
		staged = append(staged, name)
		if isOracleFile(name) {
			files = append(files, name)
		}
	}
	return OracleRun{OracleRoot: root, OracleFiles: files, StagedFiles: staged, Framework: w.framework, TestLimit: limit, ScratchDir: w.scratch}.Run(jobs)
}

// digest: every path and content under dir, links as their targets.
func digest(dir string) string {
	var b strings.Builder
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err == nil {
			data, _ := os.ReadFile(p)
			to, _ := os.Readlink(p)
			fmt.Fprintf(&b, "%s %v %s %x\n", p, info.Mode(), to, data)
		}
		return nil
	})
	return b.String()
}

func runnerFailure(f Failure) string {
	n, err := strconv.Atoi(f.History)
	ok := err == nil && map[string]bool{"admission": n == 0, "cap": n > 10}[f.Law]
	vals := strings.Contains(f.Difference, "got") && strings.Contains(f.Difference, "want")
	return fmt.Sprintf("%s %s: a shrunk counterexample %v, values %v, token %v", f.Property, f.Law, ok, vals, f.Replay.Env["ORACLE_REPLAY"] != "")
}

func runnerDriver(_ int, r *goracle.Recorder[[]string]) error {
	dir, err := os.MkdirTemp("", "runner-")
	if err != nil {
		return err
	}
	defer removeTree(dir)
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return err
	}
	framework, err := FrameworkDir(func(string) string { return "" })
	if err != nil {
		return err
	}
	w := runnerWorld{dir: dir, framework: framework, scratch: filepath.Join(dir, "scratch"), trees: map[string]string{}}
	for name, src := range map[string]string{"buggy": quotaSource(false, false, false), "fixed": quotaSource(true, true, false)} {
		w.trees[name] = filepath.Join(dir, "trees", name)
		for f, text := range map[string]string{"go.mod": fixtureGoMod, "quota/quota.go": src} {
			if err := errorsJoin(os.MkdirAll(filepath.Dir(filepath.Join(w.trees[name], f)), 0o755), os.WriteFile(filepath.Join(w.trees[name], f), []byte(text), 0o644)); err != nil {
				return err
			}
		}
	}
	before, cwd := digest(filepath.Join(dir, "trees")), ""
	if wd, err := os.Getwd(); err == nil {
		cwd = digest(wd)
	}
	for _, kv := range [][2]string{{"ORACLE_SEED", "999"}, {"ORACLE_REPLAY", "not-a-token"}} {
		old, had := os.LookupEnv(kv[0])
		os.Setenv(kv[0], kv[1])
		defer func() {
			if had {
				os.Setenv(kv[0], old)
			} else {
				os.Unsetenv(kv[0])
			}
		}()
	}
	var seen []string
	explored, err := w.run("good", 60*time.Second, []OracleJob{{ID: "buggy", Tree: w.trees["buggy"], Env: exploreEnv(7)}, {ID: "fixed", Tree: w.trees["fixed"], Env: exploreEnv(7)}})
	if err != nil {
		return err
	}
	buggy := exploration(explored["buggy"])
	seen = append(seen, fmt.Sprintf("fixed explored: %d failures, couldn't run %q", len(exploration(explored["fixed"]).Failures), exploration(explored["fixed"]).CouldNotRun))
	seen = append(seen, "buggy couldn't run "+strconv.Quote(buggy.CouldNotRun))
	var replays []OracleJob
	for i, f := range buggy.Failures {
		seen = append(seen, runnerFailure(f))
		for _, v := range []string{"buggy", "fixed"} {
			replays = append(replays, OracleJob{ID: fmt.Sprintf("%d %s", i, v), Tree: w.trees[v], Env: f.Replay.Env, Package: f.Replay.Package, Test: patternOf(f)})
		}
	}
	replayed, err := w.run("good", 60*time.Second, replays)
	if err != nil {
		return err
	}
	for i, f := range buggy.Failures {
		for _, v := range []string{"buggy", "fixed"} {
			rec := replayed[fmt.Sprintf("%d %s", i, v)]
			var others []string
			for _, t := range rec.Tests {
				if t.Name != f.Replay.Test && !strings.HasPrefix(f.Replay.Test, t.Name+"/") && !strings.HasPrefix(t.Name, f.Replay.Test+"/") {
					others = append(others, t.Name)
				}
			}
			seen = append(seen, fmt.Sprintf("%s on %s: %+v, other tests %v", f.Law, v, replayResult(rec, f), others))
		}
	}
	pidFile := filepath.Join(dir, "hang.pid")
	for _, c := range []struct {
		oracle, tree string
		limit        time.Duration
	}{{"broken", "buggy", 60 * time.Second}, {"outside", "fixed", 60 * time.Second}, {"hang", "fixed", time.Second}} {
		env := exploreEnv(7)
		if c.oracle == "hang" {
			env["HANG_PID_FILE"] = pidFile
		}
		recs, err := w.run(c.oracle, c.limit, []OracleJob{{ID: c.oracle, Tree: w.trees[c.tree], Env: env}})
		if err != nil {
			return err
		}
		why := couldNotRun(recs[c.oracle])
		words := map[string][]string{"broken": {"load failed", "undefined: Nope"}, "outside": {"unhandled", "outside any test"}, "hang": {"time limit"}}[c.oracle]
		seen = append(seen, fmt.Sprintf("%s couldn't run with its reason: %v", c.oracle, why != "" && !slices.ContainsFunc(words, func(s string) bool { return !strings.Contains(why, s) })))
	}
	left, err := os.ReadDir(w.scratch)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if _, err := os.Stat(pidFile); err != nil {
		return err
	}
	seen = append(seen, fmt.Sprintf("scratch left %d, timed-out test exited %t", len(left), procGone(pidFile)))
	after := ""
	if wd, err := os.Getwd(); err == nil {
		after = digest(wd)
	}
	seen = append(seen, fmt.Sprintf("trees unchanged %v, working folder unchanged %v", digest(filepath.Join(dir, "trees")) == before, after == cwd))
	r.Observe("runner", seen)
	return nil
}

// patternOf: the replay's -run selection, as prefix.go's run builds it.
func patternOf(f Failure) string { return evidence.Pattern(f.Replay.Test) }

func runnerModel(int) goracle.Trace[[]string] {
	return goracle.Trace[[]string]{{Checkpoint: "runner", Value: []string{
		`fixed explored: 0 failures, couldn't run ""`,
		`buggy couldn't run ""`,
		"allowed admission: a shrunk counterexample true, values true, token true",
		"clamp [cap] (a.b) cap: a shrunk counterexample true, values true, token true",
		"admission on buggy: {Failed:true CouldNotRun:}, other tests []",
		"admission on fixed: {Failed:false CouldNotRun:}, other tests []",
		"cap on buggy: {Failed:true CouldNotRun:}, other tests []",
		"cap on fixed: {Failed:false CouldNotRun:}, other tests []",
		"broken couldn't run with its reason: true",
		"outside couldn't run with its reason: true",
		"hang couldn't run with its reason: true",
		"scratch left 0, timed-out test exited true",
		"trees unchanged true, working folder unchanged true",
	}}}
}

var prefixRunner = goracle.Property[int, []string]{
	ID: "bug-search.prefix.runner",
	Law: goracle.Law{Name: "runner",
		Statement: "For every bench run, Run runs each job on its own version with its own selection only (whatever ORACLE_ variables the runner inherits) and with every file of the oracle folder beside its oracle files, and leaves no scratch folder and no test process behind: a failure found on the buggy version carries its law, shrunk history and values, and replays as a failure there and as a pass on the correct version, an oracle file that does not build and an error outside any test make the job couldn't-run with that reason, a test past the test limit makes it couldn't-run by the time limit, and no tree changes, and nothing is written in the folder it runs from.",
		Authority: "gotest.go OracleRun (a scratch module mirroring the tree, the framework through go.work, ORACLE_ variables dropped, the batch folder removed). docs/bug-search.md, prefix. Upstream decisions (Kyle Mathews, 2026-11-23 and 2026-11-30).",
		Limits:    "One scenario on the bench fixture's quota library, run twice by the determinism check. The stall margin is not exercised."},
	Owns:   []string{"gotest.go#OracleRun.Run", "gotest.go#OracleRun.runJob", "gotest.go#OracleRun.workspace"},
	Cases:  []goracle.Case[int]{{Name: "quota, buggy and fixed", History: 0, Enters: []string{"one scenario"}}},
	States: []string{"one scenario"},
	Model:  runnerModel,
	Driver: func(h int, r *goracle.Recorder[[]string]) error { r.Reach("one scenario"); return runnerDriver(h, r) },
	Calibrations: []goracle.Calibration[int, []string]{{Name: "a replay passes on the buggy version", Case: "quota, buggy and fixed", Law: "runner", Corrupt: func(tr goracle.Trace[[]string]) goracle.Trace[[]string] {
		tr[0].Value = slices.Clone(tr[0].Value)
		tr[0].Value[4] = "admission on buggy: {Failed:false CouldNotRun:}, other tests []"
		return tr
	}}},
}

func TestPrefixRunner(t *testing.T) { prefixRunner.Run(t) }

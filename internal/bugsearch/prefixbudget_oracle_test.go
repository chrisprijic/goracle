// This oracle owns the budget and selection of the go test runs a prefix
// command makes: the exploration's seed and run multiplier, and each replay's
// selection. It owns prefix.go#PrefixOptions.run, oracle.go#exploreEnv and
// gotest.go#OracleRun.runPackage.
//
//	Prefix(seed 42) // → go test ./q with ORACLE_SEED=42 ORACLE_RUNS_MULTIPLIER=50
//	                //   then go test -run ^TestQ$/^a\.b$ ./q with ORACLE_REPLAY=<token>, on the snapshot and on the fix
//
// The law. For every exploration seed, the exploration runs with that seed
// and run multiplier 50, and for every failure, its replay selects that
// failure's test by its own pattern, with its replay token (which carries
// its seed, path, property and unit), and no ORACLE_ variable the prefix
// command inherits reaches a run (budget).
//
// The driver runs Prefix on a real snapshot and real trees, with go a
// stand-in for go test only that logs each call and reports a violation of
// TestQ/<name>, and passes every other go command to the real go. A pattern
// selects a test alone when, element by element as go test matches -run, it
// matches the test's name and none of its near names.
//
// Limits: one bug with one fix, so one exploration and two replays. Test names
// from five with regexp metacharacters. Inherited ORACLE_SEED and ORACLE_UNIT.
package bugsearch

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

var budgetNames = []string{"p", "a.b", "x+y(z)", "[q]", "s|t"}
var budgetSeeds = []uint64{0, 1, 42, 1<<63 + 5, ^uint64(0)}

type budgetH struct {
	Seed, Name int
	Token      bool
}

func budgetModel(h budgetH) goracle.Trace[[]string] {
	calls := []string{fmt.Sprintf("explore ORACLE_RUNS_MULTIPLIER=50,ORACLE_SEED=%d", budgetSeeds[h.Seed])}
	if h.Token {
		r := "replay TestQ/" + budgetNames[h.Name] + " alone ORACLE_REPLAY=tok-" + fmt.Sprint(h.Name)
		calls = append(calls, r, r)
	}
	return goracle.Trace[[]string]{{Checkpoint: "go test calls", Value: calls}}
}

// selectsAlone: pattern selects name and none of its near names, as go test matches -run.
func selectsAlone(pattern, name string) bool {
	pats, elems := strings.Split(pattern, "/"), strings.Split(name, "/")
	if len(pats) != len(elems) {
		return false
	}
	for i, p := range pats {
		re, err := regexp.Compile(p)
		if err != nil || !re.MatchString(elems[i]) {
			return false
		}
		near := []string{elems[i] + "x", "x" + elems[i], strings.Map(func(r rune) rune {
			if strings.ContainsRune(`.+()[]|`, r) {
				return 'X'
			}
			return r
		}, elems[i])}
		for _, n := range near {
			if n != elems[i] && re.MatchString(n) {
				return false
			}
		}
	}
	return true
}

func budgetDriver(h budgetH, r *goracle.Recorder[[]string]) error {
	if h.Token {
		r.Reach("a failure with a replay token")
	} else {
		r.Reach("a failure without a replay token")
	}
	dir, err := os.MkdirTemp("", "budget-")
	if err != nil {
		return err
	}
	defer removeTree(dir)
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return err
	}
	up, cache, oracle := filepath.Join(dir, "up"), filepath.Join(dir, "cache"), filepath.Join(dir, "oracle")
	lib := []upFile{{Path: "go.mod", Text: "module example.com/lib\n\ngo 1.23\n"}, {Path: "q/q.go", Text: "package q\n\nfunc Q() int { return 1 }\n"}}
	fixed := slices.Clone(lib)
	fixed[1].Text = "package q\n\nfunc Q() int { return 2 }\n"
	shas, err := upstreamRepo(up, lib, append(slices.Clone(lib), upFile{Path: "README.md", Text: "# q\n"}), append(fixed, upFile{Path: "README.md", Text: "# q\n"}))
	if err != nil {
		return err
	}
	repo := snapRepo(cache, up, shas[1])
	if _, err := Snapshot(repo, snapOpts(cache, false)); err != nil {
		return err
	}
	name := "TestQ/" + budgetNames[h.Name]
	rec := fmt.Sprintf(`{"Test":%q,"Property":"p","Kind":"violation","Law":"l","History":"7","Detail":"got 1, want 2"`, name)
	if h.Token {
		rec += fmt.Sprintf(`,"Token":"tok-%d"`, h.Name)
	}
	stream := fmt.Sprintf(`{"Action":"run","Package":"m/q","Test":"TestQ"}
{"Action":"run","Package":"m/q","Test":%q}
{"Action":"fail","Package":"m/q","Test":%q}
{"Action":"fail","Package":"m/q","Test":"TestQ"}
{"Action":"fail","Package":"m/q"}
`, name, name)
	files := map[string]string{repo.Key: "# key\n\nB1 | Q is one | Q() | " + string(shas[2]) + " | family: x\n",
		filepath.Join(oracle, "q", "q_oracle_test.go"): "package q\n", filepath.Join(dir, "stream"): stream, filepath.Join(dir, "record.json"): rec + "}\n"}
	for p, text := range files {
		if err := errorsJoin(os.MkdirAll(filepath.Dir(p), 0o755), os.WriteFile(p, []byte(text), 0o644)); err != nil {
			return err
		}
	}
	log, restore, err := fakeGo(dir, fmt.Sprintf("cat %q; cp %q \"$ORACLE_EVIDENCE_DIR/record-1.json\"; exit 1", filepath.Join(dir, "stream"), filepath.Join(dir, "record.json")))
	if err != nil {
		return err
	}
	defer restore()
	for _, kv := range [][2]string{{"ORACLE_SEED", "999"}, {"ORACLE_UNIT", "inherited"}} {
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
	framework, err := FrameworkDir(func(string) string { return "" })
	if err != nil {
		return err
	}
	if _, err := Prefix(PrefixOptions{Repo: repo, OracleRoot: oracle, OracleFiles: []string{"q/q_oracle_test.go"}, StagedFiles: []string{"q/q_oracle_test.go"},
		Trees: &TreeCache{Root: filepath.Join(cache, "trees"), Env: func(string) string { return "" }, Log: func(string) {}},
		Seed:  budgetSeeds[h.Seed], TestLimit: 10 * time.Second, CacheRoot: filepath.Join(cache, "prefix"), Framework: framework, Warn: func(string) {}}); err != nil {
		return err
	}
	data, err := os.ReadFile(log)
	if err != nil {
		return err
	}
	var calls []string
	for _, block := range strings.Split(strings.TrimSpace(string(data)), "\ngo ") {
		lines := strings.Split(strings.TrimPrefix(block, "go "), "\n")
		args, env := strings.Fields(lines[0]), strings.Join(lines[1:], ",")
		call := "explore " + env
		if i := slices.Index(args, "-run"); i >= 0 && i+1 < len(args) {
			call = "replay pattern " + args[i+1] + " " + env
			if selectsAlone(args[i+1], name) {
				call = "replay " + name + " alone " + env
			}
		}
		calls = append(calls, call)
	}
	slices.Sort(calls)
	r.Observe("go test calls", calls)
	return nil
}

var prefixBudget = goracle.Property[budgetH, []string]{
	ID: "bug-search.prefix.budget",
	Law: goracle.Law{Name: "budget",
		Statement: "For every exploration seed, the exploration runs with that seed and run multiplier 50, and for every failure, its replay selects that failure's test by its own pattern, with its replay token (which carries its seed, path, property and unit), and no ORACLE_ variable the prefix command inherits reaches a run.",
		Authority: "oracle.go exploreEnv and RunsMultiplier, prefix.go run (replay jobs select evidence.Pattern of the test), gotest.go runPackage (ORACLE_ variables dropped). Upstream decision: 5,000 runs through the run multiplier, confirmed by exact replay.",
		Limits:    "One bug with one fix. go is a stand-in for go test only. Names from five with regexp metacharacters."},
	Owns: []string{"prefix.go#PrefixOptions.run", "oracle.go#exploreEnv", "gotest.go#OracleRun.runPackage"},
	Cases: []goracle.Case[budgetH]{
		{Name: "a dotted name with a token", History: budgetH{Seed: 3, Name: 1, Token: true}, Enters: []string{"a failure with a replay token"}},
		{Name: "no token", History: budgetH{Seed: 2, Name: 0}, Enters: []string{"a failure without a replay token"}},
	},
	Generate: func(t *goracle.Tape) budgetH {
		return budgetH{Seed: t.Intn(len(budgetSeeds)), Name: t.Intn(len(budgetNames)), Token: t.Intn(3) != 0}
	},
	Runs: 3, Seeds: []uint64{20261201},
	Measured: []string{"a failure with a replay token", "a failure without a replay token"},
	Model:    budgetModel, Driver: budgetDriver,
	Calibrations: []goracle.Calibration[budgetH, []string]{{Name: "a replay that selects a near name too", Case: "a dotted name with a token", Law: "budget", Corrupt: func(tr goracle.Trace[[]string]) goracle.Trace[[]string] {
		tr[0].Value = slices.Clone(tr[0].Value)
		tr[0].Value[1] = "replay pattern ^TestQ$/^a.b$ ORACLE_REPLAY=tok-1"
		return tr
	}}},
}

func TestPrefixBudget(t *testing.T) { prefixBudget.Run(t) }

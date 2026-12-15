package bugsearch

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/internal/evidence"
)

func ev(action, test, output string) testEvent {
	return testEvent{Action: action, Package: "example.com/lib/q", Test: test, Output: output}
}

const (
	violationDetail = "allowed: fixed seed 1: generated failed at path 3.\nCounterexample: 0\nviolation law \"admission\" at \"allowed\": observation 0: got true, want false"
	difference      = "the observed value differs from the owed value\nActual: true\nExpected: false"
)

func TestPackageRecordReadsTestsAndEvidence(t *testing.T) {
	events := []testEvent{
		ev("start", "", ""), ev("run", "TestQ", ""), ev("run", "TestQ/allowed", ""),
		ev("run", "TestQ/allowed/fixed_seed_1:_generated", ""), ev("output", "TestQ/allowed/fixed_seed_1:_generated", "violation\n"),
		ev("fail", "TestQ/allowed/fixed_seed_1:_generated", ""), ev("fail", "TestQ/allowed", ""),
		ev("run", "TestQ/clamp", ""), ev("pass", "TestQ/clamp", ""), ev("fail", "TestQ", ""),
		ev("output", "", "FAIL\n"), ev("fail", "", ""),
	}
	seeded := "TestQ/allowed/fixed_seed_1:_generated"
	records := map[string]evidence.Record{
		seeded: {Key: evidence.Key{Test: seeded}, Property: "allowed", Kind: "violation", Law: "admission", Detail: violationDetail, History: "0", Difference: difference,
			Replay: &evidence.Replay{Test: "TestQ/allowed/random_seed:_generated", Unit: "random seed: generated", Seed: 1, Path: "3"}},
		"TestQ/clamp": {Key: evidence.Key{Test: "TestQ/clamp"}, Property: "clamp"},
	}
	rec := packageRecord("q", events, RunResult{Code: 1}, records)
	if !rec.Reported || rec.TimedOut || len(rec.Unhandled)+len(rec.LoadErrors) != 0 || len(rec.Tests) != 4 {
		t.Fatalf("%+v", rec)
	}
	e := exploration(rec)
	want := []Failure{{Property: "allowed", Law: "admission", History: "0",
		Difference: difference,
		Replay: Replay{Package: "./q", Test: "TestQ/allowed/random_seed:_generated",
			Env: map[string]string{"GORACLE_SEED": "1", "GORACLE_PATH": "3", "GORACLE_PROPERTY": "allowed", "GORACLE_UNIT": "random seed: generated"}}}}
	if e.CouldNotRun != "" || !reflect.DeepEqual(e.Failures, want) {
		t.Fatalf("%+v", e)
	}
	if r := replayResult(rec, Failure{Replay: Replay{Test: seeded}}); !r.fail() {
		t.Fatalf("replay %+v", r)
	}
	other := want[0]
	other.Replay.Test = "TestQ/gone"
	if r := replayResult(rec, other); r.CouldNotRun != "the replay selected no test" {
		t.Fatalf("replay %+v", r)
	}
}

func TestCouldNotRunReasons(t *testing.T) {
	driver := evidence.Record{Key: evidence.Key{Test: "TestQ/p"}, Kind: "driver", Detail: "seed 1: driver: boom\nmore"}
	for _, c := range []struct {
		rec  RunRecord
		want string
	}{
		{RunRecord{TimedOut: true}, "time limit"},
		{RunRecord{LoadErrors: []string{"q: undefined: Allowed"}}, "load failed: q: undefined: Allowed"},
		{RunRecord{Unhandled: []string{"q: panic in TestMain"}}, "unhandled: q: panic in TestMain"},
		{RunRecord{Tests: []TestRecord{{Package: "q", Name: "TestQ", State: Failed}}}, "q TestQ: failed with no law violation"},
		{RunRecord{Tests: []TestRecord{{Package: "q", Name: "TestQ/p", State: Failed, Evidence: &driver}}}, "q TestQ/p: driver: seed 1: driver: boom"},
	} {
		if got := exploration(c.rec).CouldNotRun; got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
	// A case prints no Replay line, so its replay reruns its own test.
	caseRecord := evidence.Record{Key: evidence.Key{Test: "TestQ/p/0"}, Kind: "violation", Detail: "violation", History: "1"}
	e := exploration(RunRecord{Tests: []TestRecord{{Package: "q", Name: "TestQ/p/0", State: Failed, Evidence: &caseRecord}}})
	if len(e.Failures) != 1 || !reflect.DeepEqual(e.Failures[0].Replay, Replay{Package: "./q", Test: "TestQ/p/0"}) || e.Failures[0].Property != "TestQ/p/0" {
		t.Fatalf("%+v", e)
	}
}

// A failure that several tests found is one failure, in the place of the
// first and with the replay of the last, as upstream keeps it.
func TestRepeatedFailureKeepsTheLastReplay(t *testing.T) {
	violation := func(test, property string) TestRecord {
		return TestRecord{Package: "q", Name: test, State: Failed,
			Evidence: &evidence.Record{Key: evidence.Key{Test: test}, Kind: "violation", Property: property, History: "H"}}
	}
	e := exploration(RunRecord{Tests: []TestRecord{violation("TestA", "P"), violation("TestB", "Q"), violation("TestC", "P")}})
	var got []string
	for _, f := range e.Failures {
		got = append(got, f.Property+" "+f.Replay.Test)
	}
	if want := []string{"P TestC", "Q TestB"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestPackageRecordBuildFailureAndUnfinishedRuns(t *testing.T) {
	built := []testEvent{
		{Action: "build-output", ImportPath: "example.com/lib/q [example.com/lib/q.test]", Output: "q/q_oracle_test.go:3: undefined: Clamp\n"},
		{Action: "build-fail", ImportPath: "example.com/lib/q [example.com/lib/q.test]"},
		ev("output", "", "FAIL\texample.com/lib/q [build failed]\n"), {Action: "fail", Package: "example.com/lib/q", FailedBuild: "x"},
	}
	rec := packageRecord("q", built, RunResult{Code: 1}, nil)
	if len(rec.LoadErrors) != 1 || !strings.Contains(rec.LoadErrors[0], "undefined: Clamp") || !rec.Reported {
		t.Fatalf("%+v", rec)
	}
	old := []testEvent{ev("output", "", "FAIL\texample.com/lib/q [setup failed]\n"), ev("fail", "", "")}
	if rec := packageRecord("q", old, RunResult{Code: 1, Stderr: "go: no go.mod"}, nil); !strings.Contains(strings.Join(rec.LoadErrors, ""), "no go.mod") {
		t.Fatalf("%+v", rec)
	}
	killed := []testEvent{ev("run", "TestQ", "")}
	if rec := packageRecord("q", killed, RunResult{Code: -9, TimedOut: true}, nil); !rec.TimedOut || rec.Reported || rec.cacheable() {
		t.Fatalf("%+v", rec)
	}
	exited := []testEvent{ev("output", "", "panic: init\n"), ev("fail", "", "")}
	if rec := packageRecord("q", exited, RunResult{Code: 1}, nil); len(rec.Unhandled) != 1 || rec.cacheable() {
		t.Fatalf("%+v", rec)
	}
}

func TestTestClockRestartsOnSubtestEnds(t *testing.T) {
	c := &testClock{limit: 60 * time.Second, active: map[string]time.Time{}}
	t0 := time.Unix(0, 0)
	c.event(ev("run", "TestQ", ""), t0)
	c.event(ev("run", "TestQ/a", ""), t0)
	c.event(ev("pass", "TestQ/a", ""), t0.Add(50*time.Second))
	c.event(ev("run", "TestQ/b", ""), t0.Add(50*time.Second))
	if c.over(t0.Add(100 * time.Second)) {
		t.Fatal("a parent whose subtests keep ending timed out")
	}
	if !c.over(t0.Add(111 * time.Second)) {
		t.Fatal("a test running past its limit did not time out")
	}
}

func TestLayoutPlanCopiesStagedFilesAndLinksTheRest(t *testing.T) {
	tree := map[string][]string{"": {"go.mod", "q", "r", "README.md"}, "q": {"q.go", "q_oracle_test.go"}}
	dirs, links, copies := layoutPlan([]string{"q/q_oracle_test.go", "q/helpers_test.go", "NOTES.md"}, func(d string) []string { return tree[d] })
	if !reflect.DeepEqual(dirs, []string{"q"}) || !reflect.DeepEqual(links, []string{"README.md", "go.mod", "q/q.go", "r"}) ||
		!reflect.DeepEqual(copies, []string{"NOTES.md", "q/helpers_test.go", "q/q_oracle_test.go"}) {
		t.Fatalf("%v %v %v", dirs, links, copies)
	}
	if got := oraclePackages([]string{"q/a_oracle_test.go", "q/b_oracle_test.go", "a_oracle_test.go"}); !reflect.DeepEqual(got, []string{"./.", "./q"}) {
		t.Fatalf("%v", got)
	}
}

// Oracle Database tools own ORACLE_*. A test that needs ORACLE_HOME must still see it.
func TestChildEnvironmentsKeepForeignOracleVariables(t *testing.T) {
	t.Setenv("ORACLE_HOME", "/opt/oracle")
	t.Setenv("GORACLE_SEED", "7")
	for name, env := range map[string][]string{
		"repro":  reproEnv(t.TempDir()),
		"oracle": oracleEnv("GORACLE_REPLAY=TOKEN"),
	} {
		if !slices.Contains(env, "ORACLE_HOME=/opt/oracle") {
			t.Errorf("%s environment lost ORACLE_HOME", name)
		}
		if slices.Contains(env, "GORACLE_SEED=7") {
			t.Errorf("%s environment kept the caller's GORACLE_SEED", name)
		}
	}
	if !slices.Contains(oracleEnv("GORACLE_REPLAY=TOKEN"), "GORACLE_REPLAY=TOKEN") {
		t.Error("oracle environment lost the job's setting")
	}
}

func TestCacheKeyCoversWhatARunDependsOn(t *testing.T) {
	job := OracleJob{ID: "explore 0", Tree: "/c/trees/lib-1234/sha", Env: map[string]string{"GORACLE_SEED": "1"}}
	files := [][2]string{{"q/a_oracle_test.go", "x"}, {"q/a.bin", "\xfe"}}
	base := cacheKey(job, files, 60, "seal", "fw", "go1.27.0")
	renamed := job
	renamed.ID = "explore 7"
	if cacheKey(renamed, files, 60, "seal", "fw", "go1.27.0") != base {
		t.Fatal("the job id changed the key")
	}
	seed := job
	seed.Env = map[string]string{"GORACLE_SEED": "2"}
	for name, k := range map[string]string{
		"file":        cacheKey(job, [][2]string{{"q/a_oracle_test.go", "y"}, files[1]}, 60, "seal", "fw", "go1.27.0"),
		"binary file": cacheKey(job, [][2]string{files[0], {"q/a.bin", "\xff"}}, 60, "seal", "fw", "go1.27.0"),
		"limit":       cacheKey(job, files, 30, "seal", "fw", "go1.27.0"),
		"seal":        cacheKey(job, files, 60, "other", "fw", "go1.27.0"),
		"framework":   cacheKey(job, files, 60, "seal", "fw2", "go1.27.0"),
		"go settings": cacheKey(job, files, 60, "seal", "fw", "go1.27.5"),
		"seed":        cacheKey(seed, files, 60, "seal", "fw", "go1.27.0"),
		"test":        cacheKey(OracleJob{Tree: job.Tree, Env: job.Env, Test: "^T$"}, files, 60, "seal", "fw", "go1.27.0"),
	} {
		if k == base {
			t.Errorf("a changed %s kept the key", name)
		}
	}
}

// A run record is kept for the go version its job runs under: the one the
// go command picks for the job's go.work, which ignores the toolchain line
// of the framework's own go.mod. Fake toolchains on PATH stand in for real
// ones, so nothing is downloaded. Each logs its call and runs the real go.
func TestRunCacheKeysTheJobsToolchain(t *testing.T) {
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	bin, calls := t.TempDir(), filepath.Join(t.TempDir(), "calls")
	for _, v := range []string{"go1.98.0", "go1.99.0"} {
		writeFiles(t, bin, map[string]string{v: fmt.Sprintf(`#!/bin/sh
if [ "$1 $2" = "env GOVERSION" ]; then echo %s; exit 0; fi
echo "%s $1" >> %q
exec env -u GOTOOLCHAIN_INTERNAL_SWITCH_COUNT -u GOTOOLCHAIN_INTERNAL_SWITCH_VERSION GOTOOLCHAIN=local %q "$@"
`, v, v, calls, goBin)})
		if err := os.Chmod(filepath.Join(bin, v), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	fw, tree := t.TempDir(), t.TempDir()
	writeFiles(t, fw, map[string]string{"go.mod": "module example.com/fw\n\ngo 1.26\n\ntoolchain go1.99.0\n", "fw.go": "package fw\n"})
	oracle := "package q\n\nimport \"testing\"\n\nfunc TestQ(*testing.T) {}\n"
	writeFiles(t, tree, map[string]string{"go.mod": "module example.com/lib\n\ngo 1.26\n", "q/q_oracle_test.go": oracle})
	p := prefixRun{PrefixOptions: PrefixOptions{Repo: &Repo{Manifest: Manifest{Name: "lib"}}, OracleRoot: tree,
		OracleFiles: []string{"q/q_oracle_test.go"}, StagedFiles: []string{"q/q_oracle_test.go"},
		Framework: fw, TestLimit: time.Minute, CacheRoot: t.TempDir()}, files: [][2]string{{"q/q_oracle_test.go", oracle}}}
	// The framework's folder picks go1.99.0 both times. The job runs under
	// the go on PATH, then under go1.98.0.
	for _, setting := range []string{"auto", "go1.98.0+auto"} {
		t.Setenv("GOTOOLCHAIN", setting)
		if p.framework, err = frameworkID(fw); err != nil {
			t.Fatal(err)
		}
		recs, err := p.cachedRuns(t.Context(), []OracleJob{{ID: "x", Tree: tree}})
		if err != nil || len(recs["x"].Tests) != 1 || recs["x"].Tests[0].State != Passed {
			t.Fatalf("GOTOOLCHAIN=%s: %+v %v", setting, recs, err)
		}
	}
	if data, _ := os.ReadFile(calls); !strings.Contains(string(data), "go1.98.0 test") {
		t.Fatalf("a record kept under one toolchain was served to a job under go1.98.0; toolchain calls:\n%s", data)
	}
}

// A run record is kept for the go settings its job runs under, from the
// environment or the go env file: a build tag in GOFLAGS compiles other
// files, so a pass kept without it must not serve.
func TestRunCacheKeysTheGoSettings(t *testing.T) {
	fw, tree := t.TempDir(), t.TempDir()
	writeFiles(t, fw, map[string]string{"go.mod": "module example.com/fw\n", "fw.go": "package fw\n"})
	oracle := "package q\n\nimport \"testing\"\n\nfunc TestQ(t *testing.T) {\n\tif broken {\n\t\tt.Fatal(\"broken\")\n\t}\n}\n"
	writeFiles(t, tree, map[string]string{"go.mod": "module example.com/lib\n", "q/q_oracle_test.go": oracle,
		"q/broken.go": "//go:build broken\n\npackage q\n\nconst broken = true\n", "q/fine.go": "//go:build !broken\n\npackage q\n\nconst broken = false\n"})
	goenv := t.TempDir()
	t.Setenv("GOENV", filepath.Join(goenv, "env"))
	p := prefixRun{PrefixOptions: PrefixOptions{Repo: &Repo{Manifest: Manifest{Name: "lib"}}, OracleRoot: tree,
		OracleFiles: []string{"q/q_oracle_test.go"}, StagedFiles: []string{"q/q_oracle_test.go"},
		Framework: fw, TestLimit: time.Minute, CacheRoot: t.TempDir()}, files: [][2]string{{"q/q_oracle_test.go", oracle}}}
	for _, c := range []struct {
		goflags, envFile string
		want             TestState
	}{{"", "", Passed}, {"-tags=broken", "", Failed}, {"", "GOFLAGS=-tags=broken\n", Failed}} {
		t.Setenv("GOFLAGS", c.goflags)
		writeFiles(t, goenv, map[string]string{"env": c.envFile})
		recs, err := p.cachedRuns(t.Context(), []OracleJob{{ID: "x", Tree: tree}})
		if err != nil || len(recs["x"].Tests) != 1 || recs["x"].Tests[0].State != c.want {
			t.Fatalf("GOFLAGS=%q, go env file %q: %+v %v, want %s", c.goflags, c.envFile, recs, err, c.want)
		}
	}
}

// A test that runs past its limit times its run out, even when it ends
// before the clock is next read, so its pass is never kept.
func TestTestPastItsLimitTimesOut(t *testing.T) {
	fw, tree := t.TempDir(), t.TempDir()
	writeFiles(t, fw, map[string]string{"go.mod": "module example.com/fw\n", "fw.go": "package fw\n"})
	writeFiles(t, tree, map[string]string{"go.mod": "module example.com/lib\n",
		"q/q_oracle_test.go": "package q\n\nimport (\n\t\"testing\"\n\t\"time\"\n)\n\nfunc TestQ(*testing.T) { time.Sleep(100 * time.Millisecond) }\n"})
	o := OracleRun{OracleRoot: tree, OracleFiles: []string{"q/q_oracle_test.go"}, StagedFiles: []string{"q/q_oracle_test.go"},
		Framework: fw, TestLimit: time.Millisecond, ScratchDir: t.TempDir()}
	recs, err := o.Run(t.Context(), []OracleJob{{ID: "x", Tree: tree}})
	if r := recs["x"]; err != nil || !r.TimedOut || r.cacheable() {
		t.Fatalf("%+v %v", r, err)
	}
}

// A job announces the GORACLE prefix it sets, so an oracle under another
// prefix fails with the runner's message instead of running a campaign
// that ignores the job's seed.
func TestOtherPrefixCannotRun(t *testing.T) {
	fw, err := FrameworkDir(t.Context(), OSEnv)
	if err != nil {
		t.Fatal(err)
	}
	tree := t.TempDir()
	writeFiles(t, tree, map[string]string{"go.mod": fixtureGoMod, "q/q_oracle_test.go": `package q

import (
	"context"
	"testing"

	"github.com/chrisprijic/goracle"
)

func TestQ(t *testing.T) {
	goracle.Config{EnvPrefix: "SHOP"}.Run(t, goracle.Property[int, any]{
		ID: "q", Law: goracle.Law{Statement: "s", Authority: "a", Limits: "l"}, Owns: []string{"q.go"},
		Histories: goracle.Enumerated[int]{Cases: []int{0}},
		Model:     func(int, goracle.Trace) any { return nil },
		Driver:    func(context.Context, int, goracle.Observe) error { return nil },
		Check:     func(int, goracle.Trace, any) *goracle.Violation { return nil },
	})
}
`})
	o := OracleRun{OracleRoot: tree, OracleFiles: []string{"q/q_oracle_test.go"}, StagedFiles: []string{"q/q_oracle_test.go"},
		Framework: fw, TestLimit: time.Minute, ScratchDir: t.TempDir()}
	recs, err := o.Run(t.Context(), []OracleJob{{ID: "x", Tree: tree}})
	if r := recs["x"]; err != nil || couldNotRun(r) != "q TestQ: failed with no law violation" || !strings.Contains(r.Tests[0].Output, "the configured prefix SHOP differs from GORACLE_RUNNING_PREFIX") {
		t.Fatalf("%+v %v", recs["x"], err)
	}
}

// A go.work names each folder quoted, so a path with a space is one path.
// Its go line is the newer one of the two go.mod files, as the go command
// reads them, a comment included, or the toolchain's when neither has one.
func TestWorkspaceTakesAnyPathAndModule(t *testing.T) {
	toolchain, err := toolchainGo(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, goLines := range [][2]string{{"", ""}, {"\ngo 1.26\n", "\ngo " + toolchain + " // required by q\n"}} {
		fw, tree := filepath.Join(t.TempDir(), "frame work"), t.TempDir()
		writeFiles(t, fw, map[string]string{"go.mod": "module example.com/fw\n" + goLines[0], "fw.go": "package fw\n"})
		writeFiles(t, tree, map[string]string{"go.mod": "module example.com/lib\n" + goLines[1], "q/q_oracle_test.go": "package q\n\nimport \"testing\"\n\nfunc TestQ(*testing.T) {}\n"})
		o := OracleRun{OracleRoot: tree, OracleFiles: []string{"q/q_oracle_test.go"}, StagedFiles: []string{"q/q_oracle_test.go"},
			Framework: fw, TestLimit: time.Minute, ScratchDir: filepath.Join(t.TempDir(), "scratch space")}
		recs, err := o.Run(t.Context(), []OracleJob{{ID: "x", Tree: tree}})
		if err != nil || len(recs["x"].Tests) != 1 || recs["x"].Tests[0].State != Passed {
			t.Fatalf("go lines %q: %+v %v", goLines, recs, err)
		}
	}
}

// Evidence the runner cannot trust (here two final records of one unit) makes the
// run unusable rather than quietly dropping a record.
func TestDuplicateEvidenceCannotRun(t *testing.T) {
	tree := t.TempDir()
	writeFiles(t, tree, map[string]string{
		"go.mod": "module example.com/lib\n\ngo 1.23\n",
		"q/q_oracle_test.go": `package q

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTwice(t *testing.T) {
	for _, name := range []string{"a.json", "b.json"} {
		if err := os.WriteFile(filepath.Join(os.Getenv("GORACLE_EVIDENCE_DIR"), name), []byte(` + "`" + `{"Test":"TestTwice","Phase":"final","Kind":""}` + "`" + `), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
`,
	})
	fw, err := FrameworkDir(t.Context(), OSEnv)
	if err != nil {
		t.Fatal(err)
	}
	o := OracleRun{OracleRoot: tree, OracleFiles: []string{"q/q_oracle_test.go"}, StagedFiles: []string{"q/q_oracle_test.go"},
		Framework: fw, TestLimit: time.Minute, ScratchDir: t.TempDir()}
	recs, err := o.Run(t.Context(), []OracleJob{{ID: "x", Tree: tree}})
	if err != nil {
		t.Fatal(err)
	}
	if why := couldNotRun(recs["x"]); !strings.Contains(why, `unreadable evidence: two final records of TestTwice`) {
		t.Fatalf("couldNotRun = %q, record %+v", why, recs["x"])
	}
}

// A tree without a go.mod gets one at the go command's own version, as `go
// mod init` writes it, so oracle files may use all the language it has.
func TestScratchModuleSpeaksTheToolchainsGo(t *testing.T) {
	tree := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tree, "q"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tree, "q", "q_oracle_test.go"), []byte(`package q

import (
	"os"
	"runtime"
	"strings"
	"testing"
)

func TestGoLine(t *testing.T) {
	mod, err := os.ReadFile("../go.mod")
	want := "\ngo " + strings.TrimPrefix(strings.Fields(runtime.Version())[0], "go") + "\n"
	if err != nil || !strings.Contains(string(mod), want) {
		t.Fatalf("go.mod %q lacks %q", mod, want)
	}
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	fw, err := FrameworkDir(t.Context(), OSEnv)
	if err != nil {
		t.Fatal(err)
	}
	o := OracleRun{OracleRoot: tree, OracleFiles: []string{"q/q_oracle_test.go"}, StagedFiles: []string{"q/q_oracle_test.go"},
		Framework: fw, TestLimit: time.Minute, ScratchDir: t.TempDir()}
	recs, err := o.Run(t.Context(), []OracleJob{{ID: "x", Tree: tree}})
	if err != nil {
		t.Fatal(err)
	}
	if r := recs["x"]; len(r.Tests) != 1 || r.Tests[0].State != Passed {
		t.Fatalf("record %+v", r)
	}
}

// The framework id covers every file of its module, whatever a build of it
// compiles or embeds: here an asset that only a file behind a version
// constraint embeds. Nested modules and version control folders are no
// part of the module.
func TestFrameworkIDCoversTheWholeModule(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod": "module example.com/fw\n\ngo 1.26\n", "fw.go": "package fw\n",
		"old.go":    "//go:build !go1.1\n\npackage fw\n\nimport _ \"embed\"\n\n//go:embed old.txt\nvar Old string\n",
		"old.txt":   "1",
		".git/HEAD": "1", "tools/go.mod": "module example.com/fw/tools\n", "tools/tools.go": "package tools\n",
	})
	last, err := frameworkID(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, edit := range []struct {
		file, text string
		counts     bool
	}{{"old.txt", "2", true}, {".git/HEAD", "2", false}, {"tools/tools.go", "package tools\n\nconst V = 2\n", false}} {
		writeFiles(t, dir, map[string]string{edit.file: edit.text})
		id, err := frameworkID(dir)
		if err != nil || (id != last) != edit.counts {
			t.Fatalf("an edit of %s changed the id: %v, want %v (%v)", edit.file, id != last, edit.counts, err)
		}
		last = id
	}
}

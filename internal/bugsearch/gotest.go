package bugsearch

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/chrisprijic/goracle/internal/evidence"
)

// The oracle runner runs Go oracle files (*_oracle_test.go using
// github.com/chrisprijic/goracle) on one tree: `go test -json` per oracle package in a
// scratch module that mirrors the tree, with the framework joined through a
// go.work file. The framework's evidence records carry each law violation.

// StallMargin is how long past the test limit a package may go with no test ending.
const StallMargin = 60 * time.Second

// OracleJob is one run of the oracle files on a tree: an exploration (every
// oracle package) or a replay (Package and Test select one test).
type OracleJob struct {
	ID            string
	Tree          string
	Env           map[string]string
	Package, Test string
}

// TestState is a test's end.
type TestState string

const (
	Passed  TestState = "passed"
	Failed  TestState = "failed"
	Skipped TestState = "skipped"
)

// TestRecord is one test's end, with the framework's evidence when it wrote one.
type TestRecord struct {
	Package  string           `json:"package"`
	Name     string           `json:"name"`
	State    TestState        `json:"state"`
	Output   string           `json:"output,omitempty"`
	Evidence *evidence.Record `json:"evidence,omitempty"`
}

// RunRecord is one job's result.
type RunRecord struct {
	// TimedOut: a limit stopped a package before it ended.
	TimedOut bool `json:"timedOut"`
	// Reported: every package reported its end.
	Reported   bool     `json:"reported"`
	LoadErrors []string `json:"loadErrors"`
	// Unhandled are package failures outside any test.
	Unhandled []string     `json:"unhandled"`
	Tests     []TestRecord `json:"tests"`
}

// cacheable: ended within its limits, reported, and no failure outside a test.
func (r RunRecord) cacheable() bool { return !r.TimedOut && r.Reported && len(r.Unhandled) == 0 }

// layoutPlan: the folders on each staged file's path are real, the staged
// files are copied, and every other entry of those folders links to the tree.
func layoutPlan(staged []string, listDir func(string) []string) (dirs, links, copies []string) {
	copies = slices.Clone(staged)
	slices.Sort(copies)
	copies = slices.Compact(copies)
	all := []string{""}
	for _, f := range copies {
		parts := strings.Split(f, "/")
		for i := 1; i < len(parts); i++ {
			if d := strings.Join(parts[:i], "/"); !slices.Contains(all, d) {
				all = append(all, d)
			}
		}
	}
	for _, d := range all {
		for _, name := range listDir(d) {
			p := path.Join(d, name)
			if !slices.Contains(all, p) && !slices.Contains(copies, p) {
				links = append(links, p)
			}
		}
	}
	dirs = slices.DeleteFunc(slices.Clone(all), func(d string) bool { return d == "" })
	slices.Sort(dirs)
	slices.Sort(links)
	return dirs, links, copies
}

// OracleRun configures a batch of jobs.
type OracleRun struct {
	// OracleRoot holds the staged files; OracleFiles are the *_oracle_test.go among them.
	OracleRoot               string
	OracleFiles, StagedFiles []string
	// Framework is the goracle module; TestLimit bounds one test.
	Framework  string
	TestLimit  time.Duration
	ScratchDir string
}

// oraclePackages are the folders holding oracle files, as ./ patterns.
func oraclePackages(files []string) []string {
	var pkgs []string
	for _, f := range files {
		if p := "./" + path.Dir(f); !slices.Contains(pkgs, p) {
			pkgs = append(pkgs, p)
		}
	}
	slices.Sort(pkgs)
	return pkgs
}

// Run runs every job, at most one per CPU at once, and returns their records
// by id. It stops when ctx ends, with ctx's cause.
func (o OracleRun) Run(ctx context.Context, jobs []OracleJob) (map[string]RunRecord, error) {
	if err := os.MkdirAll(o.ScratchDir, 0o755); err != nil {
		return nil, err
	}
	batch, err := os.MkdirTemp(o.ScratchDir, "batch-")
	if err != nil {
		return nil, err
	}
	defer removeTree(batch)
	// go matches go.work's use paths against its resolved working directory.
	if batch, err = filepath.EvalSymlinks(batch); err != nil {
		return nil, err
	}
	at := make([]int, len(jobs))
	for i := range at {
		at[i] = i
	}
	records, err := mapPool(ctx, at, runtime.NumCPU(), func(ctx context.Context, i int) (RunRecord, error) {
		return o.runJob(ctx, jobs[i], filepath.Join(batch, strconv.Itoa(i)))
	})
	if err != nil {
		return nil, err
	}
	out := map[string]RunRecord{}
	for i, j := range jobs {
		out[j.ID] = records[i]
	}
	return out, nil
}

func (o OracleRun) runJob(ctx context.Context, job OracleJob, dir string) (RunRecord, error) {
	mod := filepath.Join(dir, "mod")
	dirs, links, copies := layoutPlan(o.StagedFiles, func(d string) []string {
		entries, _ := os.ReadDir(filepath.Join(job.Tree, d))
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		return names
	})
	for _, d := range append([]string{""}, dirs...) {
		if err := os.MkdirAll(filepath.Join(mod, d), 0o755); err != nil {
			return RunRecord{}, err
		}
	}
	for _, l := range links {
		if err := os.Symlink(filepath.Join(job.Tree, l), filepath.Join(mod, l)); err != nil {
			return RunRecord{}, err
		}
	}
	for _, c := range copies {
		data, err := os.ReadFile(filepath.Join(o.OracleRoot, c))
		if err == nil {
			err = os.WriteFile(filepath.Join(mod, c), data, 0o644)
		}
		if err != nil {
			return RunRecord{}, err
		}
	}
	work, err := o.workspace(dir, mod)
	if err != nil {
		return RunRecord{}, err
	}
	pkgs := oraclePackages(o.OracleFiles)
	if job.Package != "" {
		pkgs = []string{job.Package}
	}
	rec := RunRecord{Reported: true}
	for i, pkg := range pkgs {
		ev := filepath.Join(dir, "evidence", strconv.Itoa(i))
		if err := os.MkdirAll(ev, 0o755); err != nil {
			return rec, err
		}
		p, err := o.runPackage(ctx, job, mod, pkg, work, ev)
		if err != nil {
			return rec, err
		}
		rec.TimedOut = rec.TimedOut || p.TimedOut
		rec.Reported = rec.Reported && p.Reported
		rec.LoadErrors = append(rec.LoadErrors, p.LoadErrors...)
		rec.Unhandled = append(rec.Unhandled, p.Unhandled...)
		rec.Tests = append(rec.Tests, p.Tests...)
	}
	return rec, nil
}

var goDirective = regexp.MustCompile(`(?m)^go\s+([0-9][0-9.]*)\s*$`)
var moduleDirective = regexp.MustCompile(`(?m)^module\s+(\S+)\s*$`)

// workspace writes the job's go.work: the scratch module (given a go.mod
// when the tree has none) and the framework, at the newer go version of the two.
func (o OracleRun) workspace(dir, mod string) (string, error) {
	treeMod, err := os.ReadFile(filepath.Join(mod, "go.mod"))
	if err != nil {
		treeMod = []byte("module bugsearch.invalid/oracle\n\ngo 1.26.0\n")
		if err := os.WriteFile(filepath.Join(mod, "go.mod"), treeMod, 0o644); err != nil {
			return "", err
		}
	}
	fwMod, err := os.ReadFile(filepath.Join(o.Framework, "go.mod"))
	if err != nil {
		return "", err
	}
	version := func(b []byte) string {
		if m := goDirective.FindSubmatch(b); m != nil {
			return string(m[1])
		}
		return "1.26.0"
	}
	// A tree that is the framework's own module needs no second copy of it.
	uses := []string{mod}
	if name, fw := moduleDirective.FindSubmatch(treeMod), moduleDirective.FindSubmatch(fwMod); name == nil || fw == nil || string(name[1]) != string(fw[1]) {
		uses = append(uses, o.Framework)
	}
	goVersion := version(treeMod)
	if versionLess(goVersion, version(fwMod)) {
		goVersion = version(fwMod)
	}
	text := fmt.Sprintf("go %s\n\nuse (\n\t%s\n)\n", goVersion, strings.Join(uses, "\n\t"))
	work := filepath.Join(dir, "go.work")
	return work, os.WriteFile(work, []byte(text), 0o644)
}

func versionLess(a, b string) bool {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(as), len(bs)) {
		var x, y int
		if i < len(as) {
			x, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			y, _ = strconv.Atoi(bs[i])
		}
		if x != y {
			return x < y
		}
	}
	return false
}

// testEvent is one line of `go test -json`.
type testEvent struct {
	Action, Package, Test, Output, ImportPath, FailedBuild string
}

func isEnd(action string) bool { return action == "pass" || action == "fail" || action == "skip" }

// testClock tracks running tests: a test's clock restarts when one of its subtests ends.
type testClock struct {
	sync.Mutex
	active map[string]time.Time
}

func (c *testClock) event(e testEvent, now time.Time) {
	c.Lock()
	defer c.Unlock()
	switch {
	case e.Test == "":
	case e.Action == "run":
		c.active[e.Test] = now
	case isEnd(e.Action):
		delete(c.active, e.Test)
		for p := e.Test; strings.Contains(p, "/"); {
			p = p[:strings.LastIndex(p, "/")]
			if _, ok := c.active[p]; ok {
				c.active[p] = now
			}
		}
	}
}

func (c *testClock) over(now time.Time, limit time.Duration) bool {
	c.Lock()
	defer c.Unlock()
	for _, at := range c.active {
		if now.Sub(at) > limit {
			return true
		}
	}
	return false
}

// oracleEnv drops the caller's own goracle settings, then applies the job's.
func oracleEnv(set ...string) []string {
	return environ(func(name string) bool { return strings.HasPrefix(name, "GORACLE_") }, set...)
}

func (o OracleRun) runPackage(ctx context.Context, job OracleJob, mod, pkg, work, evDir string) (RunRecord, error) {
	args := []string{"test", "-json", "-count=1", "-timeout=0"}
	if job.Test != "" {
		args = append(args, "-run", job.Test)
	}
	set := []string{"GOWORK=" + work, evidence.Dir + "=" + evDir}
	for _, k := range sortedKeys(job.Env) {
		set = append(set, k+"="+job.Env[k])
	}
	env := oracleEnv(set...)
	clock := &testClock{active: map[string]time.Time{}}
	var events []testEvent
	var mu sync.Mutex
	r, err := runCapture(ctx, "go", append(args, pkg), RunOptions{
		Dir: mod, Env: env, Idle: o.TestLimit + StallMargin,
		Progress: func(line string) bool {
			var e testEvent
			if json.Unmarshal([]byte(line), &e) != nil {
				return false
			}
			clock.event(e, time.Now())
			mu.Lock()
			events = append(events, e)
			mu.Unlock()
			return e.Test != "" && isEnd(e.Action)
		},
		Watch: func(now time.Time) bool { return clock.over(now, o.TestLimit) },
	})
	if err != nil {
		return RunRecord{}, err
	}
	mu.Lock()
	defer mu.Unlock()
	ev, err := evidence.Read(evDir)
	rec := packageRecord(strings.TrimPrefix(pkg, "./"), events, r, ev)
	if err != nil {
		rec.Unhandled = append(rec.Unhandled, fmt.Sprintf("%s: unreadable evidence: %v", pkg, err))
	}
	return rec, nil
}

var buildFailed = regexp.MustCompile(`\[(build|setup) failed\]`)

// packageRecord reads one package's events, its process result and its evidence.
func packageRecord(pkg string, events []testEvent, r RunResult, ev map[string]evidence.Record) RunRecord {
	var rec RunRecord
	var order []string
	tests := map[string]*TestRecord{}
	var buildOut, pkgOut strings.Builder
	ended, built := false, true
	for _, e := range events {
		switch {
		case e.Action == "build-output":
			buildOut.WriteString(e.Output)
		case e.Action == "build-fail":
			built = false
		case e.Test == "" && e.Action == "output":
			pkgOut.WriteString(e.Output)
			if buildFailed.MatchString(e.Output) {
				built = false
			}
		case e.Test == "" && isEnd(e.Action):
			ended = true
			built = built && e.FailedBuild == ""
		case e.Test != "":
			t := tests[e.Test]
			if t == nil {
				t = &TestRecord{Package: pkg, Name: e.Test}
				tests[e.Test] = t
				order = append(order, e.Test)
			}
			switch e.Action {
			case "output":
				t.Output += e.Output
			case "pass":
				t.State = Passed
			case "fail":
				t.State = Failed
			case "skip":
				t.State = Skipped
			}
		}
	}
	rec.Reported = ended
	rec.TimedOut = r.TimedOut && !ended
	if !built {
		rec.LoadErrors = []string{fmt.Sprintf("%s: %s", pkg, strings.TrimSpace(buildOut.String()+r.Stderr))}
		return rec
	}
	anyFailed := false
	for _, name := range order {
		t := tests[name]
		if t.State == "" {
			continue
		}
		if e, ok := ev[name]; ok {
			t.Evidence = &e
		}
		anyFailed = anyFailed || t.State == Failed
		rec.Tests = append(rec.Tests, *t)
	}
	if ended && r.Code != 0 && !anyFailed {
		rec.Unhandled = []string{fmt.Sprintf("%s: %s", pkg, strings.TrimSpace(pkgOut.String()+r.Stderr))}
	}
	if !ended && !rec.TimedOut {
		rec.LoadErrors = []string{fmt.Sprintf("%s: no record: go test ended without one (exit %d): %s", pkg, r.Code, strings.TrimSpace(r.Stderr))}
	}
	return rec
}

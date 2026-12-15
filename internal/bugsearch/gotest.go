package bugsearch

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"go/version"
	"math"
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
	"github.com/chrisprijic/goracle/internal/protocol"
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
	// TimedOut: a test ran past its limit, or a limit stopped a package
	// before it ended.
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
	batch, toolchain, err := o.scratch(ctx, "batch-")
	if err != nil {
		return nil, err
	}
	defer removeTree(batch)
	fw, err := readMod(ctx, filepath.Join(o.Framework, "go.mod"))
	if err != nil {
		return nil, err
	}
	at := make([]int, len(jobs))
	for i := range at {
		at[i] = i
	}
	records, err := mapPool(ctx, at, runtime.NumCPU(), func(ctx context.Context, i int) (RunRecord, error) {
		return o.runJob(ctx, jobs[i], filepath.Join(batch, strconv.Itoa(i)), toolchain, fw)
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

// goSettings are the go settings each job runs under, by id: the go version
// the go command picks for the go line of the job's go.work, and every
// setting that differs from its default in the jobs' environment and the
// user's go env file, as `go env -changed` lists them. GOFLAGS, CGO_ENABLED,
// GOARCH and the others decide what a job compiles. It runs no job, so the
// run cache can key on them.
func (o OracleRun) goSettings(ctx context.Context, jobs []OracleJob) (map[string]string, error) {
	dir, toolchain, err := o.scratch(ctx, "settings-")
	if err != nil {
		return nil, err
	}
	defer removeTree(dir)
	fw, err := readMod(ctx, filepath.Join(o.Framework, "go.mod"))
	if err != nil {
		return nil, err
	}
	work := filepath.Join(dir, "go.work")
	lines := map[string]string{}
	picked := map[string]string{}
	out := map[string]string{}
	for _, j := range jobs {
		line, ok := lines[j.Tree]
		if !ok {
			mod, err := o.scratchMod(ctx, j.Tree, toolchain)
			if err != nil {
				return nil, err
			}
			line = goLine(mod, fw, toolchain)
			lines[j.Tree] = line
		}
		if _, ok := picked[line]; !ok {
			if err := os.WriteFile(work, []byte("go "+line+"\n"), 0o644); err != nil {
				return nil, err
			}
			in := RunOptions{Dir: dir, Env: oracleEnv("GOWORK=" + work)}
			v, err := output(ctx, "go env GOVERSION", "go", []string{"env", "GOVERSION"}, in)
			if err != nil {
				return nil, err
			}
			changed, err := output(ctx, "go env -changed", "go", []string{"env", "-json", "-changed"}, in)
			if err != nil {
				return nil, err
			}
			picked[line] = v + "\n" + changed
		}
		out[j.ID] = picked[line]
	}
	return out, nil
}

// scratch makes a folder under ScratchDir and reads the go command's own
// version there.
func (o OracleRun) scratch(ctx context.Context, prefix string) (dir, toolchain string, err error) {
	if err := os.MkdirAll(o.ScratchDir, 0o755); err != nil {
		return "", "", err
	}
	if dir, err = os.MkdirTemp(o.ScratchDir, prefix); err != nil {
		return "", "", err
	}
	// go matches go.work's use paths against its resolved working directory.
	if dir, err = filepath.EvalSymlinks(dir); err == nil {
		toolchain, err = toolchainGo(ctx, dir)
	}
	if err != nil {
		_ = removeTree(dir)
		return "", "", err
	}
	return dir, toolchain, nil
}

func (o OracleRun) runJob(ctx context.Context, job OracleJob, dir, toolchain string, fw modFile) (RunRecord, error) {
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
	scratch, err := o.scratchMod(ctx, job.Tree, toolchain)
	if err != nil {
		return RunRecord{}, err
	}
	work, err := o.workspace(dir, mod, scratch, fw, toolchain)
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

// modFile is what the runner reads from a go.mod: its module path and its
// go version, "" when it has no go line.
type modFile struct{ Path, Go string }

// readMod parses the go.mod at path as the go command does, with `go mod
// edit -json`. The local go command reads it, so a go line newer than it
// starts no download.
func readMod(ctx context.Context, path string) (modFile, error) {
	out, err := output(ctx, "reading "+path, "go", []string{"mod", "edit", "-json", path},
		RunOptions{Env: environ(nil, "GOWORK=off", "GOTOOLCHAIN=local")})
	if err != nil {
		return modFile{}, err
	}
	var m struct {
		Module struct{ Path string }
		Go     string
	}
	err = json.Unmarshal([]byte(out), &m)
	return modFile{m.Module.Path, m.Go}, err
}

// toolchainGo is the go version `go mod init` writes: the go command's own,
// as it runs in dir.
func toolchainGo(ctx context.Context, dir string) (string, error) {
	out, err := output(ctx, "go env GOVERSION", "go", []string{"env", "GOVERSION"}, RunOptions{Dir: dir, Env: environ(nil, "GOWORK=off")})
	if err != nil {
		return "", err
	}
	v, _, _ := strings.Cut(out, " ")
	if !version.IsValid(v) {
		return "", fmt.Errorf("the go command's version %q is no release a go.mod can name", out)
	}
	return strings.TrimPrefix(v, "go"), nil
}

// scratchMod is the go.mod of a job's scratch module: a staged go.mod, else
// the tree's, else one at the toolchain's version, as go mod init writes it.
func (o OracleRun) scratchMod(ctx context.Context, tree, toolchain string) (modFile, error) {
	from := filepath.Join(tree, "go.mod")
	if slices.Contains(o.StagedFiles, "go.mod") {
		from = filepath.Join(o.OracleRoot, "go.mod")
	}
	if !exists(from) {
		return modFile{"bugsearch.invalid/oracle", toolchain}, nil
	}
	return readMod(ctx, from)
}

// goLine is the go version a job's go.work names: the newer go line of the
// scratch module and the framework, or the toolchain's when neither has one.
func goLine(mod, fw modFile, toolchain string) string {
	line := ""
	for _, v := range []string{mod.Go, fw.Go} {
		if version.Compare("go"+v, "go"+line) > 0 {
			line = v
		}
	}
	return cmp.Or(line, toolchain)
}

// workspace writes the job's go.work: the scratch module, given its go.mod
// when the tree has none, and the framework, each path quoted.
func (o OracleRun) workspace(dir, mod string, scratch, fw modFile, toolchain string) (string, error) {
	if !exists(filepath.Join(mod, "go.mod")) {
		text := fmt.Sprintf("module %s\n\ngo %s\n", scratch.Path, scratch.Go)
		if err := os.WriteFile(filepath.Join(mod, "go.mod"), []byte(text), 0o644); err != nil {
			return "", err
		}
	}
	// A tree that is the framework's own module needs no second copy of it.
	uses := []string{strconv.Quote(mod)}
	if scratch.Path != fw.Path {
		uses = append(uses, strconv.Quote(o.Framework))
	}
	text := fmt.Sprintf("go %s\n\nuse (\n\t%s\n)\n", goLine(scratch, fw, toolchain), strings.Join(uses, "\n\t"))
	work := filepath.Join(dir, "go.work")
	return work, os.WriteFile(work, []byte(text), 0o644)
}

// testEvent is one line of `go test -json`.
type testEvent struct {
	Action, Package, Test, Output, ImportPath, FailedBuild string
}

func isEnd(action string) bool { return action == "pass" || action == "fail" || action == "skip" }

// testClock tracks running tests against the test limit: a test's clock
// restarts when one of its subtests ends, and a test that ends past the
// limit keeps the clock over it.
type testClock struct {
	sync.Mutex
	limit   time.Duration
	active  map[string]time.Time
	overran bool
}

func (c *testClock) event(e testEvent, now time.Time) {
	c.Lock()
	defer c.Unlock()
	switch {
	case e.Test == "":
	case e.Action == "run":
		c.active[e.Test] = now
	case isEnd(e.Action):
		if at, ok := c.active[e.Test]; ok && now.Sub(at) > c.limit {
			c.overran = true
		}
		delete(c.active, e.Test)
		for p := e.Test; strings.Contains(p, "/"); {
			p = p[:strings.LastIndex(p, "/")]
			if _, ok := c.active[p]; ok {
				c.active[p] = now
			}
		}
	}
}

// over: a test ran past the limit, whether it has ended or not.
func (c *testClock) over(now time.Time) bool {
	c.Lock()
	defer c.Unlock()
	if c.overran {
		return true
	}
	for _, at := range c.active {
		if now.Sub(at) > c.limit {
			return true
		}
	}
	return false
}

// oracleEnv drops the caller's own goracle settings, then applies the job's.
func oracleEnv(set ...string) []string {
	return environ(func(name string) bool { return strings.HasPrefix(name, protocol.DefaultPrefix+"_") }, set...)
}

func (o OracleRun) runPackage(ctx context.Context, job OracleJob, mod, pkg, work, evDir string) (RunRecord, error) {
	// One test body at a time, so no two units keep evidence at once.
	args := []string{"test", "-json", "-count=1", "-timeout=0", "-parallel=1"}
	if job.Test != "" {
		args = append(args, "-run", job.Test)
	}
	// The job sets GORACLE variables, so it announces that prefix, and an
	// oracle under another one fails rather than run a fresh campaign.
	set := []string{"GOWORK=" + work, string(protocol.EvidenceDir) + "=" + evDir, string(protocol.RunningPrefix) + "=" + protocol.DefaultPrefix}
	for _, k := range sortedKeys(job.Env) {
		set = append(set, k+"="+job.Env[k])
	}
	env := oracleEnv(set...)
	clock := &testClock{limit: o.TestLimit, active: map[string]time.Time{}}
	// Only the stdout copy appends events, and they are read after it ends.
	var events []testEvent
	r, err := runCapture(ctx, "go", append(args, pkg), RunOptions{
		Dir: mod, Env: env, Idle: min(o.TestLimit, math.MaxInt64-StallMargin) + StallMargin,
		Progress: func(line string) bool {
			var e testEvent
			if json.Unmarshal([]byte(line), &e) != nil {
				return false
			}
			clock.event(e, time.Now())
			events = append(events, e)
			return e.Test != "" && isEnd(e.Action)
		},
		Watch: clock.over,
	})
	if err != nil {
		return RunRecord{}, err
	}
	units, _, err := evidence.Read(evDir)
	ev := make(map[string]evidence.Record)
	for _, u := range units {
		if u.Phase == evidence.Final {
			ev[u.Test] = u.Record
		}
	}
	rec := packageRecord(strings.TrimPrefix(pkg, "./"), events, r, ev)
	// A test that ran past its limit times the run out, even one that
	// ended before the clock was next read.
	rec.TimedOut = rec.TimedOut || clock.over(time.Now())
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

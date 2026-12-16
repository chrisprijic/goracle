package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/internal/ownership"
	"github.com/chrisprijic/goracle/internal/protocol"
	"github.com/chrisprijic/goracle/route"
)

type runner struct {
	options
	ctx          context.Context
	work         string
	output, logs io.Writer
	mu           sync.Mutex
	backstop     time.Duration
	omitted      []string
	judgedOnly   string // the --diff-base note, which summary.md repeats
}

func (r *runner) say(kind, format string, args ...any) {
	r.print(streamLine(kind, fmt.Sprintf(format, args...)))
}

// print writes a whole line of the stream, which no other line splits.
func (r *runner) print(line string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fmt.Fprintln(r.output, line)
}

func (r *runner) compile(changed map[string][]byte) (string, error) {
	dir, err := os.MkdirTemp(r.work, "build-")
	if err != nil {
		return "", err
	}
	binary := filepath.Join(dir, "check.test")
	args := []string{"test", "-c", "-o", binary, "-cover=false"}
	if len(changed)+len(r.omitted) > 0 {
		replace := map[string]string{}
		for _, name := range r.omitted {
			replace[filepath.Join(r.pkg, name)] = ""
		}
		for name, b := range changed {
			if name != filepath.Base(name) {
				return "", fmt.Errorf("invalid overlay file %q", name)
			}
			tmp := filepath.Join(dir, name)
			if err := os.WriteFile(tmp, b, 0600); err != nil {
				return "", err
			}
			replace[filepath.Join(r.pkg, name)] = tmp
		}
		spec, err := json.Marshal(map[string]any{"Replace": replace})
		if err != nil {
			return "", err
		}
		path := filepath.Join(dir, "overlay.json")
		if err := os.WriteFile(path, spec, 0600); err != nil {
			return "", err
		}
		args = append(args, "-overlay", path)
	}
	cmd := exec.CommandContext(r.ctx, "go", append(args, ".")...)
	cmd.Dir = r.pkg
	cmd.WaitDelay = 2 * time.Second // a stop does not wait for a child that holds the output open
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("go test -c: %w\n%s", err, out)
	}
	if _, err := os.Stat(binary); err != nil {
		return "", fmt.Errorf("package has no test binary: %w", err)
	}
	return binary, nil
}

// replayName is the replay variable for k under prefix.
func replayName(prefix string, k protocol.Key) string { return prefix + "_" + string(k) }

func (r *runner) env(dir, mutant string, limit uint64) []string {
	env := slices.DeleteFunc(os.Environ(), func(item string) bool {
		key, _, _ := strings.Cut(item, "=")
		switch key {
		case replayName(r.prefix, protocol.Path), replayName(r.prefix, protocol.Property), replayName(r.prefix, protocol.Unit),
			replayName(r.prefix, protocol.Calibration), replayName(r.prefix, protocol.ReplayWitness), string(protocol.TargetFile):
			return true
		}
		return false
	})
	return append(env,
		string(protocol.DrawnSeed)+"="+strconv.FormatBool(!r.explicitSeed),
		string(protocol.EvidenceDir)+"="+dir,
		string(protocol.Manifest)+"=",
		string(protocol.Replay)+"=",
		string(protocol.RunningPrefix)+"="+r.prefix,
		replayName(r.prefix, protocol.Seed)+"="+strconv.FormatUint(r.seed, 10),
		string(protocol.Mutant)+"="+mutant,
		string(protocol.WorkLimit)+"="+strconv.FormatUint(limit, 10))
}

func rootsOf(tests []string) string {
	roots := map[string]bool{}
	for _, name := range tests {
		root, _, _ := strings.Cut(name, "/")
		roots[regexp.QuoteMeta(root)] = true
	}
	return "^(" + strings.Join(names(roots), "|") + ")$"
}

// testEvent matches the start or the end of a test, and names the test and
// whether it started. Under -test.v=test2json the test binary marks its own
// events with \x16, so a test's output cannot pass for one. An event follows
// output that ends in no newline on the same line.
var testEvent = regexp.MustCompile(`\x16(?:(=== (?:RUN|CONT))|--- (?:PASS|FAIL|SKIP):) +(\S+)`)
var testFailed = regexp.MustCompile(`\x16--- FAIL: ([^ ]+) `)

// testStart matches a line that names the test whose output follows.
var testStart = regexp.MustCompile(`^\x16=== (?:RUN|CONT|NAME) +(\S*)`)

// markers removes the bytes that -test.v=test2json adds around its own
// lines and a test's errors.
var markers = strings.NewReplacer("\x16", "", "\x0e", "", "\x0f", "")
var fatal = regexp.MustCompile(`(?m)^(panic|fatal error): .*`)

func (r *runner) execute(binary, mutant, filter string, limit uint64) (execution, error) {
	dir, err := os.MkdirTemp(r.work, "run-")
	if err != nil {
		return execution{}, err
	}
	defer os.RemoveAll(dir)
	// Every run has the per-test limit, which a watch of the test events
	// starts when the first test starts and restarts each time a test starts
	// or ends, as Vitest's limit holds for each test (args.mjs lines 56 to
	// 60). Until then the hang limit bounds the launch, which a new binary
	// can take most of a second of, and a package initializer that hangs. A
	// mutant's run also has the backstop, which the baseline's time sets, so
	// the baseline has none.
	ctx, cancel := context.WithCancel(r.ctx)
	defer cancel()
	if r.backstop > 0 {
		ctx, cancel = context.WithTimeout(ctx, r.backstop)
		defer cancel()
	}
	// As under go test, an os.Exit(0) in a test panics, so a process that
	// exits 0 ended every unit it started.
	cmd := exec.CommandContext(ctx, binary, "-test.count=1", "-test.parallel=1", "-test.v=test2json", "-test.timeout=0", "-test.paniconexit0", "-test.run="+filter)
	actions := filepath.Join(dir, "inputs")
	if !r.noStore {
		cmd.Args = append(cmd.Args, "-test.testlogfile="+actions)
	}
	cmd.Dir = r.pkg
	cmd.Env = r.env(dir, mutant, limit)
	cmd.WaitDelay = 2 * time.Second
	supervise(cmd)
	w := &watch{limit: time.AfterFunc(r.hang, cancel), every: r.timeout}
	cmd.Stdout, cmd.Stderr = w, w
	start := time.Now()
	done := make(chan struct{})
	go func() {
		tick := time.NewTicker(30 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				w.mu.Lock()
				where := cmp.Or(w.test, "before its first test")
				w.mu.Unlock()
				r.say("busy", "%s in %s for %ds", cmp.Or(mutant, "unmutated"), where, int(time.Since(start).Seconds()))
			}
		}
	}()
	runErr := cmd.Run()
	reap(cmd)
	w.limit.Stop()
	close(done)
	// The test process exited 0, and a process it started kept its output
	// open past the wait delay. reap has ended that process.
	if errors.Is(runErr, exec.ErrWaitDelay) {
		runErr = nil
	}
	out := []byte(markers.Replace(w.out.String()))
	r.mu.Lock()
	fmt.Fprintf(r.logs, "=== %s %s\n%s\n", mutant, filter, out)
	r.mu.Unlock()
	if r.ctx.Err() != nil {
		return execution{}, r.ctx.Err()
	}
	units, startup, err := evidence.Read(dir)
	if err != nil {
		return execution{}, err
	}
	x := execution{Records: records{}, Verdicts: map[string][]evidence.Record{}, Startup: startup.Hits, Untracked: !r.noStore && !r.tracked(actions, dir)}
	// A process that dies inside a unit leaves the unit's active record. It
	// stands in for the final record that the unit did not write.
	var active *evidence.Record
	for _, u := range units {
		x.Verdicts[u.Test] = u.Verdicts
		rec := u.Record
		if rec.Phase == evidence.Active {
			active = &rec
			continue
		}
		// Code that runs outside every unit, such as a package's
		// initializers, reaches every unit of the process, as upstream's
		// file background does (oracle-gaps/capture-setup.mjs lines 647 to
		// 650).
		maps.Copy(rec.Hits, startup.Hits)
		maps.Copy(rec.Infected, startup.Infected)
		x.Records[rec.Test] = rec
	}
	if runErr == nil {
		return x, nil
	}
	exit, ok := runErr.(*exec.ExitError)
	if !ok {
		return x, runErr
	}
	for _, match := range testFailed.FindAllSubmatch(w.out.Bytes(), -1) {
		x.Failed = append(x.Failed, string(match[1]))
	}
	x.Log = string(out[:min(len(out), 16384)])
	x.Printed = map[string]string{}
	test := ""
	for line := range strings.Lines(w.out.String()) {
		if m := testStart.FindStringSubmatch(line); m != nil {
			test = m[1]
		} else if !strings.HasPrefix(line, "\x16") && x.Printed[test] == "" {
			x.Printed[test] = strings.TrimSpace(markers.Replace(line))
		}
	}
	// A cut that the active record saved stands even when the backstop
	// ends the process after it, as upstream reads a spin row from a copy
	// that never returned (oracle-gaps/check.mjs lines 1411 to 1413).
	if ctx.Err() != nil {
		x.Status = "timeout"
		if active == nil || active.Kind == "" {
			return x, nil
		}
	}
	switch {
	case active == nil:
		// A test binary whose tests ran to their end and failed exits 1.
		if exit.ExitCode() != 1 || len(x.Failed) == 0 {
			x.Status = "crashed"
		}
		return x, nil
	case active.Kind != "":
	case bytes.Contains(out, []byte("fatal error: all goroutines are asleep")):
		active.Kind, active.Law, active.Detail = "violation", "no progress", "runtime reported goroutine deadlock"
		active.Difference = active.Detail
	default:
		x.Status = "crashed"
		active.Kind, active.Detail = "crash", cmp.Or(string(fatal.Find(out)), x.Log)
	}
	x.Records[active.Test] = *active
	return x, nil
}

// A watch holds a test binary's output. Each line that starts or ends a
// test restarts the per-test limit.
type watch struct {
	mu    sync.Mutex
	out   bytes.Buffer
	next  int // where the line after the last whole one starts
	limit *time.Timer
	every time.Duration
	test  string // the test that started last, which a busy line names
}

func (w *watch) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.out.Write(p)
	for {
		rest := w.out.Bytes()[w.next:]
		i := bytes.IndexByte(rest, '\n')
		if i < 0 {
			return len(p), nil
		}
		if m := testEvent.FindSubmatch(rest[:i]); m != nil {
			w.limit.Reset(w.every)
			if len(m[1]) > 0 {
				w.test = "test " + string(m[2])
			}
		}
		w.next += i + 1
	}
}

func (r *runner) baseline(plain, instrumented string, g *ownership.Graph, decl map[string][]string, selected []mutation) (baseline, []string, error) {
	// The baseline has no backstop, so a test past the per-test limit ends the
	// process and leaves the tests after it unrun.
	slow := refuse("Raise --test-timeout above the slowest test's time, or make the test end, then check again.", "incomplete baseline (timeout): a test ran past the per-test limit of %s, or the package's start past the hang limit of %s, with no mutant active", r.timeout, r.hang)
	// The ordinary tests are the listed tests that declare no Owns and record
	// nothing in the plain run.
	var listed []string
	if r.ordinary {
		// The package starts here, so the hang limit bounds the listing as
		// it bounds a run's start.
		ctx, cancel := context.WithTimeout(r.ctx, r.hang)
		defer cancel()
		cmd := exec.CommandContext(ctx, plain, "-test.list", "^Test")
		cmd.Dir = r.pkg
		// A TestMain runs here, and may start processes that hold the
		// output open, so a stop ends them all as it does a test run's.
		cmd.WaitDelay = 2 * time.Second
		supervise(cmd)
		list, err := cmd.Output()
		reap(cmd)
		if r.ctx.Err() == nil && ctx.Err() != nil {
			return baseline{}, nil, slow
		}
		if err != nil {
			return baseline{}, nil, err
		}
		for _, name := range strings.Fields(string(list)) {
			if _, ok := decl[name]; strings.HasPrefix(name, "Test") && !ok {
				listed = append(listed, name)
			}
		}
	}
	filter := "^Test"
	if len(r.only) > 0 || r.gapsOf != "" {
		// A run that names its mutants runs only their owner tests, and the
		// ordinary tests with --ordinary (check.mjs lines 3024 to 3045). When
		// no test owns them, nothing runs, and they are unowned.
		decl = maps.Clone(decl)
		for root, entries := range decl {
			if !slices.ContainsFunc(selected, func(m mutation) bool { return g.Owns(entries, m.File, m.Function) }) {
				delete(decl, root)
			}
		}
		if len(decl) == 0 {
			return baseline{excluded: map[string]string{}, findings: []evidence.Record{}}, nil, nil
		}
		filter = rootsOf(slices.Concat(names(decl), listed))
	}
	all, err := r.execute(plain, "", filter, 0)
	if err != nil {
		return baseline{}, nil, err
	}
	if all.Status == "timeout" {
		return baseline{}, nil, slow
	}
	tests := map[string]bool{}
	for name := range all.Records {
		root, _, _ := strings.Cut(name, "/")
		tests[root] = true
	}
	for root := range decl {
		tests[root] = true
	}
	var ordinary []string
	for _, name := range listed {
		if !tests[name] && !slices.Contains(all.Failed, name) {
			ordinary = append(ordinary, name)
		}
	}
	var passes [2]execution
	var seconds [2]float64
	schedule := rootsOf(names(tests))
	for i := range passes {
		began := time.Now()
		x, err := r.execute(instrumented, "", schedule, 0)
		seconds[i] = time.Since(began).Seconds()
		if err != nil {
			return baseline{}, nil, err
		}
		if x.Status == "timeout" {
			return baseline{}, nil, slow
		}
		passes[i] = x
	}
	// The backstop is the base plus 300 times the slower pass's time, as
	// upstream's is plus 300 times a file's slower time (check.mjs lines 2853
	// and 2919 to 2923). Go runs a package in one process, so the time is the
	// package's.
	r.backstop = r.hang + time.Duration(300*max(seconds[0], seconds[1])*float64(time.Second))
	for _, pass := range passes {
		if pass.Status != "" && len(pass.Failed) == 0 {
			return baseline{}, nil, refuse("Make the owning tests end without a crash or a timeout with no mutant active, then check again.", "incomplete baseline (%s): %s", pass.Status, pass.Log)
		}
	}
	b := compareRuns(passes[0], passes[1])
	b.schedule = schedule
	b.untracked = all.Untracked || passes[0].Untracked || passes[1].Untracked
	b.seconds = seconds
	for name := range b.rows {
		if plain, ok := all.Records[name]; !ok || plain.Key != b.rows[name].Key {
			b.excluded[name] = "missing from plain baseline"
		}
	}
	b.findings = []evidence.Record{}
	same := func(x, y evidence.Record) bool { return x.Digest == y.Digest && x.Kind == y.Kind }
	var differing []string
	for _, name := range names(all.Records) {
		clean := all.Records[name]
		if clean.Kind == "violation" && clean.Route != route.Calibration && clean.Law != "reach agreement" {
			b.findings = append(b.findings, clean)
		}
		got, ok := b.rows[name]
		if !ok {
			b.rows[name] = clean
			b.excluded[name] = "broken instrumented test"
			continue
		}
		if (b.excluded[name] == "" || got.Kind != "" && passes[1].Records[name].Kind == got.Kind) && !same(clean, got) {
			differing = append(differing, name)
		}
	}
	// A test that the plain and the instrumented runs disagree on may only
	// be flaky. Each side runs up to three more times, and a test that
	// varies within either side is nondeterministic. A difference that
	// stays the same on every run is instrumentation's.
	varied := map[string]bool{}
	for i := 0; i < 3 && len(varied) < len(differing); i++ {
		again, err := r.execute(plain, "", filter, 0)
		if err != nil {
			return baseline{}, nil, err
		}
		instrumentedAgain, err := r.execute(instrumented, "", schedule, 0)
		if err != nil {
			return baseline{}, nil, err
		}
		for _, name := range differing {
			if !same(again.Records[name], all.Records[name]) || !same(instrumentedAgain.Records[name], b.rows[name]) {
				varied[name] = true
			}
		}
	}
	for _, name := range differing {
		if !varied[name] {
			return b, nil, refuse("Keep "+name+" independent of the source text of --source files. If it is, report this as a goracle gaps bug.", "instrumentation changed the baseline for %s", name)
		}
		b.excluded[name] = "nondeterministic"
	}
	// A test that failed while none of its subtests did failed on its own.
	// The units under it, as under a t.Error beside goracle.Run, judge
	// nothing, as upstream's tests under a failed hook judge nothing. One
	// that holds no unit, such as a setup subtest, is a failing test beside
	// the units of its top-level test, which still judge, as upstream's
	// passing tests beside a failing one do (classify.mjs lines 280 to 316).
	for _, x := range []execution{all, passes[0], passes[1]} {
		for _, test := range x.Failed {
			if _, unit := b.rows[test]; unit || slices.ContainsFunc(x.Failed, func(name string) bool { return strings.HasPrefix(name, test+"/") }) {
				continue
			}
			root, _, _ := strings.Cut(test, "/")
			held, beside := false, ""
			for _, name := range names(b.rows) {
				switch {
				case strings.HasPrefix(name, test+"/"):
					held = true
					b.excluded[name] = cmp.Or(b.excluded[name], test+" failed outside its units")
				case beside == "" && strings.HasPrefix(name, root+"/"):
					beside = name
				}
			}
			if !held && beside != "" {
				rec := b.rows[beside]
				b.rows[test] = evidence.Record{Key: evidence.Key{File: rec.File, Test: test}, Prefix: rec.Prefix, Detail: x.Printed[test]}
				b.excluded[test] = "failed outside every unit"
			}
		}
	}
	for root, entries := range decl {
		if len(entries) == 0 {
			continue
		}
		reached := false
		for name := range b.rows {
			if name == root || strings.HasPrefix(name, root+"/") {
				reached = true
				break
			}
		}
		if !reached {
			b.rows[root] = evidence.Record{Key: evidence.Key{Test: root}, Kind: "broken", Owns: entries, Detail: passes[0].Printed[root]}
			b.excluded[root] = "broken test"
		}
	}
	// A test left out, for any of the reasons above, judges nothing, so its
	// work is charged to no budget and shows no rise (classify.mjs lines 346
	// to 371).
	for name := range b.excluded {
		delete(b.work, name)
	}
	if len(b.rows) == 0 {
		return b, nil, refuse("Make at least one owning property run to its end with no mutant active, then check again.", "no completed property: %s", passes[0].Log)
	}
	return b, ordinary, nil
}

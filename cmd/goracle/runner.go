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
	"github.com/chrisprijic/goracle/internal/protocol"
	"github.com/chrisprijic/goracle/internal/reuse"
	"github.com/chrisprijic/goracle/internal/tool"
)

type runner struct {
	options
	ctx          context.Context
	work         string
	output, logs io.Writer
	mu           sync.Mutex
	backstop     time.Duration
	spare        time.Duration // an authored mutant's limit, which the baseline's time sets
	omitted      []string
	judgedOnly   string       // the --diff-base note, which summary.md repeats
	reads        reuse.Inputs // what the tests can depend on, unless --no-store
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
	cmd := tool.Command(r.ctx, r.pkg, "go", append(args, ".")...)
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

func (r *runner) env(dir, mutant string, work uint64) []string {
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
		string(protocol.WorkLimit)+"="+strconv.FormatUint(work, 10))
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

// testEnded matches the end of a test, and names the test and how long it
// took.
var testEnded = regexp.MustCompile(`\x16--- (?:PASS|FAIL|SKIP): (\S+) \(([0-9.]+)s\)`)

// testStart matches a line that names the test whose output follows.
var testStart = regexp.MustCompile(`^\x16=== (?:RUN|CONT|NAME) +(\S*)`)

// markers removes the bytes that -test.v=test2json adds around its own
// lines and a test's errors.
var markers = strings.NewReplacer("\x16", "", "\x0e", "", "\x0f", "")
var fatal = regexp.MustCompile(`(?m)^(panic|fatal error): .*`)

// operatorLimit is how long the tests of an operator mutant's runs may take
// together.
const operatorLimit = 10 * time.Second

// mutantLimit is how long the tests of an authored mutant's run may take:
// 10 seconds, or five times their unmutated time when that is longer, so a
// slow suite still runs to its end under an edit that changes nothing. The
// run is one whole run, since no baseline run shows what the edit reaches.
func mutantLimit(unmutated time.Duration) time.Duration {
	return max(operatorLimit, 5*unmutated)
}

// backstop is where a mutant's whole run ends: the hang limit plus 300 times
// the unmutated time.
func backstop(hang, unmutated time.Duration) time.Duration { return hang + 300*unmutated }

// errOutOfTime cancels a run whose tests passed their time limit.
var errOutOfTime = errors.New("out of time")

// limits bound a run. Zero means no limit.
type limits struct {
	work  uint64        // where each unit stops
	tests time.Duration // how long its tests may take together
}

// execute runs the tests of binary that filter selects.
func (r *runner) execute(binary, mutant, filter string, lim limits) (execution, error) {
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
	ctx, stop := context.WithCancelCause(r.ctx)
	defer stop(nil)
	if r.backstop > 0 {
		var cancel context.CancelFunc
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
	cmd.Env = r.env(dir, mutant, lim.work)
	cmd.WaitDelay = 2 * time.Second
	supervise(cmd)
	w := &watch{limit: time.AfterFunc(r.hang, func() { stop(nil) }), every: r.timeout}
	var began time.Time
	w.begin = func() {
		began = time.Now()
		if lim.tests > 0 {
			time.AfterFunc(lim.tests, func() { stop(errOutOfTime) })
		}
	}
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
	ended := time.Now()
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
	run := execution{Records: records{}, Verdicts: map[string][]evidence.Record{}, Startup: startup.Hits, Times: map[string]time.Duration{}}
	w.mu.Lock()
	if !began.IsZero() {
		run.Spent = ended.Sub(began)
	}
	w.mu.Unlock()
	for _, match := range testEnded.FindAllSubmatch(w.out.Bytes(), -1) {
		seconds, _ := strconv.ParseFloat(string(match[2]), 64)
		run.Times[string(match[1])] = time.Duration(seconds * float64(time.Second))
	}
	if !r.noStore {
		asked, ok := r.tracked(actions, dir)
		run.Asked, run.Untracked = asked, !ok
	}
	// A process that dies inside a unit leaves the unit's active record. It
	// stands in for the final record that the unit did not write.
	var active *evidence.Record
	for _, u := range units {
		run.Verdicts[u.Test] = u.Verdicts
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
		run.Records[rec.Test] = rec
	}
	if runErr == nil {
		return run, nil
	}
	exit, ok := runErr.(*exec.ExitError)
	if !ok {
		return run, runErr
	}
	for _, match := range testFailed.FindAllSubmatch(w.out.Bytes(), -1) {
		run.Failed = append(run.Failed, string(match[1]))
	}
	run.Log = string(out[:min(len(out), 16384)])
	run.Printed = map[string]string{}
	test := ""
	for line := range strings.Lines(w.out.String()) {
		if m := testStart.FindStringSubmatch(line); m != nil {
			test = m[1]
		} else if !strings.HasPrefix(line, "\x16") && run.Printed[test] == "" {
			run.Printed[test] = strings.TrimSpace(markers.Replace(line))
		}
	}
	// A cut that the active record saved stands even when the backstop
	// ends the process after it, as upstream reads a spin row from a copy
	// that never returned (oracle-gaps/check.mjs lines 1411 to 1413).
	if ctx.Err() != nil {
		run.Status, run.Cause = "timeout", "backstop"
		if context.Cause(ctx) == errOutOfTime {
			run.Cause = errOutOfTime.Error()
		}
		if active != nil {
			run.Running = active.Test
		}
		if active == nil || active.Kind == "" {
			return run, nil
		}
	}
	switch {
	case active == nil:
		// A test binary whose tests ran to their end and failed exits 1.
		if exit.ExitCode() != 1 || len(run.Failed) == 0 {
			run.Status = "crashed"
		}
		return run, nil
	case active.Kind != "":
	case bytes.Contains(out, []byte("fatal error: all goroutines are asleep")):
		active.Kind, active.Law, active.Detail = "violation", "no progress", "runtime reported goroutine deadlock"
		active.Difference = active.Detail
	default:
		run.Status = "crashed"
		active.Kind, active.Detail = "crash", cmp.Or(string(fatal.Find(out)), run.Log)
	}
	run.Records[active.Test] = *active
	return run, nil
}

// A watch holds a test binary's output. Each line that starts or ends a
// test restarts the per-test limit, and the first one calls begin.
type watch struct {
	mu    sync.Mutex
	out   bytes.Buffer
	next  int // where the line after the last whole one starts
	limit *time.Timer
	every time.Duration
	begin func()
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
			if w.begin != nil {
				w.begin()
				w.begin = nil
			}
			if len(m[1]) > 0 {
				w.test = "test " + string(m[2])
			}
		}
		w.next += i + 1
	}
}

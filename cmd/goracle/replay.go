package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/internal/protocol"
)

const replayUsage = `Usage of goracle replay:
  goracle replay [go test flags] -run PATTERN FILE_test.go
  <P>_SEED=<n> <P>_PATH=<path> <P>_PROPERTY=<id> [<P>_UNIT=<unit>] goracle replay [--env-prefix P] [go test flags] -run PATTERN FILE_test.go
  GORACLE_REPLAY=<token> goracle replay [--env-prefix P] [go test flags] -run PATTERN FILE_test.go

Runs the Rerun, Replay or Saved line that a failing unit prints, from the
directory the failing run started in. A Replay or Saved line exits 0 only
when the run recorded a completed, passing run of that property, seed and
path in that file. A Rerun line exits 0 only when at least one test of that
file at the pattern's depth ran and every one passed. A replay that cannot
start exits 2.`

// A replay is one goracle replay: the test file, the go test arguments, and
// for a Replay or Saved line the selection its witness must match.
type replay struct {
	// file is the test file as given, path where it is, and target how a
	// witness and GORACLE_TARGET_FILE name it.
	file, path, target string
	pattern            string
	args               []string
	// env is the environment of go test, which gets no tool variable of
	// the caller's and no witness channel the caller set.
	env []string
	// prefix is the replay prefix, empty for a rerun.
	prefix string
	// want is the witness that a passing Replay or Saved line records, nil
	// for a rerun. Under a token it also names the test and unit.
	want  *witness
	token string
}

// A witness is one line the replayed unit appends to <prefix>_REPLAY_WITNESS
// (oracle-replay-witness.ts lines 7 to 18, with the test and unit beside).
type witness struct {
	Property string  `json:"property"`
	Seed     *uint64 `json:"seed"`
	// Path reads null as empty: a token of a case has no path.
	Path    string `json:"path"`
	NumRuns int    `json:"numRuns"`
	Failed  bool   `json:"failed"`
	File    string `json:"file"`
	Test    string `json:"test"`
	Unit    string `json:"unit"`
}

// runReplay is the goracle replay command, as upstream's oracle-replay
// judges a run (oracle-replay/index.mjs). A refusal prints
// "goracle replay: <why>" on stderr and exits 2. A signal ends go test and
// exits 128 plus its number. Otherwise the last line says what ran.
func runReplay(argv []string, stdout, stderr io.Writer) int {
	if slices.ContainsFunc(argv, func(a string) bool { return a == "-h" || a == "-help" || a == "--help" }) {
		fmt.Fprintln(stderr, replayUsage)
		return 0
	}
	q, err := parseReplay(argv)
	if err != nil {
		fmt.Fprintf(stderr, "goracle replay: %v\n", err)
		return 2
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGHUP, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	stopped := make(chan os.Signal, 1)
	go func() {
		select {
		case sig := <-signals:
			stopped <- sig
			cancel()
		case <-ctx.Done():
		}
	}()
	code, err := q.run(ctx, stdout, stderr)
	cancel()
	select {
	case sig := <-stopped:
		if n, ok := sig.(syscall.Signal); ok {
			return 128 + int(n)
		}
		return 130
	default:
	}
	if err != nil {
		fmt.Fprintf(stderr, "goracle replay: %v\n", err)
		return 2
	}
	return code
}

// parseReplay reads the arguments and the environment. The test
// file is the first argument that names an existing _test.go file, from
// the root that printed names are relative to and then from the working
// directory (index.mjs lines 89 to 107). Every other argument goes to go
// test.
func parseReplay(argv []string) (replay, error) {
	var q replay
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		name, value, inline := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		switch {
		case strings.HasPrefix(arg, "-") && (name == "env-prefix" || name == "run"):
			if !inline {
				if i++; i == len(argv) {
					return q, fmt.Errorf("%s needs a value\n\n%s", arg, replayUsage)
				}
				value = argv[i]
			}
			if name == "run" {
				q.pattern = value
			} else {
				q.prefix = value
			}
		case q.file == "" && strings.HasSuffix(arg, "_test.go") && !strings.HasPrefix(arg, "-"):
			path, err := locate(arg)
			if err != nil {
				return q, err
			}
			q.file, q.path, q.target = arg, path, evidence.TestFile(path)
		default:
			q.args = append(q.args, arg)
		}
	}
	if q.file == "" {
		return q, fmt.Errorf("name an existing test file to replay\n\n%s", replayUsage)
	}
	environ := os.Environ()
	env := map[string]string{}
	for _, pair := range environ {
		key, v, _ := strings.Cut(pair, "=")
		env[key] = v
	}
	q.token = env[string(protocol.Replay)]
	// A line with replay variables or a token replays one history, and a
	// line without them reruns the tests its pattern selects (index.mjs
	// lines 155 to 184).
	var set []string
	for key := range env {
		p, ok := strings.CutSuffix(key, "_"+string(protocol.Property))
		_, seed := env[p+"_"+string(protocol.Seed)]
		if _, path := env[p+"_"+string(protocol.Path)]; ok && seed && path {
			set = append(set, p)
		}
	}
	slices.Sort(set)
	if q.prefix == "" && len(set) > 1 {
		return q, fmt.Errorf("replay variables are set under %s: name one with --env-prefix", strings.Join(set, " and "))
	}
	replaying := q.prefix != "" || len(set) > 0 || q.token != ""
	if replaying && q.prefix == "" {
		q.prefix = protocol.DefaultPrefix
		if len(set) == 1 {
			q.prefix = set[0]
		}
	}
	channels := []string{q.prefix + "_" + string(protocol.ReplayWitness), q.prefix + "_" + string(protocol.ReplayWitnessMode)}
	q.env = slices.DeleteFunc(environ, func(pair string) bool {
		key, _, _ := strings.Cut(pair, "=")
		return slices.Contains(protocol.Tools, protocol.Tool(key)) || slices.Contains(channels, key)
	})
	q.env = append(q.env, string(protocol.TargetFile)+"="+q.target)
	if !replaying {
		return q, nil
	}
	q.env = append(q.env, string(protocol.RunningPrefix)+"="+q.prefix)
	for _, t := range protocol.Tools {
		delete(env, string(t))
	}
	if q.token != "" {
		q.env = append(q.env, string(protocol.Replay)+"="+q.token)
		env[string(protocol.Replay)] = q.token
	}
	cfg, err := goracle.Config{EnvPrefix: q.prefix}.Parse(env)
	if err != nil {
		return q, err
	}
	if q.token != "" {
		tok, err := evidence.ParseToken(q.token)
		if err != nil {
			return q, err
		}
		q.want = &witness{Property: tok.Property, Seed: tok.Seed, Path: tok.Path, Test: tok.Test, Unit: tok.Unit}
		return q, nil
	}
	r := cfg.Replay()
	if r.Path == "" {
		name := func(k protocol.Key) string { return q.prefix + "_" + string(k) }
		return q, fmt.Errorf("set %s, %s and %s", name(protocol.Seed), name(protocol.Path), name(protocol.Property))
	}
	q.want = &witness{Property: r.Property, Seed: r.Seed, Path: r.Path}
	return q, nil
}

// locate finds file from the root that printed names are relative to,
// then from the working directory, where a typed name may start. An
// absolute file is taken as it is.
func locate(file string) (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	paths := []string{file}
	if !filepath.IsAbs(file) {
		paths = []string{filepath.Join(evidence.Root(wd), file), filepath.Join(wd, file)}
	}
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path, nil
		}
	}
	return "", fmt.Errorf("name an existing test file to replay, not %s\n\n%s", file, replayUsage)
}

// run runs go test -json in the file's package, prints the output of its
// events, and returns the exit code that its verdict line gives.
func (q replay) run(ctx context.Context, stdout, stderr io.Writer) (int, error) {
	args := append([]string{"test", "-count=1", "-json"}, q.args...)
	if q.pattern != "" {
		args = append(args, "-run", q.pattern)
	}
	cmd := exec.CommandContext(ctx, "go", append(args, ".")...)
	// Go names the directory by PWD when PWD is that directory, so a
	// package reached through a symbolic link keeps the name the line gave.
	cmd.Dir = filepath.Dir(q.path)
	cmd.Env = append(q.env, "PWD="+cmd.Dir)
	channel := ""
	if q.want != nil {
		dir, err := os.MkdirTemp("", "goracle-replay-")
		if err != nil {
			return 0, err
		}
		defer os.RemoveAll(dir)
		channel = filepath.Join(dir, "witness.jsonl")
		cmd.Env = append(cmd.Env, q.prefix+"_"+string(protocol.ReplayWitness)+"="+channel)
	}
	events := &testEvents{out: stdout, results: map[string]string{}, marked: map[string]bool{}}
	cmd.Stdout, cmd.Stderr = events, stderr
	cmd.WaitDelay = 2 * time.Second
	supervise(cmd)
	err := cmd.Run()
	reap(cmd)
	events.line(events.partial)
	status := 0
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return 0, err
		}
		status = exit.ExitCode()
	}
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	failing := max(status, 1)
	say := func(format string, args ...any) { fmt.Fprintf(stdout, "goracle replay: "+format+"\n", args...) }
	if q.want == nil {
		ran, failed, err := q.ran(events.results, events.marked)
		if err != nil {
			return 0, err
		}
		tests := counted(ran, "test")
		switch {
		case ran == 0:
			say("never ran: no test in %s matched the pattern, so the rerun proves nothing. Check the file and the -run pattern against the failure's Rerun line.", q.file)
			return failing, nil
		case len(failed) > 0:
			say("failed: %d of %s in %s: %s", len(failed), tests, q.file, strings.Join(failed, "; "))
			return failing, nil
		case status != 0:
			say("ran %s in %s, but go test exited %d", tests, q.file, status)
			return status, nil
		}
		say("passed: %s in %s", tests, q.file)
		return 0, nil
	}
	reached, failed, err := q.witnessed(channel)
	if err != nil {
		return 0, err
	}
	w := q.want
	where := q.file
	if w.Seed != nil {
		where += fmt.Sprintf(", seed %d", *w.Seed)
	}
	if w.Path != "" {
		where += ", path " + w.Path
	}
	if w.Unit != "" {
		where += ", unit " + w.Unit
	}
	switch {
	case !reached:
		say("never ran: %s in %s. No test recorded a run of this property at this seed and path in that file, so the replay proves nothing. Check that the id and the file are the failure's line's, and that the package configures the prefix %s.", w.Property, where, q.prefix)
		return failing, nil
	case failed:
		say("property failed: %s in %s", w.Property, where)
		return failing, nil
	case status != 0:
		say("ran %s in %s, but go test exited %d", w.Property, where, status)
		return status, nil
	}
	say("passed: %s in %s", w.Property, where)
	return 0, nil
}

// ran reads a rerun's results: the tests at the pattern's depth, as
// upstream counts the tests of the file Vitest reports (index.mjs lines 318
// to 363). A test is the file's when the file declares its top-level test,
// or when the runner marked it, which it does only for the target file's
// declarations and units. Parents and skips never count, and a test that
// started and did not finish failed.
func (q replay) ran(results map[string]string, marked map[string]bool) (int, []string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), q.path, nil, parser.SkipObjectResolution)
	if err != nil {
		return 0, nil, err
	}
	declared := map[string]bool{}
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil {
			declared[fn.Name.Name] = true
		}
	}
	depth := strings.Count(q.pattern, "/")
	ran, failed := 0, []string(nil)
	for _, test := range slices.Sorted(maps.Keys(results)) {
		root, _, _ := strings.Cut(test, "/")
		if result := results[test]; strings.Count(test, "/") == depth && (declared[root] || marked[test]) && result != "skip" {
			ran++
			if result == "fail" {
				failed = append(failed, test)
			}
			if result == "run" {
				failed = append(failed, test+" (did not finish)")
			}
		}
	}
	return ran, failed, nil
}

// witnessed reads the witness channel: whether a line matches the
// selection, and whether a matching line failed (index.mjs lines 398 to
// 422). Under a token the line must also name its unit, and its test must
// be the unit's subtest of the ID's subtest of the token's test, the one
// that called Run.
func (q replay) witnessed(channel string) (reached, failed bool, err error) {
	b, err := os.ReadFile(channel)
	if errors.Is(err, os.ErrNotExist) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	want := q.want
	parent := func(test string) string { return test[:max(strings.LastIndexByte(test, '/'), 0)] }
	for line := range bytes.Lines(b) {
		var w witness
		if err := json.Unmarshal(line, &w); err != nil {
			return false, false, fmt.Errorf("%s: %w", channel, err)
		}
		same := w.Property == want.Property && w.Path == want.Path && w.NumRuns > 0 && w.File == q.target &&
			(w.Seed == nil) == (want.Seed == nil) && (w.Seed == nil || *w.Seed == *want.Seed) &&
			(q.token == "" || parent(parent(w.Test)) == want.Test && w.Unit == want.Unit)
		if same {
			reached, failed = true, failed || w.Failed
		}
	}
	return reached, failed, nil
}

// testEvents reads go test -json output as it arrives: it prints the
// output each event carries, keeps how far each test got, and which tests
// the runner marked as the target file's.
type testEvents struct {
	out     io.Writer
	partial []byte
	results map[string]string
	marked  map[string]bool
}

func (e *testEvents) Write(p []byte) (int, error) {
	e.partial = append(e.partial, p...)
	for {
		i := bytes.IndexByte(e.partial, '\n')
		if i < 0 {
			return len(p), nil
		}
		e.line(e.partial[:i+1])
		e.partial = e.partial[i+1:]
	}
}

// line handles one line of output. A line that is no event prints as is.
func (e *testEvents) line(b []byte) {
	if len(b) == 0 {
		return
	}
	var ev struct{ Action, Test, Output, Key string }
	if json.Unmarshal(b, &ev) != nil {
		e.out.Write(b)
		return
	}
	switch ev.Action {
	case "output", "build-output":
		io.WriteString(e.out, ev.Output)
	case "run", "pass", "fail", "skip":
		if ev.Test != "" {
			e.results[ev.Test] = ev.Action
		}
	case "attr":
		if ev.Key == string(protocol.TargetFile) {
			e.marked[ev.Test] = true
		}
	}
}

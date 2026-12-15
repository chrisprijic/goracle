// Package bugsearch is the bug-search benchmark runner: sealed library
// snapshots, answer-key checks, and which known bugs a Go oracle catches.
package bugsearch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// Help is the usage text.
const Help = `usage: goracle bug-search <command> [options]

commands
  snapshot NAME... [--force]
                      clone the manifest url, archive the cutoff into snap/, run the setup, seal it;
                      --force rebuilds a snapshot that exists
  verify NAME...      check a repo's key: each repro reports its bug on the snapshot and on fix^, not on fix
  prefix NAME --oracle DIR [--seed N] [--judge claude|cache-only|none] [--placebo] [--quiet] [--timeout-s S]
                      which of NAME's known bugs the Go oracle files (*_oracle_test.go) under DIR catch

options
  --bench DIR   manifests, such as packages/bug-search/bench in a TanStack/oracles checkout
  --cache DIR   runtime state (also BUG_SEARCH_CACHE; default $XDG_CACHE_HOME/bug-search or ~/.cache/bug-search)
  --keys DIR    the private answer keys (also BUG_SEARCH_KEYS; default ~/.local/share/bug-search/keys)
`

// flagKind says whether an option takes a value.
type flagKind int

const (
	boolFlag flagKind = iota
	stringFlag
)

var commonFlags = map[string]flagKind{"bench": stringFlag, "cache": stringFlag, "keys": stringFlag, "help": boolFlag}

// commands lists each command's own options: any other is an unknown option.
var commands = map[string]map[string]flagKind{
	"snapshot": with(commonFlags, map[string]flagKind{"force": boolFlag}),
	"verify":   commonFlags,
	"prefix": with(commonFlags, map[string]flagKind{"oracle": stringFlag, "seed": stringFlag, "judge": stringFlag,
		"timeout-s": stringFlag, "placebo": boolFlag, "quiet": boolFlag}),
}

func with(a, b map[string]flagKind) map[string]flagKind {
	out := maps.Clone(a)
	maps.Copy(out, b)
	return out
}

// parsedArgs is a command line: string values, booleans set, and positionals.
type parsedArgs struct {
	values     map[string]string
	set        map[string]bool
	positional []string
}

// parseArgs reads args strictly: unknown options, a value on a boolean, and a
// missing or dash-led value (write --opt=-x) are errors.
func parseArgs(cmd string, args []string) (parsedArgs, error) {
	spec := commands[cmd]
	p := parsedArgs{values: map[string]string{}, set: map[string]bool{}}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			p.positional = append(p.positional, args[i+1:]...)
			return p, nil
		case a == "-h":
			p.set["help"] = true
		case strings.HasPrefix(a, "--"):
			name, value, hasValue := strings.Cut(a[2:], "=")
			kind, ok := spec[name]
			switch {
			case !ok:
				return p, fmt.Errorf("unknown option --%s for %s", name, cmd)
			case kind == boolFlag && hasValue:
				return p, fmt.Errorf("option --%s takes no value", name)
			case kind == boolFlag:
				p.set[name] = true
			case hasValue:
				p.values[name] = value
			case i+1 >= len(args) || strings.HasPrefix(args[i+1], "-"):
				return p, fmt.Errorf("option --%s needs a value (write --%s=<value> for one that starts with -)", name, name)
			default:
				i++
				p.values[name] = args[i]
			}
		case strings.HasPrefix(a, "-") && a != "-":
			return p, fmt.Errorf("unknown option %s for %s", a, cmd)
		default:
			p.positional = append(p.positional, a)
		}
	}
	return p, nil
}

// parseSeed reads a campaign seed: any 64-bit integer, as the framework reads GORACLE_SEED.
func parseSeed(s string, given bool) (uint64, error) {
	if !given {
		return 1, nil
	}
	if n, err := strconv.ParseUint(s, 10, 64); err == nil {
		return n, nil
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return uint64(n), nil
	}
	return 0, fmt.Errorf("--seed must be a 64-bit integer, got %s", s)
}

func parsePositive(s string, given bool, flag string, fallback float64) (float64, error) {
	if !given {
		return fallback, nil
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || n <= 0 || math.IsInf(n, 0) || math.IsNaN(n) {
		return 0, fmt.Errorf("%s must be a positive number, got %s", flag, s)
	}
	return n, nil
}

func judgeOf(name string, given bool) (Judge, error) {
	switch {
	case !given || name == "claude":
		return ClaudeJudge{Bin: "claude", Timeout: JudgeTimeout}, nil
	case name == "cache-only":
		return CacheOnlyJudge{}, nil
	case name == "none":
		return nil, nil
	}
	return nil, fmt.Errorf("--judge must be claude, cache-only or none, got %s", name)
}

var jsOracleFile = regexp.MustCompile(`\.oracle\.property\.test\.[cm]?[jt]s$`)

func isOracleFile(p string) bool {
	base := filepath.Base(p)
	return strings.HasSuffix(base, "_oracle_test.go") && !strings.HasPrefix(base, "_") && !strings.HasPrefix(base, ".")
}

// filesIn is every file under root outside node_modules and .git folders, slash-relative, sorted.
func filesIn(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != root && (d.Name() == "node_modules" || d.Name() == ".git") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	slices.Sort(out)
	return out, err
}

// interrupted is the cause of a run a signal stopped: the exit code a shell
// gives for that signal.
type interrupted struct{ code int }

func (i interrupted) Error() string { return fmt.Sprintf("interrupted (exit %d)", i.code) }

// onSignal ends ctx at the first SIGINT or SIGTERM, with an interrupted
// cause. A second signal is not caught, so it ends the runner at once.
func onSignal(ctx context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	go func() {
		select {
		case sig := <-ch:
			signal.Stop(ch)
			if sig == os.Interrupt {
				cancel(interrupted{130})
			} else {
				cancel(interrupted{143})
			}
		case <-ctx.Done():
		}
	}()
	return ctx, func() { signal.Stop(ch); cancel(nil) }
}

// Main runs one command line and returns its exit code: 0, 1 when a command
// fails or verify finds a failing bug, 2 for no or an unknown command, and
// 130 or 143 when SIGINT or SIGTERM stopped it. A stop kills every command it
// runs and removes its locks and scratch folders first.
func Main(argv []string, stdout, stderr io.Writer, env Env) int {
	if len(argv) == 0 || argv[0] == "help" || argv[0] == "--help" || argv[0] == "-h" {
		fmt.Fprint(stdout, Help)
		if len(argv) == 0 {
			return 2
		}
		return 0
	}
	if _, ok := commands[argv[0]]; !ok {
		fmt.Fprintf(stderr, "unknown command %q\n\n%s\n", argv[0], Help)
		return 2
	}
	ctx, stop := onSignal(context.Background())
	defer stop()
	// A stopped run prints nothing more, as upstream exits from its signal
	// handler (proc.ts:85-89), so no success line follows a stop.
	printer := func(w io.Writer) func(string) {
		return func(s string) {
			if ctx.Err() == nil {
				fmt.Fprintln(w, s)
			}
		}
	}
	say, log := printer(stdout), printer(stderr)
	code, err := run(ctx, argv[0], argv[1:], stdout, say, log, env)
	if sig, ok := errors.AsType[interrupted](context.Cause(ctx)); ok {
		return sig.code
	}
	if err != nil {
		log("bug-search: " + err.Error())
		return 1
	}
	return code
}

func run(ctx context.Context, cmd string, args []string, stdout io.Writer, say, log func(string), env Env) (int, error) {
	p, err := parseArgs(cmd, args)
	if err != nil {
		return 1, err
	}
	if p.set["help"] {
		fmt.Fprint(stdout, Help)
		return 0, nil
	}
	if errPlatform != nil {
		return 1, errPlatform
	}
	if len(p.positional) == 0 {
		return 1, fmt.Errorf("%s takes repo names", cmd)
	}
	cache, err := CacheDir(p.values["cache"], env)
	if err != nil {
		return 1, err
	}
	keys, err := KeysDir(p.values["keys"], env)
	if err != nil {
		return 1, err
	}
	if p.values["bench"] == "" {
		return 1, errors.New("no bench folder: pass --bench DIR, such as packages/bug-search/bench in a checkout of https://github.com/TanStack/oracles")
	}
	benchDir, err := filepath.Abs(p.values["bench"])
	if err != nil {
		return 1, err
	}
	bench := LoadBench(benchDir, keys, cache)
	var repos []*Repo
	for _, name := range p.positional {
		r, err := bench.Repo(name)
		if err != nil {
			return 1, err
		}
		repos = append(repos, r)
	}
	trees := &TreeCache{Root: filepath.Join(cache, "trees"), Env: env, Log: log}
	switch cmd {
	case "snapshot":
		for _, r := range repos {
			status, err := Snapshot(ctx, r, SnapshotOptions{Cache: cache, Force: p.set["force"], Env: env, Log: log})
			if err != nil {
				return 1, err
			}
			say(fmt.Sprintf("%s: %s (%s)", r.Name, status, r.Snap))
		}
		return 0, nil
	case "verify":
		return verifyCommand(ctx, repos, cache, trees, say, log, env)
	}
	return prefixCommand(ctx, p, repos, cache, trees, say, log, env)
}

func verifyCommand(ctx context.Context, repos []*Repo, cache string, trees *TreeCache, say, log func(string), env Env) (int, error) {
	knobs, err := KnobsFromEnv(env)
	if err != nil {
		return 1, err
	}
	runner, err := NewReproRunner(ReproTimeout, "node", filepath.Join(cache, "tmp", "repro"))
	if err != nil {
		return 1, err
	}
	bad := 0
	for _, r := range repos {
		if len(repos) > 1 {
			say("# " + r.Name)
		}
		rep, err := Verify(ctx, r, VerifyOptions{Trees: trees, RunRepro: runner, Parallel: knobs.ReproProcs, Warn: log})
		if err != nil {
			return 1, err
		}
		for _, l := range rep.Lines {
			say(l)
		}
		bad += rep.Bad
	}
	if bad > 0 {
		return 1, nil
	}
	return 0, nil
}

// prefixCommand refuses every bad input before any tree, oracle run or judge call.
func prefixCommand(ctx context.Context, p parsedArgs, repos []*Repo, cache string, trees *TreeCache, say, log func(string), env Env) (int, error) {
	oracle, hasOracle := p.values["oracle"]
	if len(repos) != 1 || !hasOracle || oracle == "" {
		return 1, errors.New("prefix takes one repo name and --oracle DIR")
	}
	repo := repos[0]
	if err := assertQuietAllowed(p.set["quiet"], repo.Split); err != nil {
		return 1, err
	}
	seedText, hasSeed := p.values["seed"]
	seed, err := parseSeed(seedText, hasSeed)
	if err != nil {
		return 1, err
	}
	limitText, hasLimit := p.values["timeout-s"]
	limit, err := parsePositive(limitText, hasLimit, "--timeout-s", 60)
	if err != nil {
		return 1, err
	}
	judgeName, hasJudge := p.values["judge"]
	judge, err := judgeOf(judgeName, hasJudge)
	if err != nil {
		return 1, err
	}
	knobs, err := KnobsFromEnv(env)
	if err != nil {
		return 1, err
	}
	framework, err := FrameworkDir(ctx, env)
	if err != nil {
		return 1, err
	}
	root, err := filepath.Abs(oracle)
	if err != nil {
		return 1, err
	}
	staged, err := filesIn(root)
	if err != nil {
		return 1, err
	}
	oracleFiles := slices.DeleteFunc(slices.Clone(staged), func(f string) bool { return !isOracleFile(f) })
	if len(oracleFiles) == 0 {
		msg := fmt.Sprintf("no *_oracle_test.go file under %s", root)
		if slices.ContainsFunc(staged, jsOracleFile.MatchString) {
			msg += " (its JavaScript oracle files need the upstream vitest runner)"
		}
		return 1, errors.New(msg)
	}
	res, err := Prefix(ctx, PrefixOptions{
		Repo: repo, OracleRoot: root, OracleFiles: oracleFiles, StagedFiles: staged, Trees: trees,
		Judge: judge, JudgeOptions: JudgeOptions{BatchSize: JudgeBatch, Parallel: knobs.JudgeParallel, Attempts: JudgeAttempts},
		Placebo: p.set["placebo"], Seed: seed, TestLimit: limitOf(limit),
		CacheRoot: filepath.Join(cache, "prefix"), Framework: framework, Warn: log,
	})
	if err != nil {
		return 1, err
	}
	for _, l := range reportLines(res.Score, p.set["quiet"], res.Lines) {
		say(l)
	}
	for _, u := range res.Unusable {
		say(fmt.Sprintf("unusable %s: %s", u.ID, u.Reason))
	}
	return 0, nil
}

// OSEnv reads the process environment.
func OSEnv(name string) string { return os.Getenv(name) }

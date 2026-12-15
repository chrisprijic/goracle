package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/internal/protocol"
)

// A replay is what goracle replay runs: a test file and the -run pattern,
// and for a replay of one history its witness, from -case or from the
// replay variables under prefix.
type replay struct {
	token, prefix, pkg, file, pattern string
	witness                           *evidence.Witness // nil for a rerun
}

const replayUsage = `Usage of goracle replay:
  goracle replay [-package DIR] -case TOKEN
  <P>_SEED=<n> <P>_PATH=<path> <P>_PROPERTY=<id> [<P>_UNIT=<unit>] goracle replay [-env-prefix P] [-run PATTERN] FILE_test.go
  goracle replay [-run PATTERN] FILE_test.go

Runs the line that a failing property prints, and exits 0 only when the run
recorded a completed, passing run of that property, seed and path in that
file. Without replay variables it reruns the tests of the file that -run
selects, and exits 0 only when at least one ran and all passed. A replay
that cannot start exits 2.`

// runReplay is the goracle replay command, as upstream's oracle-replay
// judges a run (oracle-replay/index.mjs). A refusal prints
// "goracle replay: <why>" on stderr and exits 2. A signal ends go test and
// exits 128 plus its number. Otherwise the last line says what ran.
func runReplay(argv []string, stdout, stderr io.Writer) int {
	q, err := parseReplay(argv)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(stderr, replayUsage)
		return 0
	}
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
	code, err := q.run(ctx, stdout)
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

func parseReplay(argv []string) (replay, error) {
	flags := flag.NewFlagSet("goracle replay", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var q replay
	flags.StringVar(&q.token, "case", "", "saved replay token")
	flags.StringVar(&q.pkg, "package", ".", "package directory for a token replay")
	flags.StringVar(&q.prefix, "env-prefix", "", "prefix of the replay variables")
	flags.StringVar(&q.pattern, "run", "^Test", "go test -run pattern")
	flags.StringVar(&q.pattern, "t", "^Test", "alias for -run")
	var args []string
	for _, arg := range argv {
		if strings.HasSuffix(arg, "_test.go") && !strings.HasPrefix(arg, "-") && q.file == "" {
			q.file = arg
		} else {
			args = append(args, arg)
		}
	}
	if err := flags.Parse(args); err != nil {
		return q, err
	}
	if flags.NArg() != 0 {
		return q, fmt.Errorf("unknown argument %q\n\n%s", flags.Arg(0), replayUsage)
	}
	if q.token != "" {
		if q.file != "" {
			return q, errors.New("choose -case or a test file, not both")
		}
		w, err := evidence.Decode(q.token)
		if err != nil {
			return q, fmt.Errorf("-case holds no replay token: %v", err)
		}
		q.witness, q.pattern, q.file = &w, evidence.Pattern(w.Test), filepath.Join(q.pkg, w.File)
		return q, nil
	}
	if q.file == "" {
		return q, fmt.Errorf("name an existing test file to replay\n\n%s", replayUsage)
	}
	if info, err := os.Stat(q.file); err != nil || info.IsDir() {
		return q, fmt.Errorf("name an existing test file to replay, not %s\n\n%s", q.file, replayUsage)
	}
	env := map[string]string{}
	for _, pair := range os.Environ() {
		key, v, _ := strings.Cut(pair, "=")
		env[key] = v
	}
	// A line with replay variables replays one history, and a line without
	// them reruns the tests that its pattern selects.
	if q.prefix == "" {
		var set []string
		for key := range env {
			prefix, ok := strings.CutSuffix(key, "_"+string(protocol.Property))
			_, seed := env[replayName(prefix, protocol.Seed)]
			if _, path := env[replayName(prefix, protocol.Path)]; ok && seed && path {
				set = append(set, prefix)
			}
		}
		switch len(set) {
		case 0:
			return q, nil
		case 1:
			q.prefix = set[0]
		default:
			return q, fmt.Errorf("replay variables are set under %s: name one with -env-prefix", strings.Join(set, " and "))
		}
	}
	cfg, err := (goracle.Config{EnvPrefix: q.prefix}).Parse(env)
	if err != nil {
		return q, err
	}
	if cfg.Path == "" || cfg.Seed == nil || cfg.Property == "" {
		return q, fmt.Errorf("set %s, %s and %s", replayName(q.prefix, protocol.Seed), replayName(q.prefix, protocol.Path), replayName(q.prefix, protocol.Property))
	}
	q.witness = &evidence.Witness{File: filepath.Base(q.file), Seed: *cfg.Seed, Property: cfg.Property, Unit: cfg.Unit, Path: cfg.Path}
	return q, nil
}

var rootResult = regexp.MustCompile(`(?m)^--- (PASS|FAIL): (\S+) `)

// run runs go test in the file's package and returns the exit code its
// verdict line gives.
func (q replay) run(ctx context.Context, stdout io.Writer) (int, error) {
	dir, err := os.MkdirTemp("", "goracle-replay-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(dir)
	cmd := exec.CommandContext(ctx, "go", "test", "-v", "-count=1", "-run", q.pattern, ".")
	cmd.Dir = filepath.Dir(q.file)
	if q.witness != nil {
		cmd.Env = append(os.Environ(),
			string(protocol.EvidenceDir)+"="+dir,
			string(protocol.Replay)+"="+q.token,
			string(protocol.Manifest)+"=",
			string(protocol.TargetFile)+"="+q.witness.File,
			string(protocol.RunningPrefix)+"="+q.prefix)
	}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = io.MultiWriter(stdout, &out), io.MultiWriter(stdout, &out)
	cmd.WaitDelay = 2 * time.Second
	supervise(cmd)
	status := 0
	err = cmd.Run()
	reap(cmd)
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
	failing := func() int { return max(status, 1) }
	say := func(format string, args ...any) { fmt.Fprintf(stdout, "goracle replay: "+format+"\n", args...) }
	if q.witness == nil {
		// A rerun: the root tests that the file declares and that ran.
		declared := map[string]bool{}
		f, err := parser.ParseFile(token.NewFileSet(), q.file, nil, parser.SkipObjectResolution)
		if err != nil {
			return 0, err
		}
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil {
				declared[fn.Name.Name] = true
			}
		}
		ran, failed := 0, []string{}
		for _, m := range rootResult.FindAllSubmatch(out.Bytes(), -1) {
			if name := string(m[2]); declared[name] {
				ran++
				if string(m[1]) == "FAIL" {
					failed = append(failed, name)
				}
			}
		}
		tests := counted(ran, "test")
		switch {
		case ran == 0:
			say("never ran: no test in %s matched the pattern, so the rerun proves nothing. Check the file and the -run pattern against the failure's line.", q.file)
			return failing(), nil
		case len(failed) > 0:
			say("failed: %d of %s in %s: %s", len(failed), tests, q.file, strings.Join(failed, "; "))
			return failing(), nil
		case status != 0:
			say("ran %s in %s, but go test exited %d", tests, q.file, status)
			return status, nil
		}
		say("passed: %s in %s", tests, q.file)
		return 0, nil
	}
	records, err := evidence.Read(dir)
	if err != nil {
		return 0, err
	}
	w := q.witness
	reached, failed := 0, false
	for _, r := range records {
		if r.Histories == 0 || r.Route != evidence.FixedHistory || r.Property != w.Property || r.File != w.File {
			continue
		}
		if w.Test != "" && w.Test != r.Test || w.Unit != "" && w.Unit != r.Unit || q.token == "" && (w.Seed != r.Seed || w.Path != r.Path) {
			continue
		}
		reached++
		failed = failed || r.Kind != ""
	}
	where := fmt.Sprintf("%s, seed %d, path %s", q.file, w.Seed, w.Path)
	switch {
	case reached == 0:
		say("never ran: %s in %s. No test recorded a run of this property at this seed and path in that file, so the replay proves nothing. Check that the id and the file are the failure's line's, and that the package configures the prefix %s.", w.Property, where, cmp.Or(q.prefix, protocol.DefaultPrefix))
		return failing(), nil
	case failed:
		say("property failed: %s in %s", w.Property, where)
		return failing(), nil
	case status != 0:
		say("ran %s in %s, but go test exited %d", w.Property, where, status)
		return status, nil
	}
	say("passed: %s in %s", w.Property, where)
	return 0, nil
}

package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/internal/evidence"
)

type request struct{ token, prefix, pkg, file, pattern string }

func runReplay(argv []string) int {
	flags := flag.NewFlagSet("goracle replay", flag.ContinueOnError)
	var q request
	flags.StringVar(&q.token, "case", "", "saved replay token")
	flags.StringVar(&q.pkg, "package", ".", "package directory for a token replay")
	flags.StringVar(&q.prefix, "env-prefix", "", "prefix for seed, path, property and unit")
	flags.StringVar(&q.pattern, "run", "^Test", "Go test name filter for file replay")
	flags.StringVar(&q.pattern, "t", "^Test", "alias for --run")
	var args []string
	for _, arg := range argv {
		if strings.HasSuffix(arg, "_test.go") && !strings.HasPrefix(arg, "-") && q.file == "" {
			q.file = arg
		} else {
			args = append(args, arg)
		}
	}
	if err := flags.Parse(args); err == flag.ErrHelp {
		return 0
	} else if err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		flags.Usage()
		return 2
	}
	if err := q.run(); err != nil {
		fmt.Fprintln(os.Stderr, "goracle replay:", err)
		return 1
	}
	return 0
}

func (q *request) selection() (evidence.Witness, error) {
	if q.token != "" {
		if q.file != "" {
			return evidence.Witness{}, fmt.Errorf("choose a token or a test file")
		}
		w, err := evidence.Decode(q.token)
		q.pattern = evidence.Pattern(w.Test)
		return w, err
	}
	var w evidence.Witness
	if q.file == "" {
		return w, fmt.Errorf("supply -case or a Go test file")
	}
	file, err := filepath.Abs(q.file)
	if err != nil {
		return w, err
	}
	if _, err := os.Stat(file); err != nil {
		return w, err
	}
	q.pkg, w.File = filepath.Dir(file), filepath.Base(file)
	env := map[string]string{}
	for _, pair := range os.Environ() {
		key, v, _ := strings.Cut(pair, "=")
		env[key] = v
	}
	if q.prefix == "" {
		for key := range env {
			prefix, ok := strings.CutSuffix(key, "_PROPERTY")
			if ok && env[prefix+"_PATH"] != "" {
				if q.prefix != "" {
					return w, fmt.Errorf("multiple replay prefixes, use --env-prefix")
				}
				q.prefix = prefix
			}
		}
	}
	cfg, err := (goracle.Config{EnvPrefix: q.prefix}).Parse(env)
	if err != nil {
		return w, err
	}
	if cfg.Path == "" {
		return w, fmt.Errorf("a file replay requires SEED, PATH and PROPERTY")
	}
	w.Seed, w.Property, w.Unit, w.Path = *cfg.Seed, cfg.Property, cfg.Unit, cfg.Path
	return w, nil
}

func (q request) run() error {
	w, err := q.selection()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dir, err := os.MkdirTemp("", "oracle-replay-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	cmd := exec.CommandContext(ctx, "go", "test", "-v", "-count=1", "-run", q.pattern, ".")
	supervise(cmd)
	cmd.Dir = q.pkg
	cmd.Env = append(os.Environ(), evidence.Dir+"="+dir, evidence.Replay+"="+q.token, "ORACLE_MANIFEST=", "ORACLE_TARGET_FILE="+w.File, "ORACLE_RUNNING_PREFIX="+q.prefix)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	records, err := evidence.Read(dir)
	if err != nil {
		return err
	}
	matches := 0
	for _, r := range records {
		if r.Kind != "" || r.Histories != 1 || r.Route != evidence.FixedHistory {
			continue
		}
		if w.Test != "" && w.Test != r.Test || w.Unit != "" && w.Unit != r.Unit || w.Property != r.Property || w.File != r.File {
			continue
		}
		if q.token == "" && (w.Seed != r.Seed || w.Path != r.Path) {
			continue
		}
		matches++
	}
	if matches == 0 {
		return fmt.Errorf("%s %s never ran", w.Test, w.Property)
	}
	if matches != 1 || len(records) != 1 {
		return fmt.Errorf("expected a single witness, got %d", len(records))
	}
	return nil
}

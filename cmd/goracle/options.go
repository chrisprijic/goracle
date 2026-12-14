package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type options struct {
	pkg, out, mutants, gapsOf, diffBase, prefix, pool, config          string
	sources, only, inputs                                              []string
	seed                                                               uint64
	timeout, hang                                                      time.Duration
	sample, contexts                                                   int
	audit                                                              float64
	explicitSeed, noStore, ordinary, daemon, stop, failOnGaps, retired bool
}

func parse(args []string, w io.Writer) (options, error) {
	var o options
	flags := flag.NewFlagSet("goracle gaps", flag.ContinueOnError)
	flags.SetOutput(w)
	flags.Usage = func() {
		fmt.Fprintln(w, "Usage: goracle gaps --package DIR --source NAME.go[,OTHER.go] [options]")
		fmt.Fprintln(w, "Each --mutants JSON file contains one object or an array of objects.")
		fmt.Fprintln(w, `Example: {"id":"tie","source":"limit.go","find":"n > 0","replace":"n >= 0","author":"team","intent":"accept zero"}`)
		flags.PrintDefaults()
	}
	var src, seed string
	var timeout, hang, first, mutant int
	flags.StringVar(&o.pkg, "package", ".", "Go package directory")
	flags.StringVar(&src, "source", "", "comma-separated source files relative to --package")
	flags.StringVar(&o.out, "out", "", "new report directory, default in the OS temporary directory")
	flags.StringVar(&o.mutants, "mutants", "", "directory of authored JSON mutants")
	flags.StringVar(&o.prefix, "env-prefix", "GORACLE", "campaign environment prefix")
	flags.StringVar(&o.config, "config", "", "JSON configuration file relative to --package")
	flags.StringVar(&o.pool, "pool", "threads", "threads or forks for the worker pool")
	flags.StringVar(&seed, "seed", "1", "seed used by every copy")
	flags.Func("only", "mutation IDs or one stable key, repeatable", func(s string) error {
		if strings.Contains(s, "#") {
			o.only = append(o.only, s)
		} else {
			o.only = append(o.only, strings.Split(s, ",")...)
		}
		return nil
	})
	flags.StringVar(&o.gapsOf, "gaps-of", "", "select gap keys from this prior report directory")
	flags.StringVar(&o.diffBase, "diff-base", "", "select lines changed since a Git commit")
	flags.IntVar(&o.sample, "sample", 0, "deterministic sample size per source")
	flags.IntVar(&o.contexts, "contexts", min(16, max(2, runtime.GOMAXPROCS(0)-2)), "maximum concurrent mutation runs")
	flags.IntVar(&timeout, "test-timeout", 65000, "test timeout in milliseconds")
	flags.IntVar(&hang, "hang-limit", 60000, "backstop base in milliseconds")
	flags.IntVar(&first, "first-limit", 0, "retired")
	flags.IntVar(&mutant, "mutant-limit", 0, "retired")
	flags.DurationVar(&o.timeout, "timeout", 0, "test timeout as a Go duration")
	flags.Float64Var(&o.audit, "audit-reuse", 0, "fraction of cache hits to rerun (0,1]")
	flags.BoolVar(&o.daemon, "daemon", false, "start or reuse the package daemon")
	flags.BoolVar(&o.stop, "stop-daemon", false, "stop the package daemon")
	flags.BoolVar(&o.noStore, "no-store", false, "disable persistent evidence")
	flags.BoolVar(&o.ordinary, "ordinary", false, "check whether ordinary tests catch surviving faults")
	flags.BoolVar(&o.failOnGaps, "fail-on-gaps", false, "exit 1 on gaps or a provisional result")
	if err := flags.Parse(args); err != nil {
		return o, err
	}
	if flags.NArg() != 0 {
		return o, fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	specified := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { specified[f.Name] = true })
	var err error
	if o.pkg, err = filepath.Abs(o.pkg); err != nil {
		return o, err
	}
	if o.pkg, err = filepath.EvalSymlinks(o.pkg); err != nil {
		return o, err
	}
	if o.stop {
		return o, nil
	}
	if o.daemon && o.noStore {
		return o, fmt.Errorf("--daemon conflicts with --no-store")
	}
	for _, path := range []*string{&o.out, &o.gapsOf, &o.mutants} {
		if *path != "" {
			*path, err = filepath.Abs(*path)
			if err != nil {
				return o, err
			}
		}
	}
	if o.config != "" {
		if !filepath.IsLocal(o.config) {
			return o, fmt.Errorf("--config must be relative to the package")
		}
		real, err := filepath.EvalSymlinks(filepath.Join(o.pkg, o.config))
		if err != nil {
			return o, err
		}
		rel, err := filepath.Rel(o.pkg, real)
		if err != nil || !filepath.IsLocal(rel) {
			return o, fmt.Errorf("config must be inside package")
		}
		f, err := os.Open(real)
		if err != nil {
			return o, err
		}
		defer f.Close()
		var cfg struct {
			Sources, Inputs []string
			EnvPrefix       string
		}
		d := json.NewDecoder(f)
		d.DisallowUnknownFields()
		if err := d.Decode(&cfg); err != nil {
			return o, err
		}
		if d.Decode(new(any)) != io.EOF {
			return o, fmt.Errorf("trailing data in config")
		}
		if !specified["source"] {
			src = strings.Join(cfg.Sources, ",")
		}
		if cfg.EnvPrefix != "" && !specified["env-prefix"] {
			o.prefix = cfg.EnvPrefix
		}
		for _, input := range cfg.Inputs {
			if !filepath.IsAbs(input) {
				input = filepath.Join(o.pkg, input)
			}
			o.inputs = append(o.inputs, input)
		}
	}
	if !regexp.MustCompile("^[A-Z][A-Z0-9_]*$").MatchString(o.prefix) {
		return o, fmt.Errorf("invalid --env-prefix")
	}
	if src == "" {
		return o, fmt.Errorf("supply --source names relative to --package")
	}
	for _, s := range strings.Split(src, ",") {
		name := strings.TrimSpace(s)
		if !filepath.IsAbs(name) {
			name = filepath.Join(o.pkg, name)
		}
		path, err := filepath.EvalSymlinks(name)
		if err != nil {
			return o, err
		}
		if filepath.Dir(path) != o.pkg {
			return o, fmt.Errorf("source %q outside Go package", s)
		}
		o.sources = append(o.sources, filepath.Base(path))
	}
	o.explicitSeed = specified["seed"]
	o.seed, err = strconv.ParseUint(seed, 10, 64)
	if strings.HasPrefix(seed, "-") {
		var n int64
		n, err = strconv.ParseInt(seed, 10, 64)
		o.seed = uint64(n)
	}
	if err != nil {
		return o, err
	}
	if !specified["timeout"] {
		o.timeout = time.Duration(timeout) * time.Millisecond
	}
	o.hang = time.Duration(hang) * time.Millisecond
	o.retired = specified["first-limit"] || specified["mutant-limit"]
	if o.timeout <= 0 || o.hang <= 0 || timeout <= 0 || hang <= 0 || o.contexts < 1 || specified["sample"] && o.sample <= 0 || specified["first-limit"] && first < 1 || specified["mutant-limit"] && mutant < 1 {
		return o, fmt.Errorf("limits and counts must be positive")
	}
	if specified["audit-reuse"] && (o.audit <= 0 || o.audit > 1 || math.IsNaN(o.audit)) {
		return o, fmt.Errorf("--audit-reuse must be above 0 and at most 1")
	}
	if o.pool != "forks" && o.pool != "threads" {
		return o, fmt.Errorf("unknown --pool")
	}
	return o, nil
}

func (o options) daemonArgs(args []string) []string {
	out := []string{}
	for _, arg := range args {
		key, _, _ := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if key != "daemon" && key != "stop-daemon" {
			out = append(out, arg)
		}
	}
	return append(out, "--package="+o.pkg, "--out="+o.out, "--mutants="+o.mutants, "--gaps-of="+o.gapsOf)
}

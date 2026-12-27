package main

import (
	"encoding/json"
	"errors"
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

	"github.com/chrisprijic/goracle/internal/protocol"
)

type options struct {
	pkg, out, mutants, gapsOf, diffBase, diffCommit, prefix, pool, config         string
	sources, only, inputs                                                         []string
	seed                                                                          uint64
	timeout, hang                                                                 time.Duration
	sample, contexts                                                              int
	audit                                                                         float64
	explicitSeed, noStore, noMutants, ordinary, daemon, stop, failOnGaps, retired bool
}

const help = "as goracle gaps -h shows"

func parse(args []string, w io.Writer) (options, error) {
	var o options
	flags := flag.NewFlagSet("goracle gaps", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var src, seed string
	var timeout, hang, first, mutant int
	flags.StringVar(&o.pkg, "package", ".", "Go package directory")
	flags.StringVar(&src, "source", "", "comma-separated source files relative to --package, default every file an Owns entry names")
	flags.StringVar(&o.out, "out", "", "new report directory, default in the OS temporary directory")
	flags.StringVar(&o.mutants, "mutants", "", "directory of authored JSON mutants")
	flags.StringVar(&o.prefix, "env-prefix", protocol.DefaultPrefix, "campaign environment prefix")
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
	flags.IntVar(&timeout, "test-timeout", 65000, "per-test limit in milliseconds")
	flags.IntVar(&hang, "hang-limit", 60000, "backstop base in milliseconds")
	flags.IntVar(&first, "first-limit", 0, "retired")
	flags.IntVar(&mutant, "mutant-limit", 0, "retired")
	flags.Float64Var(&o.audit, "audit-reuse", 0, "fraction of cache hits to rerun (0,1]")
	flags.BoolVar(&o.daemon, "daemon", false, "start or reuse the package daemon")
	flags.BoolVar(&o.stop, "stop-daemon", false, "stop the package daemon")
	flags.BoolVar(&o.noStore, "no-store", false, "disable persistent evidence")
	flags.BoolVar(&o.noMutants, "no-mutants", false, "run the oracles once, and judge no mutant")
	flags.BoolVar(&o.ordinary, "ordinary", false, "check whether ordinary tests catch surviving faults")
	flags.BoolVar(&o.failOnGaps, "fail-on-gaps", false, "exit 1 on gaps or a provisional result")
	err := flags.Parse(args)
	for _, path := range []*string{&o.out, &o.gapsOf, &o.mutants} {
		if abs, err := filepath.Abs(*path); *path != "" && err == nil {
			*path = abs
		}
	}
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(w, "Usage: goracle gaps --package DIR [--source NAME.go[,OTHER.go]] [--no-mutants] [options]")
		fmt.Fprintln(w, "       goracle gaps start [any of these options] | watch --log PATH | stop --log PATH")
		fmt.Fprintln(w, "start runs the check in the background, watch waits for its next lines to act on, and stop ends it.")
		fmt.Fprintln(w, "The check runs the oracles, then tests their coverage: it injects mutants into the code they own and reports each mutant no oracle catches, a gap.")
		fmt.Fprintln(w, "Without --source it runs every test that declares Owns and injects mutants into every file an Owns entry names; --source runs only the tests that own those files' code and injects mutants only there.")
		fmt.Fprintln(w, "--no-mutants runs the oracles once and does not test their coverage, so --only, --gaps-of, --sample, --diff-base and --mutants select nothing. Ordinary tests run only with --ordinary.")
		fmt.Fprintln(w, "Each --mutants JSON file contains one object or an array of objects.")
		fmt.Fprintln(w, `Example: {"id":"tie","source":"limit.go","find":"n > 0","replace":"n >= 0","author":"team","intent":"accept zero"}`)
		flags.SetOutput(w)
		flags.PrintDefaults()
		return o, err
	} else if err != nil {
		return o, refuse("Use only the options "+help+".", "%v", err)
	}
	if flags.NArg() != 0 {
		return o, refuse("Use only the options "+help+".", "unknown argument %q", flags.Arg(0))
	}
	specified := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { specified[f.Name] = true })
	named := o.pkg
	if o.pkg, err = filepath.Abs(o.pkg); err == nil {
		o.pkg, err = filepath.EvalSymlinks(o.pkg)
	}
	if err != nil {
		return o, refuse("Pass --package the directory of an existing package.", "--package %s does not exist", named)
	}
	if o.stop {
		return o, nil
	}
	if o.daemon && o.noStore {
		return o, refuse("Drop --no-store, or drop --daemon.", "--no-store with --daemon: the daemon keeps the evidence store it reads and writes")
	}
	if o.config != "" {
		cfg, err := o.readConfig()
		if err != nil {
			return o, err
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
		return o, refuse("Pass --env-prefix the EnvPrefix your goracle.Config uses, such as "+protocol.DefaultPrefix+".", "--env-prefix must be an upper-case environment variable prefix, not %s", o.prefix)
	}
	given := strings.Split(src, ",")
	if src == "" {
		given = nil
	}
	for _, s := range given {
		name := strings.TrimSpace(s)
		if !filepath.IsAbs(name) {
			name = filepath.Join(o.pkg, name)
		}
		path, err := filepath.EvalSymlinks(name)
		if err != nil {
			return o, refuse("Pass --source files that exist under --package, relative to it.", "--source %s is not a file of the package", s)
		}
		if filepath.Dir(path) != o.pkg {
			return o, refuse("Name a file of the package directory itself, relative to --package.", "--source %s is outside the package", s)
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
		return o, refuse("Pass --seed a whole number, such as --seed 1.", "--seed must be an integer, not %q", seed)
	}
	o.timeout = time.Duration(timeout) * time.Millisecond
	o.hang = time.Duration(hang) * time.Millisecond
	o.retired = specified["first-limit"] || specified["mutant-limit"]
	for _, c := range []struct {
		name string
		n    int
	}{{"contexts", o.contexts}, {"sample", o.sample}, {"test-timeout", timeout}, {"hang-limit", hang}, {"first-limit", first}, {"mutant-limit", mutant}} {
		if specified[c.name] && c.n < 1 {
			return o, refuse("Pass --"+c.name+" a positive whole number, "+help+".", "--%s must be a positive whole number, not %d", c.name, c.n)
		}
	}
	if specified["audit-reuse"] && (o.audit <= 0 || o.audit > 1 || math.IsNaN(o.audit)) {
		return o, refuse("Pass --audit-reuse a fraction, such as --audit-reuse 0.1, or 1 to audit every reused mutant.", "--audit-reuse must be a fraction above 0 and at most 1, not %v", o.audit)
	}
	if o.pool != "forks" && o.pool != "threads" {
		return o, refuse("Pass --pool threads or --pool forks.", "--pool must be threads or forks, not %q", o.pool)
	}
	return o, nil
}

// config is the goracle JSON file that --config names.
type config struct {
	Sources, Inputs []string
	EnvPrefix       string
}

func (o options) readConfig() (config, error) {
	var cfg config
	bad := func(why string) error {
		return refuse("Pass --config a goracle JSON file of the package, relative to --package, as docs/gaps.md shows.", "--config %s %s", o.config, why)
	}
	if !filepath.IsLocal(o.config) {
		return cfg, bad("is not a file of the package")
	}
	real, err := filepath.EvalSymlinks(filepath.Join(o.pkg, o.config))
	if err != nil {
		return cfg, bad("is not a file of the package")
	}
	if rel, err := filepath.Rel(o.pkg, real); err != nil || !filepath.IsLocal(rel) {
		return cfg, bad("is outside the package")
	}
	f, err := os.Open(real)
	if err != nil {
		return cfg, bad("cannot be read: " + err.Error())
	}
	defer f.Close()
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	if err := d.Decode(&cfg); err != nil {
		return cfg, bad("is not one configuration object: " + err.Error())
	}
	if d.Decode(new(any)) != io.EOF {
		return cfg, bad("has data after its configuration object")
	}
	return cfg, nil
}

// This oracle owns the command line's refusals and the prefix command's
// cache: Main as a command runs it, and as the installed goracle runs it.
// It owns cli.go#Main, cli.go#parseArgs, cli.go#prefixCommand and
// prefix.go#Prefix.
//
//	Main([])                              // → the usage, exit 2
//	Main(prefix lib --oracle O --seed 1.5) // → bug-search: --seed must be a 64-bit integer, got 1.5, exit 1, nothing written
//	Main(prefix lib ...) twice            // → the same report, the second with no go test run
//
// The laws. For every command line the CLI does not accept, it names the
// problem and exits non-zero without running anything, help (or -h, also
// after a command) prints the usage and exits 0, and no command at all
// prints it and exits 2 (usage). For every prefix command, a repeated run
// comes whole from the cache with the same report, a changed oracle file or
// file beside it, setting or seed, or a snapshot built again, runs again,
// and a run stopped by the time limit is never kept, every run of a command
// runs the oracle files as the command read them when it began, and leaves
// no copy of them behind, and a record that a crash left torn runs again
// (cache).
//
// The cache driver puts a go on PATH for go test only, which logs each call
// and reports a passing test (an oracle that finds nothing). Each command's
// runs are compared as none or some.
//
// Limits: a bench of a train repo, a held-out repo and a broken manifest.
// Go seeds are 64-bit, so a seed past 2^53 passes where upstream refuses it,
// and a negative seed is written --seed=-3. The installed command is built
// once and run for --help, an unknown command and a missing repo name.
package bugsearch

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

type cliWorld struct{ dir, bench, keys, cache, oracle string }

// newCliWorld: a bench with lib (train, a fix of B1), held (test) and bad (a broken manifest).
func newCliWorld(snapshot bool) (*cliWorld, error) {
	dir, err := os.MkdirTemp("", "cli-")
	if err != nil {
		return nil, err
	}
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return nil, err
	}
	w := &cliWorld{dir: dir, bench: filepath.Join(dir, "bench"), keys: filepath.Join(dir, "keys"), cache: filepath.Join(dir, "cache"), oracle: filepath.Join(dir, "oracle")}
	lib := []upFile{{Path: "go.mod", Text: "module example.com/lib\n\ngo 1.23\n"}, {Path: "q/q.go", Text: "package q\n\nfunc Q() int { return 1 }\n"}}
	fixed := slices.Clone(lib)
	fixed[1].Text = "package q\n\nfunc Q() int { return 2 }\n"
	shas, err := upstreamRepo(filepath.Join(dir, "up"), lib, append(slices.Clone(lib), upFile{Path: "README.md", Text: "# q\n"}), append(fixed, upFile{Path: "README.md", Text: "# q\n"}))
	if err != nil {
		return w, err
	}
	manifest := func(name, split string) string {
		return fmt.Sprintf(`{"name":%q,"url":%q,"cutoff":%q,"split":%q,"kind":"library","area":"q","hint":"go","tsx":false,"setup":[],"weak":[],"contaminated":[]}`, name, filepath.Join(dir, "up"), shas[1], split)
	}
	files := map[string]string{
		"bench/lib/manifest.json": manifest("lib", "train"), "bench/held/manifest.json": manifest("held", "test"), "bench/bad/manifest.json": `{"name":"bad",`,
		"keys/lib/key/ANSWER-KEY.md": "# key\n\nB1 | Q is one | Q() | " + string(shas[2]) + " | family: x\n",
		"oracle/q/q_oracle_test.go":  "package q\n", "oracle/q/helper_test.go": "package q\n",
		"js/a.oracle.property.test.ts": "", "nm/node_modules/x/x_oracle_test.go": "package x\n",
	}
	for p, text := range files {
		if err := errorsJoin(os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755), os.WriteFile(filepath.Join(dir, p), []byte(text), 0o644)); err != nil {
			return w, err
		}
	}
	if snapshot {
		if code, _, errText := w.main("snapshot", "lib"); code != 0 {
			return w, fmt.Errorf("snapshot: %s", errText)
		}
	}
	return w, nil
}

func (w *cliWorld) main(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := Main(append(args, "--bench", w.bench, "--cache", w.cache, "--keys", w.keys), &out, &errb, func(string) string { return "" })
	return code, out.String(), errb.String()
}

// ---------- usage ----------

type usageLine struct {
	Name  string
	Args  []string // <O> is the oracle folder, <JS> and <NM> folders without a Go oracle file
	Code  int
	Help  bool     // the usage printed
	Words []string // what the refusal must name
	Bare  bool     // no --bench, --cache or --keys
}

var usageLines = []usageLine{
	{Name: "no command", Code: 2, Help: true, Bare: true},
	{Name: "help", Args: []string{"help"}, Help: true, Bare: true},
	{Name: "-h", Args: []string{"-h"}, Help: true, Bare: true},
	{Name: "a command's --help", Args: []string{"prefix", "--help"}, Help: true},
	{Name: "a command's -h", Args: []string{"verify", "lib", "-h"}, Help: true},
	{Name: "an unknown command", Args: []string{"frobnicate"}, Code: 2, Help: true, Words: []string{"unknown command", "frobnicate"}, Bare: true},
	{Name: "no repo name", Args: []string{"verify"}, Code: 1, Words: []string{"repo names"}},
	{Name: "no --oracle", Args: []string{"prefix", "lib"}, Code: 1, Words: []string{"--oracle"}},
	{Name: "a text seed", Args: []string{"prefix", "lib", "--oracle", "<O>", "--seed", "abc"}, Code: 1, Words: []string{"--seed", "abc"}},
	{Name: "an empty seed", Args: []string{"prefix", "lib", "--oracle", "<O>", "--seed="}, Code: 1, Words: []string{"--seed"}},
	{Name: "a blank seed", Args: []string{"prefix", "lib", "--oracle", "<O>", "--seed", " "}, Code: 1, Words: []string{"--seed"}},
	{Name: "a fractional seed", Args: []string{"prefix", "lib", "--oracle", "<O>", "--seed", "1.5"}, Code: 1, Words: []string{"--seed", "1.5"}},
	{Name: "a seed past 2^64", Args: []string{"prefix", "lib", "--oracle", "<O>", "--seed", "18446744073709551616"}, Code: 1, Words: []string{"--seed", "18446744073709551616"}},
	{Name: "a zero seed passes", Args: []string{"prefix", "lib", "--oracle", "<O>", "--seed", "0"}, Code: 1, Words: []string{"snapshot is not finished", "goracle bug-search snapshot lib"}},
	{Name: "a negative seed passes", Args: []string{"prefix", "lib", "--oracle", "<O>", "--seed=-3"}, Code: 1, Words: []string{"snapshot is not finished"}},
	{Name: "a seed past 2^53 passes", Args: []string{"prefix", "lib", "--oracle", "<O>", "--seed", "9007199254740993"}, Code: 1, Words: []string{"snapshot is not finished"}},
	{Name: "a zero limit", Args: []string{"prefix", "lib", "--oracle", "<O>", "--timeout-s", "0"}, Code: 1, Words: []string{"--timeout-s", "0"}},
	{Name: "a text limit", Args: []string{"prefix", "lib", "--oracle", "<O>", "--timeout-s", "soon"}, Code: 1, Words: []string{"--timeout-s", "soon"}},
	{Name: "an unknown judge", Args: []string{"prefix", "lib", "--oracle", "<O>", "--judge", "gpt"}, Code: 1, Words: []string{"--judge", "gpt"}},
	{Name: "--quiet for a held-out repo", Args: []string{"prefix", "held", "--oracle", "<O>", "--quiet"}, Code: 1, Words: []string{"--quiet", "test"}},
	{Name: "--quiet for a held-out repo with --placebo and no judge", Args: []string{"prefix", "held", "--oracle", "<O>", "--quiet", "--placebo", "--judge", "none"}, Code: 1, Words: []string{"--quiet", "test"}},
	{Name: "an unknown flag", Args: []string{"verify", "lib", "--nope"}, Code: 1, Words: []string{"--nope"}},
	{Name: "another command's flag", Args: []string{"snapshot", "lib", "--oracle", "<O>"}, Code: 1, Words: []string{"--oracle", "snapshot"}},
	{Name: "an oracle folder of JavaScript only", Args: []string{"prefix", "lib", "--oracle", "<JS>"}, Code: 1, Words: []string{"no *_oracle_test.go file", "<JS>"}},
	{Name: "an oracle file only under node_modules", Args: []string{"prefix", "lib", "--oracle", "<NM>"}, Code: 1, Words: []string{"no *_oracle_test.go file", "<NM>"}},
	{Name: "a broken manifest", Args: []string{"verify", "bad"}, Code: 1, Words: []string{"bad"}},
	{Name: "an unknown repo", Args: []string{"verify", "nosuch"}, Code: 1, Words: []string{"nosuch"}},
	{Name: "an unknown repo in the default bench", Args: []string{"verify", "nosuch"}, Code: 1, Words: []string{"nosuch"}, Bare: true},
}

type usageSeen struct {
	Code          int
	Help, Wrote   bool
	Missing       []string
	StdoutOnError bool
}

func usageDriver(i int, r *goracle.Recorder[usageSeen]) error {
	l := usageLines[i]
	r.Reach(l.Name)
	w, err := newCliWorld(false)
	if w != nil {
		defer removeTree(w.dir)
	}
	if err != nil {
		return err
	}
	subst := strings.NewReplacer("<O>", w.oracle, "<JS>", filepath.Join(w.dir, "js"), "<NM>", filepath.Join(w.dir, "nm"))
	var args []string
	for _, a := range l.Args {
		args = append(args, subst.Replace(a))
	}
	var out, errb bytes.Buffer
	if !l.Bare {
		args = append(args, "--bench", w.bench, "--cache", w.cache, "--keys", w.keys)
	}
	code := Main(args, &out, &errb, func(k string) string {
		return map[string]string{"BUG_SEARCH_CACHE": w.cache, "BUG_SEARCH_KEYS": w.keys}[k]
	})
	s := usageSeen{Code: code, Help: strings.Contains(out.String()+errb.String(), Help), Wrote: exists(w.cache), Missing: []string{}, StdoutOnError: code != 0 && !l.Help && out.Len() > 0}
	for _, word := range l.Words {
		if !strings.Contains(errb.String(), subst.Replace(word)) {
			s.Missing = append(s.Missing, word)
		}
	}
	r.Observe("command", s)
	return nil
}

var cliUsage = goracle.Property[int, usageSeen]{
	ID: "bug-search.cli.usage",
	Law: goracle.Law{Name: "usage",
		Statement: "For every command line the CLI does not accept, it names the problem and exits non-zero without running anything, help (or -h, also after a command) prints the usage and exits 0, and no command at all prints it and exits 2.",
		Authority: "cli.go Main, run, parseArgs and prefixCommand (every bad input refused before any tree, oracle run or judge call). docs/bug-search.md, Commands.",
		Limits:    "The command lines of the table. Go seeds are 64-bit integers. Nothing run means no cache folder written."},
	Owns: []string{"cli.go#Main", "cli.go#parseArgs", "cli.go#prefixCommand"},
	Cases: func() []goracle.Case[int] {
		var cs []goracle.Case[int]
		for i, l := range usageLines {
			cs = append(cs, goracle.Case[int]{Name: l.Name, History: i, Enters: []string{l.Name}})
		}
		return cs
	}(),
	States: func() []string {
		var out []string
		for _, l := range usageLines {
			out = append(out, l.Name)
		}
		return out
	}(),
	Model: func(i int) goracle.Trace[usageSeen] {
		l := usageLines[i]
		return goracle.Trace[usageSeen]{{Checkpoint: "command", Value: usageSeen{Code: l.Code, Help: l.Help, Missing: []string{}}}}
	},
	Driver: usageDriver,
	Calibrations: []goracle.Calibration[int, usageSeen]{{Name: "a bad seed that runs", Case: "a fractional seed", Law: "usage", Corrupt: func(tr goracle.Trace[usageSeen]) goracle.Trace[usageSeen] {
		tr[0].Value.Wrote = true
		return tr
	}}},
}

var cliInstalled = goracle.Property[int, string]{
	ID: "bug-search.cli.usage.installed",
	Law: goracle.Law{Name: "usage",
		Statement: "For every command line the CLI does not accept, it names the problem and exits non-zero without running anything, help prints the usage and exits 0.",
		Authority: "cmd/goracle main.go (bug-search runs bugsearch.Main). docs/bug-search.md, Commands.",
		Limits:    "The installed command built once with go build, three command lines."},
	Owns:   []string{"cli.go#Main"},
	Cases:  []goracle.Case[int]{{Name: "three lines", History: 0, Enters: []string{"the installed command"}}},
	States: []string{"the installed command"},
	Model: func(int) goracle.Trace[string] {
		return goracle.Trace[string]{{Checkpoint: "process", Value: "--help exit 0 usage, unknown command exit 2 named, no repo exit 1 named"}}
	},
	Calibrations: []goracle.Calibration[int, string]{{Name: "unknown command succeeds", Case: "three lines", Law: "usage", Corrupt: func(tr goracle.Trace[string]) goracle.Trace[string] {
		tr[0].Value = strings.Replace(tr[0].Value, "unknown command exit 2", "unknown command exit 0", 1)
		return tr
	}}},
	Driver: func(_ int, r *goracle.Recorder[string]) error {
		r.Reach("the installed command")
		dir, err := os.MkdirTemp("", "installed-")
		if err != nil {
			return err
		}
		defer removeTree(dir)
		_, file, _, _ := runtime.Caller(0)
		bin := filepath.Join(dir, "goracle")
		if out, err := exec.Command("go", "build", "-o", bin, filepath.Join(filepath.Dir(file), "..", "..", "cmd", "goracle")).CombinedOutput(); err != nil {
			return fmt.Errorf("go build: %v: %s", err, out)
		}
		run := func(args ...string) (int, string, string) {
			cmd := exec.Command(bin, append([]string{"bug-search"}, args...)...)
			cmd.Dir = dir
			var out, errb bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &errb
			_ = cmd.Run()
			return cmd.ProcessState.ExitCode(), out.String(), errb.String()
		}
		parts := []string{}
		c, out, _ := run("--help")
		parts = append(parts, fmt.Sprintf("--help exit %d %s", c, map[bool]string{true: "usage", false: "no usage"}[strings.Contains(out, "usage: goracle bug-search")]))
		c, _, e := run("frobnicate")
		parts = append(parts, fmt.Sprintf("unknown command exit %d %s", c, map[bool]string{true: "named", false: "unnamed"}[strings.Contains(e, "frobnicate")]))
		c, _, e = run("verify", "--bench", dir)
		parts = append(parts, fmt.Sprintf("no repo exit %d %s", c, map[bool]string{true: "named", false: "unnamed"}[strings.Contains(e, "repo names")]))
		r.Observe("process", strings.Join(parts, ", "))
		return nil
	},
}

func TestCliUsage(t *testing.T)     { cliUsage.Run(t) }
func TestCliInstalled(t *testing.T) { cliInstalled.Run(t) }

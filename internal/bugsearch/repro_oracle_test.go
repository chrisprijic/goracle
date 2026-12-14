// This oracle owns one repro run: what the runner NewReproRunner makes
// returns for a repro that the scorer runs on one tree, and the command it
// runs. It owns repro.go#NewReproRunner, repro.go#classifyExit and
// repro.go#reproEnv.
//
//	run(repo, "B1.mjs", tree) // → T for a repro past its timeout, and its children gone
//	run(repo, "B1.mjs", tree) // → 2 for exit 1 with nothing on stdout and Error on stderr
//	run(repo, "B1.mjs", tree) // → 1 for exit 1 that prints BUG on stdout
//	run(repo, "B1.mjs", tree) // → -15 for a repro killed by SIGTERM
//	run(repo, "B1.mjs", tree) // → node [--import <snap>/node_modules/tsx/dist/esm/index.mjs] --expose-gc B1.mjs <root>
//
// Why is a crash a 2 and not a 1? A repro that cannot import the code under
// test prints a stack trace and exits 1. Read as a bug report it would count
// as a bug found, so the scorer sees a setup error instead.
//
// The laws. For every repro run, the result is T when the run times out,
// with its whole process group stopped, 2 for a crash, which is exit 1 with
// empty stdout and Error on stderr, otherwise the repro's exit code
// (outcome). For every repro, the command is [--import <snapshot's tsx
// loader> when the repo uses tsx] --expose-gc <repro file name> <root>, run
// in the repro's folder, with no NODE_OPTIONS, VITEST* or ORACLE_* variables
// and TMPDIR under the cache (invocation).
//
// The node the runner is given is a shell fixture: it logs its arguments,
// folder and environment, skips node's own flags, and runs the repro file as
// a shell script with the root. The model reads the history only.
//
// Limits: whitespace in stdout is space, tab and newline. A hang's limit is
// half a second. Go repros (built with go build) are judged through two fixed
// histories: one that exits 1 with BUG, one the tree cannot build (2).
package bugsearch

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

// fakeNode logs to $FAKE_NODE_LOG's sibling, skips node flags, and runs the repro with sh.
const fakeNode = `#!/bin/sh
log="$(dirname "$0")/node.log"
{ printf 'args'; for a in "$@"; do printf ' %s' "$a"; done; printf '\n'
  printf 'cwd %s\n' "$(pwd -P)"
  env | grep -E '^(NODE_OPTIONS|VITEST[A-Z_]*|ORACLE_[A-Z_]*|KEEP_ME|TMPDIR)=' | sort | sed 's/^/env /'
} > "$log"
while [ $# -gt 0 ]; do case "$1" in --import) shift 2;; --expose-gc) shift;; *) break;; esac; done
exec sh "$1" "$2"
`

const (
	endHang  = 4
	endTerm  = 5
	endGoBug = 6
	endGoBad = 7
)

var reproOuts = []string{"", "BUG: present", " \t\n"}
var reproErrs = []string{"", "Error: boom", "warn: slow"}

type reproRun struct{ End, Out, Err int } // End: an exit code 0 to 3, or one of the end kinds

func reproModel(h reproRun) goracle.Trace[ExitStatus] {
	s := ExitStatus{Code: h.End}
	switch {
	case h.End == endHang:
		s = ExitStatus{TimedOut: true}
	case h.End == endTerm:
		s = ExitStatus{Code: -15}
	case h.End == endGoBug:
		s = ExitStatus{Code: 1}
	case h.End == endGoBad:
		s = ExitStatus{Code: 2}
	case h.End == 1 && strings.Trim(reproOuts[h.Out], " \t\n") == "" && strings.Contains(reproErrs[h.Err], "Error"):
		s = ExitStatus{Code: 2}
	}
	return goracle.Trace[ExitStatus]{{Checkpoint: "status", Value: s}}
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func reproDriver(h reproRun, r *goracle.Recorder[ExitStatus]) error {
	dir, err := os.MkdirTemp("", "repro-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	keys, root, tmp := filepath.Join(dir, "keys"), filepath.Join(dir, "tree"), filepath.Join(dir, "cache", "tmp")
	node := filepath.Join(dir, "bin", "node")
	for _, d := range []string{keys, root, filepath.Dir(node)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	if err := os.WriteFile(node, []byte(fakeNode), 0o755); err != nil {
		return err
	}
	timeout := 30 * time.Second
	repro := filepath.Join(keys, "B1.mjs")
	var src string
	switch h.End {
	case endHang:
		r.Reach("a repro that hangs")
		timeout = 500 * time.Millisecond
		src = `sleep 30 & echo $! > "$1/pid"; wait`
	case endTerm:
		r.Reach("a repro killed by a signal")
		src = `kill -TERM $$`
	case endGoBug, endGoBad:
		r.Reach("a Go repro")
		repro = filepath.Join(keys, "B1.go")
		src = "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\nfunc main() {\n\tfmt.Println(\"BUG: present\")\n\tos.Exit(1)\n}\n"
		if h.End == endGoBad {
			src = "package main\n\nimport \"example.com/lib/missing\"\n\nfunc main() { missing.Call() }\n"
		}
		if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/lib\n\ngo 1.26.0\n"), 0o644); err != nil {
			return err
		}
	default:
		if h.End == 1 && strings.Trim(reproOuts[h.Out], " \t\n") == "" && strings.Contains(reproErrs[h.Err], "Error") {
			r.Reach("a crash")
		}
		src = fmt.Sprintf("printf '%%s' %s; printf '%%s' %s >&2; exit %d", shQuote(reproOuts[h.Out]), shQuote(reproErrs[h.Err]), h.End)
	}
	if err := os.WriteFile(repro, []byte(src), 0o644); err != nil {
		return err
	}
	run, err := NewReproRunner(timeout, node, tmp)
	if err != nil {
		return err
	}
	st, err := run(&Repo{Snap: filepath.Join(dir, "snap")}, repro, root)
	if err != nil {
		return err
	}
	r.Observe("status", st)
	if h.End == endHang && !procGone(filepath.Join(root, "pid")) {
		r.Observe("status", ExitStatus{Code: 999}) // a child left running
	}
	return nil
}

func genRepro(t *goracle.Tape) reproRun {
	return reproRun{End: []int{0, 1, 1, 1, 2, 3, endTerm}[t.Intn(7)], Out: t.Intn(3), Err: t.Intn(3)}
}

var reproOutcome = goracle.Property[reproRun, ExitStatus]{
	ID: "bug-search.repro.outcome",
	Law: goracle.Law{Name: "outcome",
		Statement: "For every repro run, the result is T when the run times out, with its whole process group stopped, 2 for a crash, which is exit 1 with empty stdout and Error on stderr, otherwise the repro's exit code.",
		Authority: "repro.go header (exits 1 when the bug is present, 0 when absent, 2 on a setup error) and classifyExit doc. docs/bug-search.md, Repros. Upstream decision (Kyle Mathews, 2026-11-24), bug-search.repro.outcome.",
		Limits:    "Whitespace in stdout is space, tab and newline, and whitespace-only stdout is empty. A hang is judged with a half-second timeout. Go repros: one that prints BUG and exits 1, one the tree cannot build."},
	Owns: []string{"repro.go#NewReproRunner", "repro.go#classifyExit", "repro.go#buildGoRepro"},
	Cases: []goracle.Case[reproRun]{
		{Name: "hangs", History: reproRun{End: endHang}, Enters: []string{"a repro that hangs"}},
		{Name: "crash", History: reproRun{End: 1, Err: 1}, Enters: []string{"a crash"}},
		{Name: "bug with Error", History: reproRun{End: 1, Out: 1, Err: 1}},
		{Name: "blank stdout crash", History: reproRun{End: 1, Out: 2, Err: 1}, Enters: []string{"a crash"}},
		{Name: "SIGTERM", History: reproRun{End: endTerm}, Enters: []string{"a repro killed by a signal"}},
		{Name: "Go repro with BUG", History: reproRun{End: endGoBug}, Enters: []string{"a Go repro"}},
		{Name: "Go repro that does not build", History: reproRun{End: endGoBad}, Enters: []string{"a Go repro"}},
	},
	Generate: genRepro, Runs: 25, Seeds: []uint64{20261124},
	States: []string{"a crash", "a repro killed by a signal"}, Measured: []string{"a repro that hangs", "a Go repro"},
	Constructed: []goracle.Construction[reproRun]{
		{Name: "a crash", Enters: []string{"a crash"}, Build: func(h reproRun) reproRun { return reproRun{End: 1, Out: []int{0, 2}[h.Out%2], Err: 1} }},
		{Name: "a signal", Enters: []string{"a repro killed by a signal"}, Build: func(h reproRun) reproRun { h.End = endTerm; return h }},
	},
	Model: reproModel, Driver: reproDriver,
	Calibrations: []goracle.Calibration[reproRun, ExitStatus]{
		{Name: "a crash read as a bug", Case: "crash", Law: "outcome", Corrupt: func(tr goracle.Trace[ExitStatus]) goracle.Trace[ExitStatus] {
			tr[0].Value = ExitStatus{Code: 1}
			return tr
		}},
		{Name: "a hang's child left running", Case: "hangs", Law: "outcome", Corrupt: func(tr goracle.Trace[ExitStatus]) goracle.Trace[ExitStatus] {
			return append(tr, goracle.Observation[ExitStatus]{Checkpoint: "status", Value: ExitStatus{Code: 999}})
		}},
	},
}

var injected = []string{"NODE_OPTIONS=--inspect", "VITEST_POOL_ID=3", "VITEST=true", "ORACLE_SEED=7", "KEEP_ME=kept", "TMPDIR=/elsewhere"}

type invokeCase struct {
	TSX bool
	Env []bool // which injected variables are set
}

func invokeModel(h invokeCase) goracle.Trace[[]string] {
	args := "args"
	if h.TSX {
		args += " --import <snap>/node_modules/tsx/dist/esm/index.mjs"
	}
	log := []string{args + " --expose-gc B1.mjs <root>", "cwd <keys>"}
	if len(h.Env) > 4 && h.Env[4] {
		log = append(log, "env KEEP_ME=kept")
	}
	log = append(log, "env TMPDIR=<tmp>")
	return goracle.Trace[[]string]{{Checkpoint: "node", Value: log}}
}

func invokeDriver(h invokeCase, r *goracle.Recorder[[]string]) error {
	if h.TSX {
		r.Reach("a tsx repo")
	}
	if slices.Contains(h.Env[:min(4, len(h.Env))], true) {
		r.Reach("a tool's variables set")
	}
	dir, err := os.MkdirTemp("", "invoke-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return err
	}
	keys, root, tmp, snap := filepath.Join(dir, "keys"), filepath.Join(dir, "tree"), filepath.Join(dir, "cache", "tmp"), filepath.Join(dir, "snap")
	node := filepath.Join(dir, "bin", "node")
	for _, d := range []string{keys, root, filepath.Dir(node)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	if err := os.WriteFile(node, []byte(fakeNode), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(keys, "B1.mjs"), []byte("exit 0"), 0o644); err != nil {
		return err
	}
	restore := map[string]*string{}
	for i, kv := range injected {
		name, value, _ := strings.Cut(kv, "=")
		if old, ok := os.LookupEnv(name); ok {
			restore[name] = &old
		} else {
			restore[name] = nil
		}
		if i < len(h.Env) && h.Env[i] {
			os.Setenv(name, value)
		} else if name != "TMPDIR" {
			os.Unsetenv(name)
		}
	}
	defer func() {
		for name, old := range restore {
			if old == nil {
				os.Unsetenv(name)
			} else {
				os.Setenv(name, *old)
			}
		}
	}()
	run, err := NewReproRunner(30*time.Second, node, tmp)
	if err != nil {
		return err
	}
	if _, err := run(&Repo{Manifest: Manifest{TSX: h.TSX}, Snap: snap}, filepath.Join(keys, "B1.mjs"), root); err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(dir, "bin", "node.log"))
	if err != nil {
		return err
	}
	text := strings.NewReplacer(tmp, "<tmp>", snap, "<snap>", root, "<root>", keys, "<keys>").Replace(strings.TrimSpace(string(data)))
	r.Observe("node", strings.Split(text, "\n"))
	return nil
}

var reproInvocation = goracle.Property[invokeCase, []string]{
	ID: "bug-search.repro.invocation",
	Law: goracle.Law{Name: "invocation",
		Statement: "For every repro, the command is [--import <snapshot's tsx loader> when the repo uses tsx] --expose-gc <repro file name> <root>, run in the repro's folder, with no NODE_OPTIONS, VITEST* or ORACLE_* variables and TMPDIR under the cache.",
		Authority: "repro.go header (the .mjs form) and reproEnv doc. Upstream decision (Kyle Mathews, 2026-11-24), bug-search.repro.invocation.",
		Limits:    "The tsx loader is checked for its path only. TMPDIR is the cache folder the runner is given. Go drops ORACLE_* too, which upstream does not name."},
	Owns: []string{"repro.go#NewReproRunner", "repro.go#reproEnv", "proc.go#environ"},
	Cases: []goracle.Case[invokeCase]{
		{Name: "tsx with every variable", History: invokeCase{TSX: true, Env: []bool{true, true, true, true, true, true}}, Enters: []string{"a tsx repo", "a tool's variables set"}},
		{Name: "plain", History: invokeCase{Env: []bool{}}},
	},
	Generate: func(t *goracle.Tape) invokeCase {
		h := invokeCase{TSX: t.Intn(2) == 0}
		for range injected {
			h.Env = append(h.Env, t.Intn(2) == 0)
		}
		return h
	},
	Runs: 12, Seeds: []uint64{20261124},
	States: []string{"a tsx repo", "a tool's variables set"},
	Constructed: []goracle.Construction[invokeCase]{
		{Name: "tsx", Enters: []string{"a tsx repo"}, Build: func(h invokeCase) invokeCase { h.TSX = true; return h }},
		{Name: "variables", Enters: []string{"a tool's variables set"}, Build: func(h invokeCase) invokeCase {
			h.Env = []bool{true, true, true, true, len(h.Env) > 4 && h.Env[4], len(h.Env) > 5 && h.Env[5]}
			return h
		}},
	},
	Model: invokeModel, Driver: invokeDriver,
	Calibrations: []goracle.Calibration[invokeCase, []string]{{Name: "NODE_OPTIONS passed on", Case: "tsx with every variable", Law: "invocation", Corrupt: func(tr goracle.Trace[[]string]) goracle.Trace[[]string] {
		tr[0].Value = append([]string{tr[0].Value[0], tr[0].Value[1], "env NODE_OPTIONS=--inspect"}, tr[0].Value[2:]...)
		return tr
	}}},
}

func TestReproOutcome(t *testing.T)    { reproOutcome.Run(t) }
func TestReproInvocation(t *testing.T) { reproInvocation.Run(t) }

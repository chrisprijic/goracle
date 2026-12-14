// This oracle owns how a snapshot run ends: its setup commands and their
// limits, and its failures. It owns snapshot.go#Snapshot and
// setup.go#runSetup.
//
//	Snapshot(repo{setup "echo says; exit 3"}, o)  // → not finished: setup command failed (exit 3, limit 900s), says
//	Snapshot(repo{setup "pnpm install"}, o)        // → finished: pnpm wrote its marker, a warning names the limit
//	Snapshot(repo{url "/nowhere"}, o)              // → alpha: git clone failed: <git's words>, no partial clone
//
// The laws. For every setup command that fails or passes its limit
// (setupTimeoutSec, else BUG_SEARCH_SETUP_TIMEOUT_SEC, else 900 seconds), the
// snapshot is not finished, even one rebuilt over a finished snapshot, and
// the error names the command and the limit, a lone pnpm install that times
// out after it wrote node_modules/.modules.yaml counts as a success with a
// warning that names the limit, and a snapshot whose seal fails is not
// finished, with an error that names the seal (setup). For every snapshot
// that fails, the error names the repo and what failed, carries the tool's
// own message, and a failed clone leaves no partial clone, a failed archive
// no partial snapshot (failure). The marker and concurrent laws are
// snapconc_oracle_test.go's.
//
// pnpm is a stand-in on PATH that writes its marker and hangs. The failure
// driver asks git itself for its message and checks the error carries it.
//
// Limits: hang limits of 0.2 s, pnpm limits of 1 s, other limits of 10 s or
// the default. The seal failure is a folder its owner cannot read, skipped as
// root.
package bugsearch

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

// setup commands: ok, fails, hangs, a lone pnpm install that hangs after its marker, pnpm in a shell list, a seal failure.
var setupCmds = []string{"echo ok", "echo says; exit 3", "echo says; sleep 30", "pnpm install --frozen-lockfile", "pnpm install && true", "mkdir locked && echo x > locked/f && chmod 000 locked"}

type setupPlan struct{ Cmd, Limit int } // Limit: 0 the manifest's, 1 the environment's, 2 the default; Cmd >= 10 rebuilds over a finished snapshot

func (p setupPlan) limit() float64 {
	switch {
	case p.Limit == 2:
		return DefaultSetupTimeoutSec
	case p.Cmd%10 == 2:
		return 0.2
	case p.Cmd%10 == 3 || p.Cmd%10 == 4:
		return 1
	}
	return 10
}

type setupSeen struct {
	Finished bool
	Error    string
	Warning  string
}

// setupModel: what the error and the warning must name, and whether the snapshot is finished.
func setupModel(p setupPlan) goracle.Trace[setupSeen] {
	cmd, l := setupCmds[p.Cmd%10], fmt.Sprintf("%gs", p.limit())
	s := setupSeen{}
	switch p.Cmd % 10 {
	case 0:
		s.Finished = true
	case 1:
		s.Error = "alpha: setup command failed|exit 3|limit " + l + "|" + cmd + "|says"
	case 2, 4:
		s.Error = "alpha: setup command timed out|after " + l + "|" + cmd
	case 3:
		s.Finished, s.Warning = true, "pnpm did not exit within "+l+"|"+cmd
	case 5:
		s.Error = "alpha: the seal of"
	}
	return goracle.Trace[setupSeen]{{Checkpoint: "snapshot", Value: s}}
}

// setupCheck: the finish exact, and the error and warning each name every part the model lists.
func setupCheck(_ setupPlan, got, want goracle.Trace[setupSeen]) *goracle.Violation {
	if len(got) != 1 {
		return goracle.Exact(got, want)
	}
	g, w := got[0].Value, want[0].Value
	names := func(text, parts string) bool {
		if parts == "" {
			return text == ""
		}
		for _, p := range strings.Split(parts, "|") {
			if !strings.Contains(text, p) {
				return false
			}
		}
		return true
	}
	return goracle.Differs("snapshot", "setup", []any{g.Finished, names(g.Error, w.Error), names(g.Warning, w.Warning)}, []any{w.Finished, true, true})
}

func setupDriver(p setupPlan, r *goracle.Recorder[setupSeen]) error {
	if p.Cmd%10 == 5 && os.Geteuid() == 0 {
		return fmt.Errorf("a seal failure cannot be made as root")
	}
	if p.Cmd >= 10 {
		r.Reach("a rebuild over a finished snapshot")
	}
	r.Reach([]string{"the manifest's limit", "the environment's limit", "the default limit"}[p.Limit])
	dir, err := os.MkdirTemp("", "snap-setup-")
	if err != nil {
		return err
	}
	defer removeTree(dir)
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(bin, "pnpm"), []byte("#!/bin/sh\nmkdir -p node_modules && echo m > node_modules/.modules.yaml\nexec sleep 30\n"), 0o755); err != nil {
		return err
	}
	oldPath := os.Getenv("PATH")
	os.Setenv("PATH", bin+string(os.PathListSeparator)+oldPath)
	defer os.Setenv("PATH", oldPath)
	up := filepath.Join(dir, "up")
	shas, err := upstreamRepo(up, []upFile{{Path: "a.txt", Text: "a"}})
	if err != nil {
		return err
	}
	cache := filepath.Join(dir, "cache")
	if p.Cmd >= 10 {
		if _, err := Snapshot(snapRepo(cache, up, shas[0], "echo first"), snapOpts(cache, false)); err != nil {
			return err
		}
	}
	repo := snapRepo(cache, up, shas[0], setupCmds[p.Cmd%10])
	env := map[string]string{}
	switch p.Limit {
	case 0:
		repo.SetupTimeoutSec = p.limit()
	case 1:
		env["BUG_SEARCH_SETUP_TIMEOUT_SEC"] = fmt.Sprint(p.limit())
	}
	var logs []string
	o := SnapshotOptions{Cache: cache, Force: p.Cmd >= 10, Env: func(k string) string { return env[k] }, Log: func(s string) { logs = append(logs, s) }}
	_, err = Snapshot(repo, o)
	done, _ := readSnapDone(repo)
	// The run's folder differs between runs: the trace names it <dir>.
	s := setupSeen{Finished: done != nil && err == nil, Warning: strings.ReplaceAll(strings.Join(logs, "\n"), dir, "<dir>")}
	if err != nil {
		s.Error = strings.ReplaceAll(err.Error(), dir, "<dir>")
	}
	r.Observe("snapshot", s)
	return nil
}

var snapshotSetup = goracle.Property[setupPlan, setupSeen]{
	ID: "bench-snapshot.setup",
	Law: goracle.Law{Name: "setup",
		Statement: "For every setup command that fails or passes its limit (setupTimeoutSec, else BUG_SEARCH_SETUP_TIMEOUT_SEC, else 900 seconds), the snapshot is not finished, even one rebuilt over a finished snapshot, and the error names the command and the limit, a lone pnpm install that times out after it wrote node_modules/.modules.yaml counts as a success, with a warning that names the limit, and a snapshot whose seal fails is not finished either, with an error that names the seal.",
		Authority: "setup.go setupTimeoutSec, isPnpmInstall and SetupResult docs. snapshot.go Snapshot (hash after setup, then seal, then the marker). docs/bug-search.md, Setup time limits. Upstream decision (Kyle Mathews, 2026-11-25).",
		Limits:    "pnpm is a stand-in on PATH. Limits of 0.2 s for a hang, 1 s for pnpm, 10 s otherwise, and the default 900 where the default is judged. The seal failure needs a non-root run."},
	Owns: []string{"setup.go#runSetup", "setup.go#runSetupCommand", "setup.go#setupTimeoutSec", "setup.go#isPnpmInstall", "snapshot.go#Snapshot"},
	Cases: []goracle.Case[setupPlan]{
		{Name: "fails under the default", History: setupPlan{Cmd: 1, Limit: 2}, Enters: []string{"the default limit"}},
		{Name: "hangs under the environment's limit", History: setupPlan{Cmd: 2, Limit: 1}, Enters: []string{"the environment's limit"}},
		{Name: "a pnpm install that hangs after its marker", History: setupPlan{Cmd: 3}, Enters: []string{"the manifest's limit"}},
		{Name: "pnpm in a shell list", History: setupPlan{Cmd: 4}, Enters: []string{"the manifest's limit"}},
		{Name: "a seal that fails", History: setupPlan{Cmd: 5, Limit: 2}, Enters: []string{"the default limit"}},
		{Name: "a failing rebuild over a finished snapshot", History: setupPlan{Cmd: 11}, Enters: []string{"a rebuild over a finished snapshot", "the manifest's limit"}},
	},
	Generate: func(t *goracle.Tape) setupPlan {
		p := setupPlan{Cmd: []int{0, 1, 1, 2, 3, 4}[t.Intn(6)] + 10*t.Intn(2), Limit: t.Intn(3)}
		if p.Cmd%10 >= 2 && p.Limit == 2 {
			p.Limit = t.Intn(2)
		}
		return p
	},
	Runs: 2, Seeds: []uint64{20261125},
	States:   []string{"a rebuild over a finished snapshot"},
	Measured: []string{"the manifest's limit", "the environment's limit", "the default limit"},
	Constructed: []goracle.Construction[setupPlan]{{Name: "over a finished one", Enters: []string{"a rebuild over a finished snapshot"}, Build: func(p setupPlan) setupPlan {
		p.Cmd = p.Cmd%10 + 10
		return p
	}}},
	Model: setupModel, Driver: setupDriver, Check: setupCheck,
	Calibrations: []goracle.Calibration[setupPlan, setupSeen]{
		{Name: "a timed-out pnpm install counted as a failure", Case: "a pnpm install that hangs after its marker", Law: "setup", Corrupt: func(tr goracle.Trace[setupSeen]) goracle.Trace[setupSeen] {
			tr[0].Value = setupSeen{Error: "alpha: setup command timed out"}
			return tr
		}},
		{Name: "an error without its limit", Case: "fails under the default", Law: "setup", Corrupt: func(tr goracle.Trace[setupSeen]) goracle.Trace[setupSeen] {
			tr[0].Value.Error = strings.ReplaceAll(tr[0].Value.Error, "900", "")
			return tr
		}},
	},
}

var failureKinds = []string{"clone", "archive", "limit abc", "limit 0", "cutoff", "live base", "exit", "timeout", "vanished", "lock"}

const missingSHA = "0123456789abcdef0123456789abcdef01234567"

type failSeen struct {
	Missing []string // what the error must name and does not
	Partial []string // a partial clone or snapshot left behind
}

func failureDriver(k int, r *goracle.Recorder[failSeen]) error {
	if failureKinds[k] == "lock" && os.Geteuid() == 0 {
		return fmt.Errorf("an unwritable folder cannot be made as root")
	}
	dir, err := os.MkdirTemp("", "snap-fail-")
	if err != nil {
		return err
	}
	defer removeTree(dir)
	up := filepath.Join(dir, "up")
	if _, err := oracleGit("", "init", "--quiet", "-b", "main", up); err != nil {
		return err
	}
	cutoff, err := oracleCommit(up, "a.txt", "alpha")
	if err != nil {
		return err
	}
	cache := filepath.Join(dir, "cache")
	repo := snapRepo(cache, up, cutoff, "echo says; exit 3")
	env := map[string]string{}
	var owed []string
	said := func(args ...string) string {
		out, _ := exec.Command("git", args...).CombinedOutput()
		return strings.TrimSpace(string(out))
	}
	force := false
	switch failureKinds[k] {
	case "clone":
		repo.URL = filepath.Join(dir, "nowhere")
		owed = []string{"alpha: git clone failed", said("clone", "--no-checkout", "--quiet", repo.URL, filepath.Join(dir, "probe"))}
	case "archive":
		repo.Setup = []string{"echo ok"}
		if _, err := Snapshot(repo, snapOpts(cache, false)); err != nil {
			return err
		}
		blob, err := oracleGit(repo.Full, "rev-parse", string(cutoff)+":a.txt")
		if err != nil {
			return err
		}
		if err := os.Remove(filepath.Join(repo.Full, ".git", "objects", blob[:2], blob[2:])); err != nil {
			return err
		}
		force = true
		owed = []string{"git archive " + string(cutoff) + " failed", said("-C", repo.Full, "archive", "--format=tar", "-o", os.DevNull, string(cutoff))}
	case "limit abc", "limit 0":
		repo.Setup = []string{"echo ok"}
		v := strings.TrimPrefix(failureKinds[k], "limit ")
		env["BUG_SEARCH_SETUP_TIMEOUT_SEC"] = v
		owed = []string{"BUG_SEARCH_SETUP_TIMEOUT_SEC must be a positive number, got " + v}
	case "cutoff":
		repo.Cutoff = missingSHA
		owed = []string{"alpha: cutoff " + missingSHA + " is not in"}
	case "live base":
		repo.LiveFixes = &LiveFixes{Base: missingSHA, Patches: []LivePatch{{ID: "L1", File: filepath.Join(dir, "L1.patch")}}}
		owed = []string{"alpha: live base " + missingSHA + " is not in"}
	case "exit":
		owed = []string{"alpha: setup command failed", "exit 3", "echo says; exit 3", "says"}
	case "timeout":
		repo.Setup, repo.SetupTimeoutSec = []string{"echo says; sleep 30"}, 0.2
		owed = []string{"alpha: setup command timed out", "echo says; sleep 30", "says"}
	case "vanished":
		repo.Setup = []string{`rm -rf "$PWD"`}
		owed = []string{"alpha: ", "vanished during setup"}
	case "lock":
		if err := os.MkdirAll(cache, 0o755); err != nil {
			return err
		}
		if err := os.Mkdir(filepath.Join(cache, "locks"), 0o555); err != nil {
			return err
		}
		owed = []string{"alpha: cannot take the snapshot lock", "permission denied"}
	}
	o := snapOpts(cache, force)
	o.Env = func(k string) string { return env[k] }
	_, err = Snapshot(repo, o)
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	s := failSeen{Missing: []string{}, Partial: []string{}}
	for _, part := range owed {
		if part == "" || !strings.Contains(msg, part) {
			s.Missing = append(s.Missing, fmt.Sprintf("%q", part))
		}
	}
	entries, _ := os.ReadDir(filepath.Join(cache, "repos", "alpha"))
	for _, e := range entries {
		n := e.Name()
		if (failureKinds[k] == "clone" && strings.HasPrefix(n, "full")) || (failureKinds[k] == "archive" && strings.HasPrefix(n, "snap") && n != "snap.done.json") {
			s.Partial = append(s.Partial, n)
		}
	}
	r.Observe("failure", s)
	return nil
}

var snapshotFailure = goracle.Property[int, failSeen]{
	ID: "bench-snapshot.failure",
	Law: goracle.Law{Name: "failure",
		Statement: "For every snapshot that fails, the error names the repo and what failed (the clone, the commit it lacks, the archive, the setup limit, the setup command, or the snapshot lock), and carries the underlying tool's own message: git's error, or the command's exit or time-out and the end of its output, and a failed clone leaves no partial clone, and a failed archive no partial snapshot.",
		Authority: "snapshot.go ensureClone and snapshotLocked, git.go must and archiveInto, setup.go setupFailure. Upstream decision (Kyle Mathews, 2026-11-24), bench-snapshot.failure.",
		Limits:    "One repo, one case per kind. The limit errors name the variable, not the repo, as upstream's. Go's lock error says permission denied where Node says EACCES. A locks folder the run cannot write needs a non-root run."},
	Owns:  []string{"snapshot.go#Snapshot", "snapshot.go#ensureClone", "git.go#archiveInto", "setup.go#runSetup", "snapshot.go#lockRepo"},
	Label: func(k int) string { return failureKinds[k] },
	Cases: func() []goracle.Case[int] {
		var cs []goracle.Case[int]
		for i, n := range failureKinds {
			cs = append(cs, goracle.Case[int]{Name: n, History: i})
		}
		return cs
	}(),
	Model: func(int) goracle.Trace[failSeen] {
		return goracle.Trace[failSeen]{{Checkpoint: "failure", Value: failSeen{Missing: []string{}, Partial: []string{}}}}
	},
	Driver: failureDriver,
	Calibrations: []goracle.Calibration[int, failSeen]{{Name: "git's words dropped", Case: "clone", Law: "failure", Corrupt: func(tr goracle.Trace[failSeen]) goracle.Trace[failSeen] {
		tr[0].Value.Missing = []string{"git's message"}
		return tr
	}}},
}

func TestBenchSnapshotSetup(t *testing.T)   { snapshotSetup.Run(t) }
func TestBenchSnapshotFailure(t *testing.T) { snapshotFailure.Run(t) }

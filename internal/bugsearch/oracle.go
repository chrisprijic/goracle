package bugsearch

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/internal/protocol"
)

// This file is the contract with the goracle framework: the variables a
// run sets, and how a framework evidence record reads as a failure.

// violationKind is the evidence kind of a law violation.
const violationKind = "violation"

// exploreEnv fixes the fresh campaign's seed and multiplies every property's runs.
func exploreEnv(seed uint64) map[string]string {
	return map[string]string{protocol.Prefix{}.Name(protocol.Seed): fmt.Sprint(seed), protocol.Prefix{}.Name(protocol.RunsMultiplier): fmt.Sprint(RunsMultiplier)}
}

// RunsMultiplier multiplies each property's declared runs during exploration.
const RunsMultiplier = 50

// failureOf reads a violation record. Its replay sets what the record's
// Replay line selects and runs that unit, or without one reruns the
// failing test, as upstream's replayOf and replayEnv do (prefix/run.ts
// lines 147 to 172 and 220 to 236).
func failureOf(pkg string, r evidence.Record) Failure {
	f := Failure{Property: r.Property, Law: r.Law, Replay: Replay{Package: "./" + pkg, Test: r.Test}}
	if f.Property == "" {
		f.Property = r.Test
	}
	f.Difference, _, _ = strings.Cut(r.Detail, "\n")
	f.History = r.History
	if s := r.Replay; s != nil {
		p := protocol.Prefix{}
		f.Replay.Test = s.Test
		f.Replay.Env = map[string]string{p.Name(protocol.Seed): fmt.Sprint(s.Seed), p.Name(protocol.Path): s.Path, p.Name(protocol.Property): r.Property, p.Name(protocol.Unit): s.Unit}
	}
	return f
}

func isViolation(t TestRecord) bool { return t.Evidence != nil && t.Evidence.Kind == violationKind }

// couldNotRun is why a run's result does not stand, or "".
func couldNotRun(r RunRecord) string {
	switch {
	case r.TimedOut:
		return "time limit"
	case len(r.LoadErrors) > 0:
		return "load failed: " + strings.Join(r.LoadErrors, "; ")
	case len(r.Unhandled) > 0:
		return "unhandled: " + strings.Join(r.Unhandled, "; ")
	}
	for _, t := range r.Tests {
		if t.State != Failed || explained(r, t) {
			continue
		}
		why := "failed with no law violation"
		if t.Evidence != nil {
			line, _, _ := strings.Cut(strings.TrimSpace(t.Evidence.Detail), "\n")
			why = t.Evidence.Kind + ": " + line
		}
		return fmt.Sprintf("%s %s: %s", t.Package, t.Name, why)
	}
	return ""
}

// explained: the test or one of its subtests recorded a law violation.
func explained(r RunRecord, t TestRecord) bool {
	for _, u := range r.Tests {
		if u.Package == t.Package && (u.Name == t.Name || strings.HasPrefix(u.Name, t.Name+"/")) && isViolation(u) {
			return true
		}
	}
	return false
}

// exploration is what a run found: its distinct law violations, or why it
// couldn't run. A failure that several tests found is one failure, in the
// place of the first and with the replay of the last, as upstream's Map
// keeps it (prefix/run.ts:187).
func exploration(r RunRecord) Exploration {
	if why := couldNotRun(r); why != "" {
		return Exploration{CouldNotRun: why}
	}
	var e Exploration
	at := map[string]int{}
	for _, t := range r.Tests {
		if !isViolation(t) {
			continue
		}
		f := failureOf(t.Package, *t.Evidence)
		k := failureKey(f)
		if i, ok := at[k]; ok {
			e.Failures[i] = f
		} else {
			at[k] = len(e.Failures)
			e.Failures = append(e.Failures, f)
		}
	}
	return e
}

// replayResult: the replayed test failed with a law violation, or passed.
func replayResult(r RunRecord, f Failure) ReplayResult {
	if why := couldNotRun(r); why != "" {
		return ReplayResult{CouldNotRun: why}
	}
	for _, t := range r.Tests {
		if t.Name == f.Replay.Test && (t.State == Passed || t.State == Failed) {
			return ReplayResult{Failed: t.State == Failed}
		}
	}
	return ReplayResult{CouldNotRun: "the replay selected no test"}
}

// cacheKey keys a run record by the oracle files and the sha256 of each
// one's bytes, the settings, the snapshot's seal, the framework, the go
// settings the job runs under, the tree (its folder and commit) and what the
// job runs. Never its id. A file's bytes are hashed, not put in the key's
// JSON text, which would turn every invalid UTF-8 sequence into U+FFFD.
func cacheKey(job OracleJob, files [][2]string, testLimitSec float64, seal, framework, goSettings string) string {
	digests := make([][2]string, len(files))
	for i, f := range files {
		digests[i] = [2]string{f[0], sha256Hex([]byte(f[1]))}
	}
	tree := []string{filepath.Base(filepath.Dir(job.Tree)), filepath.Base(job.Tree)}
	text := jsonText([]any{digests, map[string]float64{"timeoutSec": testLimitSec}, seal, framework, goSettings, tree, job.Env, job.Package, job.Test})
	return sha256Hex([]byte(text))
}

// frameworkID identifies the framework the runs load: every file of its
// module, by path and content, as upstream hashes all of its built files
// (run.ts:298-314). Which files a build compiles or embeds depends on the
// toolchain and the go settings of each job, so every file counts. Version
// control folders and nested modules are no part of the module.
func frameworkID(dir string) (string, error) {
	h := sha256.New()
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return err
		}
		if d.IsDir() {
			if slices.Contains([]string{".bzr", ".git", ".hg", ".svn"}, d.Name()) || exists(filepath.Join(p, "go.mod")) {
				return filepath.SkipDir
			}
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		fmt.Fprintf(h, "%s\x00%x\n", filepath.ToSlash(rel), sha256.Sum256(data))
		return nil
	})
	return hex.EncodeToString(h.Sum(nil)), err
}

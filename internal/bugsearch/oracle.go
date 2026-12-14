package bugsearch

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/chrisprijic/goracle/internal/evidence"
)

// This file is the contract with the goracle framework: the variables a
// run sets, and how a framework evidence record reads as a failure.

// violationKind is the evidence kind of a law violation.
const violationKind = "violation"

// exploreEnv fixes the fresh campaign's seed and multiplies every property's runs.
func exploreEnv(seed uint64) map[string]string {
	return map[string]string{evidence.CampaignSeed: fmt.Sprint(seed), evidence.Multiplier: fmt.Sprint(RunsMultiplier)}
}

// RunsMultiplier multiplies each property's declared runs during exploration.
const RunsMultiplier = 50

func failureOf(pkg string, r evidence.Record) Failure {
	f := Failure{Property: r.Property, Law: r.Law, Replay: Replay{Package: "./" + pkg, Test: r.Test}}
	if f.Property == "" {
		f.Property = r.Test
	}
	f.Difference, _, _ = strings.Cut(r.Detail, "\n")
	f.History = r.History
	if r.Token != "" {
		f.Replay.Env = map[string]string{evidence.Replay: r.Token}
	} else {
		f.Replay.Lacks = []string{evidence.Replay}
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
			why = t.Evidence.Kind + ": " + firstLine(t.Evidence.Detail)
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

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}

// exploration is what a run found: its distinct law violations, or why it couldn't run.
func exploration(r RunRecord) Exploration {
	if why := couldNotRun(r); why != "" {
		return Exploration{CouldNotRun: why}
	}
	var e Exploration
	seen := map[string]bool{}
	for _, t := range r.Tests {
		if !isViolation(t) {
			continue
		}
		f := failureOf(t.Package, *t.Evidence)
		if k := failureKey(f); !seen[k] {
			seen[k] = true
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

// cacheKey keys a run record by the oracle files and their contents, the
// settings, the snapshot's seal, the framework, the tree (its folder and
// commit) and what the job runs. Never its id.
func cacheKey(job OracleJob, files [][2]string, testLimitSec float64, seal, framework string) string {
	tree := []string{filepath.Base(filepath.Dir(job.Tree)), filepath.Base(job.Tree)}
	text := jsonText([]any{files, map[string]float64{"timeoutSec": testLimitSec}, seal, framework, tree, job.Env, job.Package, job.Test})
	h := sha256.Sum256([]byte(text))
	return hex.EncodeToString(h[:])
}

// frameworkID identifies what the runs load: the go version, and every
// source file of the framework packages an oracle file imports.
func frameworkID(dir string) (string, error) {
	mod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return "", err
	}
	m := moduleDirective.FindSubmatch(mod)
	if m == nil {
		return "", fmt.Errorf("%s/go.mod names no module", dir)
	}
	path := string(m[1])
	r := runCapture("go", []string{"list", "-deps", "-f", `{{if and .Module (eq .Module.Path "` + path + `")}}{{.Dir}}{{range .GoFiles}}|{{.}}{{end}}{{end}}`, path},
		RunOptions{Dir: dir, Env: environ(nil, "GOWORK=off")})
	version := runCapture("go", []string{"env", "GOVERSION"}, RunOptions{Dir: dir})
	if r.Code != 0 || version.Code != 0 {
		return "", fmt.Errorf("reading the framework at %s failed: %s", dir, strings.TrimSpace(r.Stderr+version.Stderr))
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00", strings.TrimSpace(version.Stdout), mod)
	for _, line := range strings.Split(strings.TrimSpace(r.Stdout), "\n") {
		parts := strings.Split(line, "|")
		for _, f := range parts[1:] {
			data, err := os.ReadFile(filepath.Join(parts[0], f))
			if err != nil {
				return "", err
			}
			rel, _ := filepath.Rel(dir, filepath.Join(parts[0], f))
			fmt.Fprintf(h, "%s\x00%s\x00", rel, data)
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

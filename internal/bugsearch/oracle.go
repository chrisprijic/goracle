package bugsearch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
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

func failureOf(pkg string, r evidence.Record) Failure {
	f := Failure{Property: r.Property, Law: r.Law, Replay: Replay{Package: "./" + pkg, Test: r.Test}}
	if f.Property == "" {
		f.Property = r.Test
	}
	f.Difference, _, _ = strings.Cut(r.Detail, "\n")
	f.History = r.History
	if r.Token != "" {
		f.Replay.Env = map[string]string{string(protocol.Replay): r.Token}
	} else {
		f.Replay.Lacks = []string{string(protocol.Replay)}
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
// settings, the snapshot's seal, the framework, the go version the job runs
// under, the tree (its folder and commit) and what the job runs. Never its id.
func cacheKey(job OracleJob, files [][2]string, testLimitSec float64, seal, framework, goVersion string) string {
	tree := []string{filepath.Base(filepath.Dir(job.Tree)), filepath.Base(job.Tree)}
	text := jsonText([]any{files, map[string]float64{"timeoutSec": testLimitSec}, seal, framework, goVersion, tree, job.Env, job.Package, job.Test})
	h := sha256.Sum256([]byte(text))
	return hex.EncodeToString(h[:])
}

// frameworkID identifies the framework the runs load: its go.mod and every
// file a build of its packages may compile or embed, as upstream hashes all
// its built files (run.ts:298-314). Files that build constraints leave out
// here count too, since a job may run under another go version.
func frameworkID(ctx context.Context, dir string) (string, error) {
	mod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return "", err
	}
	list, err := output(ctx, "reading the framework at "+dir, "go", []string{"list", "-json", "./..."},
		RunOptions{Dir: dir, Env: environ(nil, "GOWORK=off")})
	if err != nil {
		return "", err
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00", mod)
	for dec := json.NewDecoder(strings.NewReader(list)); dec.More(); {
		var pkg struct {
			Dir                                                  string
			GoFiles, CgoFiles, IgnoredGoFiles, IgnoredOtherFiles []string
			CFiles, CXXFiles, MFiles, HFiles, FFiles, SFiles     []string
			SwigFiles, SwigCXXFiles, SysoFiles, EmbedFiles       []string
		}
		if err := dec.Decode(&pkg); err != nil {
			return "", err
		}
		for _, f := range slices.Concat(pkg.GoFiles, pkg.CgoFiles, pkg.IgnoredGoFiles, pkg.IgnoredOtherFiles,
			pkg.CFiles, pkg.CXXFiles, pkg.MFiles, pkg.HFiles, pkg.FFiles, pkg.SFiles,
			pkg.SwigFiles, pkg.SwigCXXFiles, pkg.SysoFiles, pkg.EmbedFiles) {
			data, err := os.ReadFile(filepath.Join(pkg.Dir, f))
			if err != nil {
				return "", err
			}
			rel, _ := filepath.Rel(dir, filepath.Join(pkg.Dir, f))
			fmt.Fprintf(h, "%s\x00%s\x00", rel, data)
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

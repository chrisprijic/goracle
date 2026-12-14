// A cached gap report owes the same judgments as a fresh one. The command
// owns publication and cache dispatch through gaps.go and report.go.
//
//	goracle gaps --source threshold.go           // → kills the inclusive comparison at zero
//	goracle gaps --source threshold.go --daemon  // → reuses the same judgments
//	goracle gaps --source threshold.go --daemon  // → reports an unjudged observation after the check is removed
//
// The test file alone can invalidate a judgment. The model knows that
// returning zero still agrees at zero, and that weakening the assertion
// loses the other kill. It compares each published report with its stream.
// The fixture uses one tracked source and one test in a private module.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	g "github.com/chrisprijic/goracle"
)

type publishedVerdict struct {
	Kills, Gaps, Unowned                int
	Reused, Complete, Stream, Protected bool
}

func TestPersistentJudgment(t *testing.T) {
	p := g.Property[string, publishedVerdict]{
		ID:    "persistent-judgment",
		Owns:  []string{"gaps.go#options.dispatch", "gaps.go#runGaps", "report.go#report.write"},
		Law:   g.Law{Name: "publication", Statement: "Cold and cached checks agree. Editing just the test drops the kill, invalidates reuse and yields the same gaps as a fresh run. Reports have a matching stream and cannot overwrite a previous run.", Authority: "docs/gaps.md and docs/reuse.md", Limits: "One package with two owned and two unowned mutations on a POSIX host."},
		Cases: []g.Case[string]{{Name: "tests only", History: "strong"}},
		Model: func(string) g.Trace[publishedVerdict] {
			var want g.Trace[publishedVerdict]
			for _, name := range []string{"cold", "warm", "edit", "fresh"} {
				v := publishedVerdict{Kills: 1, Gaps: 1, Unowned: 2, Reused: name == "warm", Complete: true, Stream: true, Protected: true}
				if name == "edit" || name == "fresh" {
					v.Kills, v.Gaps = 0, 2
				}
				want = append(want, g.Observation[publishedVerdict]{Checkpoint: name, Value: v})
			}
			return want
		},
		Driver: judgmentDriver(t),
		Calibrations: []g.Calibration[string, publishedVerdict]{
			{Name: "stale judgment", Case: "tests only", Law: "publication", Corrupt: func(t g.Trace[publishedVerdict]) g.Trace[publishedVerdict] { t[2].Value = t[1].Value; return t }},
			{Name: "lost stream", Case: "tests only", Law: "publication", Corrupt: func(t g.Trace[publishedVerdict]) g.Trace[publishedVerdict] { t[0].Value.Stream = false; return t }},
		},
	}
	p.Run(t)
}

func judgmentDriver(t *testing.T) func(string, *g.Recorder[publishedVerdict]) error {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "goracle")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return func(mode string, r *g.Recorder[publishedVerdict]) error {
		pkg := thresholdChange(t)
		dir := t.TempDir()
		cli := func(args ...string) *exec.Cmd {
			c := exec.Command(bin, append([]string{"gaps", "--package", pkg}, args...)...)
			c.Env = append(os.Environ(), "GOWORK=off", "ORACLES_FIXTURE="+mode, "ORACLE_GAPS_CACHE="+filepath.Join(dir, "cache"))
			return c
		}
		defer func() {
			if b, err := cli("--stop-daemon").CombinedOutput(); err != nil {
				t.Errorf("stop: %v %s", err, b)
			}
		}()
		for _, name := range []string{"cold", "warm", "edit", "fresh"} {
			if name == "edit" {
				path := filepath.Join(pkg, "threshold_test.go")
				b, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				if err := os.WriteFile(path, bytes.Replace(b, []byte(`case "weak":`), []byte(`case "strong":`), 1), 0600); err != nil {
					return err
				}
			}
			out := filepath.Join(dir, name)
			args := []string{"--source", "threshold.go", "--out", out, "--seed", "42"}
			switch name {
			case "edit", "warm":
				args = append(args, "--daemon")
			case "fresh":
				args = append(args, "--no-store")
			}
			log, err := cli(args...).CombinedOutput()
			if err != nil {
				return fmt.Errorf("%s: %w: %s", name, err, log)
			}
			path := filepath.Join(out, "results.json")
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			var rep report
			if err := json.Unmarshal(raw, &rep); err != nil {
				return err
			}
			stream, err := os.ReadFile(filepath.Join(out, "stream.log"))
			if err != nil {
				return err
			}
			v := publishedVerdict{Kills: rep.Killed, Gaps: rep.Gaps, Unowned: rep.Unowned, Reused: rep.Evidence.Reused == 2}
			v.Complete = !rep.Provisional && !rep.Partial && len(rep.Results) == 4 && rep.Evidence.Ran+rep.Evidence.Reused == 2 && len(rep.Findings)+len(rep.Excluded) == 0
			v.Stream = bytes.Count(stream, []byte("goracle gaps: summary ")) == 1 && bytes.Count(stream, []byte("goracle gaps: gap ")) == rep.Gaps && bytes.Contains(log, []byte("goracle gaps: done completed"))
			for _, m := range rep.Results {
				if m.Class != "" && m.Outcome == "survived" {
					v.Stream = v.Stream && strings.Contains(string(stream), m.Class+" ["+m.Key+"]")
				}
				if m.Operator == "binary-swap" && m.Outcome != "unowned" {
					if name == "cold" || name == "warm" {
						v.Complete = v.Complete && m.Law == "strict"
					} else {
						v.Complete = v.Complete && m.Class == "not-judged"
					}
				}
			}
			duplicate := cli(args...)
			_, err = duplicate.CombinedOutput()
			after, readErr := os.ReadFile(path)
			v.Protected = err != nil && duplicate.ProcessState != nil && duplicate.ProcessState.ExitCode() == 2 && readErr == nil && bytes.Equal(raw, after)
			r.Observe(name, v)
		}
		return nil
	}
}

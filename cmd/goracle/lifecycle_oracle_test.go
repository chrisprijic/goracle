// A gap run reports one terminal status. Signals stop the run before it
// publishes a completed report. An unowned site alone cannot fail the run.
//
//	goracle gaps --source missing.go // → refused, exit 2
//	goracle gaps --source threshold.go --diff-base HEAD // → only changed sites
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	g "github.com/chrisprijic/goracle"
)

type termination struct {
	Code                 int
	Endings              []string
	First                string
	Published, Partial   bool
	Sites, Gaps, Unowned int
}

func TestReportLifecycle(t *testing.T) {
	p := g.Property[string, termination]{
		ID:   "report-lifecycle",
		Owns: []string{"gaps.go#runGaps", "selection.go#options.selectMutations"},
		Law: g.Law{
			Name:      "terminal status",
			Statement: "The baseline precedes mutation progress. Each run ends once. Only completed runs publish results. A diff covering one unowned comparison has two unowned sites and no gaps.",
			Authority: "docs/gaps.md and docs/instrument.md",
			Limits:    "One changed or untracked return expression. SIGINT and SIGTERM during a fresh baseline on Unix.",
		},
		Cases: []g.Case[string]{{History: "interrupt"}, {History: "terminate"}, {History: "refuse"}, {Name: "diff", History: "diff"}, {Name: "untracked", History: "untracked"}},
		Model: func(action string) g.Trace[termination] {
			want := termination{Code: 2, Endings: []string{"refused"}}
			switch action {
			case "interrupt":
				want = termination{First: "baseline", Code: 130, Endings: []string{"stopped"}}
			case "terminate":
				want = termination{First: "baseline", Code: 143, Endings: []string{"stopped"}}
			case "diff", "untracked":
				want = termination{First: "baseline", Endings: []string{"completed"}, Published: true, Partial: true, Sites: 2, Unowned: 2}
			}
			return g.Trace[termination]{{Checkpoint: "finish", Value: want}}
		},
		Driver:       gapLifecycleDriver(t),
		Calibrations: []g.Calibration[string, termination]{{Name: "unowned counted as gap", Case: "diff", Law: "terminal status", Corrupt: func(t g.Trace[termination]) g.Trace[termination] { t[0].Value.Gaps++; return t }}},
	}
	p.Run(t)
}

func thresholdChange(t *testing.T) string {
	t.Helper()
	pkg := t.TempDir()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(pkg, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.org/threshold\n\ngo 1.26.0\nrequire github.com/chrisprijic/goracle v0.0.0\nreplace github.com/chrisprijic/goracle => "+strconv.Quote(root)+"\n")
	for _, name := range []string{"threshold.go", "threshold_test.go"} {
		b, err := os.ReadFile(filepath.Join(root, "testdata/threshold", name))
		if err != nil {
			t.Fatal(err)
		}
		write(name, string(b))
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "threshold.go"}, {"-c", "user.name=Test", "-c", "user.email=test@example.org", "commit", "--no-gpg-sign", "-qm", "initial"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = pkg
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	b, err := os.ReadFile(filepath.Join(pkg, "threshold.go"))
	if err != nil {
		t.Fatal(err)
	}
	write("threshold.go", strings.Replace(string(b), "n > 3", "n > 4", 1))
	return pkg
}

func finishGapRun(bin, pkg, action string) (termination, error) {
	var got termination
	dir, err := os.MkdirTemp("", "goracle-finish-")
	if err != nil {
		return got, err
	}
	defer os.RemoveAll(dir)
	out := filepath.Join(dir, "result")
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	source := "threshold.go"
	if action == "untracked" {
		source = "new.go"
	}
	if action == "refuse" {
		source = "missing.go"
	}
	cmd := exec.CommandContext(ctx, bin, "gaps", "--package", pkg, "--source", source, "--seed", "42", "--fail-on-gaps", "--no-store", "--out", out)
	if action == "diff" || action == "untracked" {
		cmd.Args = append(cmd.Args, "--diff-base", "HEAD")
	}
	cmd.Env = append(os.Environ(), "GOWORK=off", "ORACLES_FIXTURE=strong")
	reader, err := cmd.StdoutPipe()
	if err != nil {
		return got, err
	}
	if err = cmd.Start(); err != nil {
		return got, err
	}
	scan := bufio.NewScanner(reader)
	for scan.Scan() {
		line := scan.Text()
		if got.First == "" {
			switch {
			case strings.HasPrefix(line, "goracle gaps: baseline "):
				got.First = "baseline"
			case strings.HasPrefix(line, "goracle gaps: progress "), strings.HasPrefix(line, "goracle gaps: gap "):
				got.First = "mutation"
			}
		}
		if strings.HasPrefix(line, "goracle gaps: baseline ") {
			if action == "terminate" {
				err = cmd.Process.Signal(syscall.SIGTERM)
			}
			if action == "interrupt" {
				err = cmd.Process.Signal(os.Interrupt)
			}
		}
		if msg, ok := strings.CutPrefix(line, "goracle gaps: done "); ok {
			word, _, _ := strings.Cut(msg, " ")
			got.Endings = append(got.Endings, strings.TrimSuffix(word, ","))
		}
	}
	_ = cmd.Wait()
	if err != nil {
		return got, err
	}
	if scan.Err() != nil {
		return got, scan.Err()
	}
	got.Code = cmd.ProcessState.ExitCode()
	b, err := os.ReadFile(filepath.Join(out, "results.json"))
	if os.IsNotExist(err) {
		return got, nil
	}
	if err != nil {
		return got, err
	}
	var report struct {
		Partial       bool
		Results       []json.RawMessage
		Gaps, Unowned int
	}
	if err = json.Unmarshal(b, &report); err != nil {
		return got, fmt.Errorf("decode results: %w", err)
	}
	got.Published = true
	got.Partial = report.Partial
	got.Sites = len(report.Results)
	got.Gaps = report.Gaps
	got.Unowned = report.Unowned
	return got, nil
}

func gapLifecycleDriver(t *testing.T) func(string, *g.Recorder[termination]) error {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "goracle")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	pkg := thresholdChange(t)
	if err := os.WriteFile(filepath.Join(pkg, "new.go"), []byte("package threshold\nfunc Fresh(n int) bool { return n > 7 }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return func(action string, r *g.Recorder[termination]) error {
		result, err := finishGapRun(bin, pkg, action)
		if err != nil {
			return err
		}
		r.Observe("finish", result)
		return nil
	}
}

package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"text/tabwriter"
	"time"
)

// settings are what a run costs and which models do it.
type settings struct {
	model, judge string
	runs, jobs   int
	maxCost      float64
}

// claude is the Claude Code command. Tests replace it.
var claude = "claude"

// result is what the runner reports, as far as it is read here.
type result struct {
	Partial       bool    `json:"partial"`
	PartialReason string  `json:"partialReason"`
	Cost          float64 `json:"costUsd"`
	Cases         []struct {
		Name string `json:"name"`
		Arms struct {
			With []session `json:"with"`
		} `json:"arms"`
	} `json:"cases"`
}

// A session is one run of a case.
type session struct {
	Error    *string `json:"error"`
	Unjudged bool    `json:"skippedPaidGraders"` // the cost limit came first
	Graders  []struct {
		Name   string `json:"name"`
		Passed bool   `json:"passed"`
	} `json:"graders"`
}

// run has Claude Code's own eval runner do the stage's cases, each session
// in a sandbox. Its report stays on this machine: by default the runner
// uploads it.
func (st stage) run(ctx context.Context, o settings) (res result, err error) {
	name := filepath.Join(st.dir, "result.json")
	args := []string{"plugin", "eval", ".",
		"--no-publish", "--ablation", "none", "--threshold", "0",
		"--trust-plugin", "--scaffold", // the plugin and its scripts are this repository's
		"--model", o.model, "--judge-model", o.judge,
		"--runs", strconv.Itoa(o.runs), "--concurrency", strconv.Itoa(o.jobs),
		"--max-cost-usd", strconv.FormatFloat(o.maxCost, 'f', -1, 64),
		"--json", name, "--report", st.report(),
		"--allow-tools"}
	cmd := exec.CommandContext(ctx, claude, append(args, grants...)...)
	cmd.Dir = st.dir
	// An interrupt lets the runner end its sessions, which a kill would leave
	// running, and paid for.
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 20 * time.Second
	out, err := cmd.CombinedOutput()
	if read := readResult(name, &res); read != nil || len(res.Cases) == 0 {
		return res, fmt.Errorf("claude plugin eval: %v\n%s", err, bytes.TrimSpace(out))
	}
	return res, nil
}

// readResult skips fields it does not know, which later versions add.
func readResult(name string, res *result) error {
	b, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, res)
}

// report is the page that shows every reply and verdict.
func (st stage) report() string { return filepath.Join(st.dir, "report.html") }

// compare runs the suite's cases on each version of the skills, at the same
// time, and prints how often each grader passed.
func compare(ctx context.Context, s suite, revs []string, o settings, w io.Writer) error {
	stages, results, errs := make([]stage, len(revs)), make([]result, len(revs)), make([]error, len(revs))
	var wait sync.WaitGroup
	for i, rev := range revs {
		dir, err := os.MkdirTemp("", "goracle-evals-")
		if err != nil {
			return err
		}
		if stages[i], err = newStage(ctx, dir, rev); err != nil {
			return err
		}
		for _, c := range s.cases {
			if err := stages[i].addCase(s, c); err != nil {
				return err
			}
		}
	}
	for i := range stages {
		wait.Go(func() { results[i], errs[i] = stages[i].run(ctx, o) })
	}
	wait.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	labels := make([]string, len(revs))
	for i, rev := range revs {
		if labels[i] = rev; rev == "" {
			labels[i] = "working tree"
		}
	}
	if err := table(w, labels, results); err != nil {
		return err
	}
	fmt.Fprintln(w)
	var unfinished []string
	for i, res := range results {
		fmt.Fprintf(w, "%s: $%.2f at list price, every reply in %s\n", labels[i], res.Cost, stages[i].report())
		if res.Partial {
			unfinished = append(unfinished, labels[i]+" ("+res.PartialReason+")")
		}
	}
	if unfinished != nil {
		return fmt.Errorf("not every case ran: %s", strings.Join(unfinished, ", "))
	}
	return nil
}

// table prints a row for each grader of each case, with the runs that passed
// it on each version. A run that ended early counts, and one that the cost
// limit left without a verdict does not.
func table(w io.Writer, labels []string, results []result) error {
	type row struct{ name, grader string }
	scores := map[row][]string{}
	for i, res := range results {
		for _, c := range res.Cases {
			passed, runs, early := map[string]int{}, 0, 0
			for _, r := range c.Arms.With {
				if r.Unjudged {
					continue
				}
				if runs++; r.Error != nil {
					early++
				}
				for _, g := range r.Graders {
					if passed[g.Name] += 0; g.Passed {
						passed[g.Name]++
					}
				}
			}
			for name, n := range passed {
				at := row{c.Name, name}
				if scores[at] == nil {
					scores[at] = slices.Repeat([]string{"-"}, len(results))
				}
				scores[at][i] = fmt.Sprintf("%d/%d", n, runs)
				if early > 0 {
					scores[at][i] += fmt.Sprintf(" (%d ended early)", early)
				}
			}
		}
	}
	rows := slices.SortedFunc(maps.Keys(scores), func(rowA, rowB row) int {
		return cmp.Or(strings.Compare(rowA.name, rowB.name), strings.Compare(rowA.grader, rowB.grader))
	})
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintf(t, "case\tgrader\t%s\n", strings.Join(labels, "\t"))
	for _, r := range rows {
		fmt.Fprintf(t, "%s\t%s\t%s\n", r.name, r.grader, strings.Join(scores[r], "\t"))
	}
	return t.Flush()
}

// calibrate has the judge apply each rubric to the replies that it must pass
// and fail, and reports each wrong verdict. The agent does nothing here: the
// judge reads the reply from a file.
func calibrate(ctx context.Context, s suite, o settings, w io.Writer) error {
	dir, err := os.MkdirTemp("", "goracle-evals-")
	if err != nil {
		return err
	}
	st := stage{dir}
	if err := writeJSON(filepath.Join(dir, ".claude-plugin", "plugin.json"), map[string]string{"name": "calibration", "version": "0.0.0"}); err != nil {
		return err
	}
	want := map[string]bool{}
	for name, g := range s.graders {
		for passes, replies := range map[bool]map[string]string{true: g.pass, false: g.fail} {
			for file, reply := range replies {
				id := name + "--" + file
				want[id] = passes
				entry := g.entry(name)
				entry["focus"] = map[string]string{"source": "file", "path": "reply.md"}
				if err := st.add(id, "Reply with the word ok.", nil, []map[string]any{entry}, "", map[string]string{"reply.md": reply}); err != nil {
					return err
				}
			}
		}
	}
	o.model, o.runs = "haiku", 1
	res, err := st.run(ctx, o)
	if err != nil {
		return err
	}
	if res.Partial || len(res.Cases) != len(want) {
		return fmt.Errorf("only %d of %d replies were judged (%s)", len(res.Cases), len(want), res.PartialReason)
	}
	wrong := 0
	for _, c := range res.Cases {
		for _, r := range c.Arms.With {
			for _, g := range r.Graders {
				if g.Passed != want[c.Name] {
					wrong++
					fmt.Fprintf(w, "%s: the judge says pass=%t, want %t\n", c.Name, g.Passed, want[c.Name])
				}
			}
		}
	}
	fmt.Fprintf(w, "%d of %d replies judged as they should be, $%.2f at list price, verdicts in %s\n", len(want)-wrong, len(want), res.Cost, st.report())
	if wrong > 0 {
		return fmt.Errorf("%d wrong verdicts: fix the rubric, or the reply", wrong)
	}
	return nil
}

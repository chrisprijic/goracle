// This oracle owns which mutations goracle gaps checks: the selection by
// report ID or stable key, by the gaps of a prior report, by the lines
// changed since a Git commit, and by a sample per source, in report order.
// It owns selection.go#options.selectMutations and selection.go#changedLines.
//
//	--only a.go:2:1:m0,b.go#F:m3    // → those two, by ID or by key
//	--only nope                     // → error: unknown mutation "nope"
//	--gaps-of prior                 // → the mutations whose prior outcome is neither killed nor unowned
//	--diff-base HEAD                // → only mutations spanning a line changed since HEAD
//	--sample 1                      // → at most one mutation per source, the same one every run
//
// Why does a --only ID outside the changed lines select nothing without an
// error? The ID names a mutation that exists. The diff then leaves it out.
// Only an ID that names no mutation at all is refused.
//
// Four parts decide the selection: the wanted IDs and keys, the changed
// lines that git diff reports for each source, the per-source sample, and
// the report order of file, line, column and ID.
//
// The laws, from docs/gaps.md, Scope: mutation selection (exactly the
// wanted mutations, among them exactly those spanning a changed line, in
// report order, and an unknown --only refused) and deterministic sample (at
// most N per source, drawn from that selection, in report order). Upstream
// gap-report e2e names these diff base, keys and enumeration.
//
// The model filters the drawn mutations by the drawn options and lines. A
// sample is judged by its size per source and by being an ordered subset,
// since docs/gaps.md promises no particular draw. For diff cases the driver
// commits the tracked sources to a scratch Git repository and writes the
// changes. It supplies any prior report and calls selectMutations.
//
// Limits: two sources of six lines, line replacements and an untracked source, up to six
// mutations of at most two lines.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

var selFiles = []string{"a.go", "b.go"}

type selMut struct {
	File, Line, Span, Column int
}

type selHistory struct {
	Muts      []selMut
	Only      []int    // by ID
	OnlyKeys  []int    // by stable key
	Unknown   bool     // add an --only ID that names nothing
	Prior     []string // the prior outcome of each mutation, "" for absent from the prior report
	GapsOf    bool
	OtherPkg  bool  // the prior report is for another package
	Untracked bool  // b.go is absent at HEAD and from the index
	Diff      bool  // select by --diff-base HEAD
	Changed   []int // file*6+line-1 of every rewritten line
	Sample    int
	SampleSel uint64
}

type selView struct {
	Selected []string `json:",omitempty"`
	Error    string   `json:",omitempty"`
}

func lineIndex(file, line int) int {
	return file*6 + line - 1
}

func (h selHistory) mutation(i int) mutation {
	m := h.Muts[i]
	f := selFiles[m.File]
	return mutation{ID: fmt.Sprintf("%s:%d:%d:m%d", f, m.Line, m.Column, i), Key: fmt.Sprintf("%s#F:m%d", f, i), File: f, Line: m.Line, EndLine: m.Line + m.Span, Column: m.Column}
}

func genSelection(t *goracle.Tape) selHistory {
	var h selHistory
	for range 1 + t.Intn(6) {
		h.Muts = append(h.Muts, selMut{File: t.Intn(2), Line: 1 + t.Intn(5), Span: t.Intn(2), Column: 1 + t.Intn(2)})
	}
	for i := range h.Muts {
		switch t.Intn(5) {
		case 0:
			h.Only = append(h.Only, i)
		case 1:
			h.OnlyKeys = append(h.OnlyKeys, i)
		}
		h.Prior = append(h.Prior, []string{"", "killed", "unowned", "not-observed", "timeout"}[t.Intn(5)])
	}
	h.Unknown, h.GapsOf, h.OtherPkg, h.Diff = t.Intn(6) == 0, t.Intn(3) == 0, t.Intn(8) == 0, t.Bool()
	h.Untracked = t.Bool()
	for l := range 12 {
		if t.Intn(4) == 0 {
			h.Changed = append(h.Changed, l)
		}
	}
	h.Sample, h.SampleSel = t.Intn(3), uint64(t.Intn(1000))
	return h
}

// wanted reports the selection before sampling, or the refusal.
func wanted(h selHistory) ([]mutation, string) {
	if h.GapsOf && h.OtherPkg {
		return nil, "prior report of another package"
	}
	filter := len(h.Only) > 0 || len(h.OnlyKeys) > 0 || h.Unknown || h.GapsOf
	if h.Unknown {
		return nil, "unknown mutation"
	}
	var out []mutation
	for i, sm := range h.Muts {
		m := h.mutation(i)
		gap := h.GapsOf && h.Prior[i] != "" && h.Prior[i] != "killed" && h.Prior[i] != "unowned"
		if filter && !slices.Contains(h.Only, i) && !slices.Contains(h.OnlyKeys, i) && !gap {
			continue
		}
		hit := !h.Diff || (h.Untracked && sm.File == 1)
		for l := sm.Line; l <= sm.Line+sm.Span; l++ {
			hit = hit || slices.Contains(h.Changed, lineIndex(sm.File, l))
		}
		if hit {
			out = append(out, m)
		}
	}
	slices.SortStableFunc(out, func(a, b mutation) int {
		if c := strings.Compare(a.File, b.File); c != 0 {
			return c
		}
		if a.Line != b.Line {
			return a.Line - b.Line
		}
		if a.Column != b.Column {
			return a.Column - b.Column
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, ""
}

func expectSelection(h selHistory) goracle.Trace[selView] {
	ms, refused := wanted(h)
	v := selView{Error: refused}
	for _, m := range ms {
		v.Selected = append(v.Selected, m.ID)
	}
	return goracle.Trace[selView]{{Checkpoint: "selection", Value: v}}
}

func git(dir string, args ...string) error {
	cmd := exec.Command("git", append([]string{"-c", "user.name=oracle", "-c", "user.email=oracle@example.invalid", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}, args...)...)
	cmd.Dir, cmd.Env = dir, append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return nil
}

func prepareDiff(h selHistory, pkg string) error {
	write := func(rewritten bool) error {
		for f, name := range selFiles {
			if !rewritten && h.Untracked && f == 1 {
				continue
			}
			var b strings.Builder
			for l := range 6 {
				text := "line"
				if rewritten && slices.Contains(h.Changed, f*6+l) {
					text = "changed"
				}
				fmt.Fprintf(&b, "// %s %d\n", text, l+1)
			}
			if err := os.WriteFile(filepath.Join(pkg, name), []byte(b.String()), 0o600); err != nil {
				return err
			}
		}
		return nil
	}
	for _, step := range []func() error{
		func() error { return write(false) },
		func() error { return git(pkg, "init", "-q") },
		func() error { return git(pkg, "add", ".") },
		func() error { return git(pkg, "commit", "-q", "-m", "base") },
		func() error { return write(true) },
	} {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

func driveSelection(h selHistory, r *goracle.Recorder[selView]) error {
	tmp, err := os.MkdirTemp("", "selection-oracle-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	dir, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		return err
	}
	pkg, prior := filepath.Join(dir, "pkg"), filepath.Join(dir, "prior")
	for _, path := range []string{pkg, prior} {
		if err := os.Mkdir(path, 0o700); err != nil {
			return err
		}
	}
	if h.Diff {
		if err := prepareDiff(h, pkg); err != nil {
			return err
		}
	}
	o := options{pkg: pkg, sources: selFiles, sample: h.Sample, seed: h.SampleSel}
	all := make([]mutation, len(h.Muts))
	rep := report{Package: pkg, Results: []result{}}
	for i := range h.Muts {
		all[i] = h.mutation(i)
		if h.Prior[i] != "" {
			rep.Results = append(rep.Results, result{mutation: all[i], Outcome: h.Prior[i]})
		}
	}
	for _, i := range h.Only {
		o.only = append(o.only, all[i].ID)
	}
	for _, i := range h.OnlyKeys {
		o.only = append(o.only, all[i].Key)
	}
	if h.Unknown {
		o.only = append(o.only, "nope")
	}
	if h.OtherPkg {
		rep.Package = prior
	}
	if h.GapsOf {
		b, err := json.Marshal(rep)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(prior, "results.json"), b, 0o600); err != nil {
			return err
		}
		o.gapsOf = prior
	}
	if h.Diff {
		o.diffBase = "HEAD"
	}
	got, err := o.selectMutations(all)
	var v selView
	switch {
	case err != nil && strings.HasPrefix(err.Error(), "unknown mutation"):
		v.Error = "unknown mutation"
	case err != nil && strings.HasPrefix(err.Error(), "expected a completed report"):
		v.Error = "prior report of another package"
	case err != nil:
		v.Error = err.Error()
	}
	for _, m := range got {
		v.Selected = append(v.Selected, m.ID)
	}
	r.Observe("selection", v)
	return nil
}

// checkSelection compares exactly without a sample. With one, it requires
// at most N per source of the expected selection, in its order.
func checkSelection(h selHistory, got, want goracle.Trace[selView]) *goracle.Violation {
	if len(got) != 1 {
		return &goracle.Violation{Law: "mutation selection", Checkpoint: "selection", Difference: fmt.Sprintf("%d observations, want 1", len(got))}
	}
	g, w := got[0].Value, want[0].Value
	if h.Sample == 0 || g.Error != "" || w.Error != "" {
		return goracle.Differs("selection", "mutation selection", g, w)
	}
	per := map[string]int{}
	for _, id := range w.Selected {
		per[id[:4]]++
	}
	next := 0
	for _, id := range g.Selected {
		i := slices.Index(w.Selected[next:], id)
		if i < 0 {
			return &goracle.Violation{Law: "deterministic sample", Checkpoint: "selection", Difference: fmt.Sprintf("%s is outside the selection %v or out of order in %v", id, w.Selected, g.Selected)}
		}
		next += i + 1
		per[id[:4]+" sampled"]++
	}
	for _, f := range selFiles {
		if n, want := per[f+" sampled"], min(h.Sample, per[f]); n != want {
			return &goracle.Violation{Law: "deterministic sample", Checkpoint: "selection", Difference: fmt.Sprintf("%d sampled from %s, want %d of %v", n, f, want, w.Selected)}
		}
	}
	return nil
}

func reachedSelection(h selHistory, _, want goracle.Trace[selView]) []string {
	var out []string
	add := func(ok bool, s string) {
		if ok && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	ms, _ := wanted(h)
	add(h.Unknown, "unknown ID")
	add(h.GapsOf && !h.OtherPkg && slices.ContainsFunc(h.Prior, func(p string) bool { return p == "not-observed" || p == "timeout" }), "prior gaps")
	add(h.GapsOf && h.OtherPkg, "foreign report")
	add(h.Diff && len(ms) > 0, "changed line hit")
	perFile := map[string]int{}
	for _, m := range ms {
		perFile[m.File]++
		add(h.Sample > 0 && perFile[m.File] > h.Sample, "sample cut")
	}
	for _, i := range h.Only {
		sm := h.Muts[i]
		miss := !h.Untracked || sm.File == 0
		for l := sm.Line; l <= sm.Line+sm.Span; l++ {
			miss = miss && !slices.Contains(h.Changed, lineIndex(sm.File, l))
		}
		add(h.Diff && !h.Unknown && miss, "wanted outside the diff")
	}
	for _, sm := range h.Muts {
		add(sm.Span > 0 && h.Diff && (!h.Untracked || sm.File == 0) && !slices.Contains(h.Changed, lineIndex(sm.File, sm.Line)) && slices.Contains(h.Changed, lineIndex(sm.File, sm.Line+1)), "hit on a later line")
	}
	return out
}

// The contract block's example.
var selectionContract = selHistory{
	Muts:     []selMut{{File: 0, Line: 2, Column: 1}, {File: 1, Line: 1, Span: 1, Column: 1}, {File: 1, Line: 4, Column: 2}, {File: 1, Line: 3, Column: 1}},
	Only:     []int{0},
	OnlyKeys: []int{3},
	Prior:    []string{"killed", "not-observed", "", "unowned"},
	GapsOf:   true,
	Diff:     true,
	Changed:  []int{1, 7, 8},
}

var selection = goracle.Property[selHistory, selView]{
	ID: "gaps-selection",
	Law: goracle.Law{Name: "mutation selection",
		Statement: "For every mutation list and option set of the grammar, selectMutations returns exactly the mutations wanted by --only ID or key and by the gaps of a prior report of the package, among them exactly those spanning a line changed since --diff-base, in file, line, column and ID order. It refuses an --only entry that names no mutation and a prior report of another package. --sample N keeps at most N per source of that selection, in its order.",
		Authority: "docs/gaps.md, Scope. Upstream oracle-gaps gap-report e2e, diff base, keys and enumeration.",
		Limits:    "Two sources of six lines, line replacements and an untracked source, up to six mutations spanning at most two lines."},
	Owns: []string{"selection.go#options.selectMutations", "selection.go#changedLines"},
	Cases: []goracle.Case[selHistory]{
		{Name: "contract example", History: selectionContract},
		{Name: "untracked", History: selHistory{Diff: true, Untracked: true, Muts: []selMut{{File: 0, Line: 1}, {File: 1, Line: 1}, {File: 1, Line: 6}}, Prior: []string{"", "", ""}}},
	},
	Generate: genSelection,
	Runs:     30,
	Seeds:    []uint64{20261213},
	Bases:    1,
	States:   []string{"unknown ID", "prior gaps", "foreign report", "changed line hit", "sample cut", "wanted outside the diff", "hit on a later line"},
	Constructed: []goracle.Construction[selHistory]{
		{Name: "diff edges", Enters: []string{"changed line hit", "wanted outside the diff", "hit on a later line", "prior gaps"}, Build: func(h selHistory) selHistory {
			h = selectionContract
			h.Changed = []int{lineIndex(1, 2)}
			return h
		}},
		{Name: "refusals", Enters: []string{"unknown ID"}, Build: func(h selHistory) selHistory {
			h.Unknown = true
			return h
		}},
		{Name: "foreign", Enters: []string{"foreign report"}, Build: func(h selHistory) selHistory {
			h.GapsOf, h.OtherPkg, h.Unknown = true, true, false
			return h
		}},
		{Name: "crowded source", Enters: []string{"sample cut"}, Build: func(h selHistory) selHistory {
			h = selHistory{Sample: 1, SampleSel: h.SampleSel}
			for i := range 4 {
				h.Muts, h.Prior = append(h.Muts, selMut{File: i % 2, Line: 1 + i}), append(h.Prior, "")
			}
			return h
		}},
	},
	Reached: reachedSelection,
	Model:   expectSelection,
	Driver:  driveSelection,
	Check:   checkSelection,
	Calibrations: []goracle.Calibration[selHistory, selView]{
		{Name: "new file skipped", Case: "untracked", Law: "mutation selection", Corrupt: func(t goracle.Trace[selView]) goracle.Trace[selView] { t[0].Value.Selected = nil; return t }},
		{Name: "end line ignored", Case: "contract example", Law: "mutation selection", Corrupt: func(t goracle.Trace[selView]) goracle.Trace[selView] {
			t[0].Value.Selected = slices.DeleteFunc(t[0].Value.Selected, func(id string) bool { return strings.HasPrefix(id, "b.go:1:") })
			return t
		}},
		{Name: "order by ID only", Case: "contract example", Law: "mutation selection", Corrupt: func(t goracle.Trace[selView]) goracle.Trace[selView] {
			slices.Sort(t[0].Value.Selected)
			slices.Reverse(t[0].Value.Selected)
			return t
		}},
		{Name: "sample ignores sources", Case: "crowded source", Law: "deterministic sample", Corrupt: func(t goracle.Trace[selView]) goracle.Trace[selView] {
			t[0].Value.Selected = t[0].Value.Selected[:1]
			return t
		}},
	},
}

func TestSelectionOracle(t *testing.T) { selection.Run(t) }

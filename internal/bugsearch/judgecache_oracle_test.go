// This oracle owns the judge's kept verdicts: which requests a rerun in the
// same folder does not ask again, which pair files count, and which answer
// wins when two disagree. It owns judge.go#judgeItems and
// judge.go#loadJudgeCache.
//
//	judgeItems("lib", dir, items, lines, j, o)     // → j answers r0, r1; the pair is kept in dir
//	judgeItems("lib", dir, items, lines, j, o)     // → asks nothing: every view is unchanged
//	judgeItems("lib", dir, edited, lines, j, o)    // → asks only the request whose finding changed
//
// Why does a rerun ask again after an unrelated run? Verdicts live in
// judge-in/judge-out pairs. A later call that wrote over an earlier call's
// pair would take that call's verdicts with it. Run one judges three
// requests, run two a fourth, run three the first three again: all three
// must come from the cache.
//
// The view is what the judge sees of a request: its path within the run, its
// finding row, the first 1,500 code points of its text, and its candidates'
// key lines. The pairs are the folder's judge-in/judge-out files.
//
// The laws. For every request whose view is unchanged since a run judged it,
// a rerun in the folder does not ask again, and any change to the view asks
// again (cache). A pair that cannot be read or has the wrong shape gives no
// verdicts, and judging carries on (malformed pair). For every request two
// pairs answer differently, the newer pair's answer wins (newer pair).
//
// The model keeps a map from view to answer, and for pairs takes the newest
// good pair's answer. The drivers run the real judgeItems with scripted
// judges, each run in a run folder of its own, and for pairs write them
// through judgeItems, then age or break them before a cache-only rerun.
//
// Limits: three runs of four requests, three pairs of three requests. A
// pair's age is its out file's mtime, set a minute apart.
package bugsearch

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

type cacheReq struct {
	Present             bool
	Text, Finding, Name int // Text 2 is Text 0 with a change past the 1,500th code point
}

type cacheRun struct {
	Reqs   []cacheReq
	Cand   int
	Answer int // 0 first try, 1 the retry, 2 never
}

type cacheHistory struct{ Runs []cacheRun }

type cacheSeen struct {
	Asked    []string
	Verdicts map[string]any
	Missing  int
}

func (q cacheReq) view(i, cand int) string {
	return fmt.Sprintf("r%d name%d finding%d text%d cand%d", i, q.Name, q.Finding, q.Text%2, cand)
}

// runAnswer is run k's judge's answer, so a stale verdict is told from a fresh one.
func runAnswer(k int) string { return []string{"B1", "none", "B1x"}[k] }

func cacheModel(h cacheHistory) goracle.Trace[cacheSeen] {
	kept := map[string]string{}
	var want goracle.Trace[cacheSeen]
	for k, run := range h.Runs {
		s := cacheSeen{Asked: []string{}, Verdicts: map[string]any{}}
		for i, q := range run.Reqs {
			if !q.Present {
				continue
			}
			v := q.view(i, run.Cand)
			if a, ok := kept[v]; ok {
				s.Verdicts[fmt.Sprintf("r%d", i)] = a
				continue
			}
			s.Asked = append(s.Asked, fmt.Sprintf("r%d", i))
			if run.Answer < 2 {
				kept[v] = runAnswer(k)
				s.Verdicts[fmt.Sprintf("r%d", i)] = runAnswer(k)
			} else {
				s.Missing++
			}
		}
		want = append(want, goracle.Observation[cacheSeen]{Checkpoint: "run", Value: s})
	}
	return want
}

// scriptJudge answers every entry with its answer from attempt From on, and records first-try asks.
type scriptJudge struct {
	mu     sync.Mutex
	answer string
	from   int
	asked  []string
}

func (j *scriptJudge) Decide(req JudgeRequest) (map[string]any, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := map[string]any{}
	for _, e := range req.Entries {
		if req.Attempt == 0 {
			j.asked = append(j.asked, strings.SplitN(filepath.Base(e.ID), "-", 2)[0])
		}
		out[e.ID] = j.answer
	}
	if req.Attempt < j.from {
		return nil, fmt.Errorf("try %d fails", req.Attempt)
	}
	return out, nil
}

// writeRun writes a run's present requests under root and returns them.
func writeRun(root string, run cacheRun) ([]PendingItem, error) {
	var items []PendingItem
	var rows strings.Builder
	for i, q := range run.Reqs {
		if !q.Present {
			continue
		}
		name := fmt.Sprintf("r%d-%d", i, q.Name)
		text := []rune(strings.Repeat("x", 1600))
		text[[]int{0, 10, 0}[q.Text]] = 'y'
		if q.Text == 2 {
			text[1550] = 'y'
		}
		file := filepath.Join(root, "lib", "repros", "B1", name+".txt")
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(file, []byte(string(text)), 0o644); err != nil {
			return nil, err
		}
		fmt.Fprintf(&rows, "| %s | finding %d |\n", name, q.Finding)
		items = append(items, PendingItem{Repro: file, Candidates: []BugID{"B1"}})
	}
	if err := os.MkdirAll(filepath.Join(root, "lib", "out"), 0o755); err != nil {
		return nil, err
	}
	return items, os.WriteFile(filepath.Join(root, "lib", "out", "B1.md"), []byte(rows.String()), 0o644)
}

func cacheDriver(h cacheHistory, r *goracle.Recorder[cacheSeen]) error {
	dir, err := os.MkdirTemp("", "jcache-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	judgeDir := filepath.Join(dir, "judge")
	if err := os.MkdirAll(judgeDir, 0o755); err != nil {
		return err
	}
	for k, run := range h.Runs {
		if k > 0 && slices.ContainsFunc(run.Reqs, func(q cacheReq) bool { return q.Present && q.Text == 2 }) {
			r.Reach("a change past the cut")
		}
		if k > 1 {
			r.Reach("a third run")
		}
		items, err := writeRun(filepath.Join(dir, fmt.Sprintf("run-%d", k)), run)
		if err != nil {
			return err
		}
		j := &scriptJudge{answer: runAnswer(k), from: []int{0, 1, 2}[run.Answer]}
		verdict, missing, err := judgeItems("lib", judgeDir, items, map[BugID]string{"B1": fmt.Sprintf("B1 | line %d", run.Cand)}, j, JudgeOptions{BatchSize: 2, Parallel: 2, Attempts: 2})
		if err != nil {
			return err
		}
		s := cacheSeen{Asked: j.asked, Verdicts: map[string]any{}, Missing: missing}
		if s.Asked == nil {
			s.Asked = []string{}
		}
		slices.Sort(s.Asked)
		for p, v := range verdict {
			s.Verdicts[strings.SplitN(filepath.Base(p), "-", 2)[0]] = v
		}
		r.Observe("run", s)
	}
	return nil
}

func genCache(t *goracle.Tape) cacheHistory {
	var h cacheHistory
	for range 1 + t.Intn(3) {
		run := cacheRun{Cand: t.Intn(4) / 3, Answer: []int{0, 0, 1, 2}[t.Intn(4)]}
		for range 4 {
			q := cacheReq{Present: t.Intn(4) > 0}
			if t.Intn(3) == 0 {
				q.Text, q.Finding, q.Name = t.Intn(3), t.Intn(2), t.Intn(2)
			}
			run.Reqs = append(run.Reqs, q)
		}
		h.Runs = append(h.Runs, run)
	}
	return h
}

func present(ids ...int) []cacheReq {
	out := make([]cacheReq, 4)
	for _, i := range ids {
		out[i].Present = true
	}
	return out
}

// unrelated: three requests, a fourth alone, the three again, one past the cut.
var unrelated = cacheHistory{Runs: []cacheRun{{Reqs: present(0, 1, 2)}, {Reqs: present(3)}, {Reqs: []cacheReq{{Present: true, Text: 2}, {Present: true, Finding: 1}, {Present: true}, {}}}}}

var judgeCache = goracle.Property[cacheHistory, cacheSeen]{
	ID: "bug-search.judge.cache",
	Law: goracle.Law{Name: "cache",
		Statement: "For every request whose repro path within the run, finding line, first 1,500 code points of repro text, and candidate key lines are unchanged since a run judged it, a rerun in the same directory does not ask the judge again; any change to what the judge sees asks again.",
		Authority: "judge.go header (verdicts are reused while what the judge sees is unchanged); docs/bug-search.md, Cache (prefix/judge/<name>/); upstream bug-search.judge.cache.",
		Limits:    "Each run has its own run folder, as prefix makes them. A request no attempt answers is not kept."},
	Owns:     []string{"judge.go#judgeItems", "judge.go#loadJudgeCache", "judge.go#entryKey"},
	Cases:    []goracle.Case[cacheHistory]{{Name: "unrelated run between", History: unrelated, Enters: []string{"a change past the cut", "a third run"}}},
	Generate: genCache, Runs: 25, Seeds: []uint64{20261124},
	States: []string{"a change past the cut", "a third run"},
	Constructed: []goracle.Construction[cacheHistory]{{Name: "rerun past the cut", Enters: []string{"a change past the cut", "a third run"}, Build: func(h cacheHistory) cacheHistory {
		last := h.Runs[0]
		last.Reqs = slices.Clone(last.Reqs)
		last.Reqs[0] = cacheReq{Present: true, Text: 2, Finding: last.Reqs[0].Finding, Name: last.Reqs[0].Name}
		h.Runs = append(slices.Clone(h.Runs[:min(2, len(h.Runs))]), last)
		if len(h.Runs) < 3 {
			h.Runs = append([]cacheRun{{Reqs: present(3)}}, h.Runs...)
		}
		return h
	}}},
	Model: cacheModel, Driver: cacheDriver,
	Calibrations: []goracle.Calibration[cacheHistory, cacheSeen]{
		{Name: "an index pair replaced", Case: "unrelated run between", Law: "cache", Corrupt: func(tr goracle.Trace[cacheSeen]) goracle.Trace[cacheSeen] {
			tr[2].Value.Asked = []string{"r0", "r1", "r2"}
			return tr
		}},
		{Name: "finding ignored", Case: "unrelated run between", Law: "cache", Corrupt: func(tr goracle.Trace[cacheSeen]) goracle.Trace[cacheSeen] {
			tr[2].Value.Asked, tr[2].Value.Verdicts["r1"] = []string{}, "B1"
			return tr
		}},
	},
}

type pairSpec struct {
	Kind    int
	Answers []int // per request: 0 "B1", 1 "none", 2 no answer
}

type pairHistory struct{ Pairs []pairSpec }

// pairModel: the newest good pair that answers a request decides it.
func pairModel(h pairHistory) goracle.Trace[map[string]any] {
	want := map[string]any{}
	for _, p := range h.Pairs {
		for i, a := range p.Answers {
			if p.Kind == 0 && a < 2 {
				want[fmt.Sprintf("r%d", i)] = []string{"B1", "none"}[a]
			}
		}
	}
	return goracle.Trace[map[string]any]{{Checkpoint: "verdicts", Value: want}}
}

func pairDriver(h pairHistory, r *goracle.Recorder[map[string]any]) error {
	dir, err := os.MkdirTemp("", "pairs-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	judgeDir := filepath.Join(dir, "judge")
	items, err := writeRun(filepath.Join(dir, "run"), cacheRun{Reqs: present(0, 1, 2)})
	if err != nil {
		return err
	}
	lines := map[BugID]string{"B1": "B1 | line"}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for k, p := range h.Pairs {
		if p.Kind != 0 {
			r.Reach("a pair of the wrong shape")
		}
		scratch := filepath.Join(dir, fmt.Sprintf("pair-%d", k))
		if err := os.MkdirAll(scratch, 0o755); err != nil {
			return err
		}
		j := &answerJudge{answers: p.Answers}
		if _, _, err := judgeItems("lib", scratch, items, lines, j, JudgeOptions{BatchSize: 3, Parallel: 1, Attempts: 1}); err != nil {
			return err
		}
		names, _ := filepath.Glob(filepath.Join(scratch, "judge-in-*.json"))
		for _, in := range names {
			out := strings.Replace(in, "judge-in-", "judge-out-", 1)
			if err := breakPair(p.Kind, in, out); err != nil {
				return err
			}
			for _, f := range []string{in, out} {
				if _, err := os.Stat(f); err == nil {
					if err := os.MkdirAll(judgeDir, 0o755); err != nil {
						return err
					}
					if err := os.Rename(f, filepath.Join(judgeDir, filepath.Base(f))); err != nil {
						return err
					}
					_ = os.Chtimes(filepath.Join(judgeDir, filepath.Base(f)), base.Add(time.Duration(k)*time.Minute), base.Add(time.Duration(k)*time.Minute))
				}
			}
		}
	}
	answered := 0
	for i := range 3 {
		n := 0
		for _, p := range h.Pairs {
			if p.Kind == 0 && p.Answers[i] < 2 {
				n++
			}
		}
		answered = max(answered, n)
	}
	if answered > 1 {
		r.Reach("two good pairs answer one request")
	}
	if err := os.MkdirAll(judgeDir, 0o755); err != nil {
		return err
	}
	verdict, _, err := judgeItems("lib", judgeDir, items, lines, CacheOnlyJudge{}, JudgeOptions{BatchSize: 3, Parallel: 1, Attempts: 1})
	if err != nil {
		return err
	}
	got := map[string]any{}
	for p, v := range verdict {
		got[strings.SplitN(filepath.Base(p), "-", 2)[0]] = v
	}
	r.Observe("verdicts", got)
	return nil
}

// answerJudge answers request i (by its file name) as the plan says.
type answerJudge struct{ answers []int }

func (j *answerJudge) Decide(req JudgeRequest) (map[string]any, error) {
	out := map[string]any{}
	for _, e := range req.Entries {
		var i int
		fmt.Sscanf(filepath.Base(e.ID), "r%d-", &i)
		if a := j.answers[i]; a < 2 {
			out[e.ID] = []string{"B1", "none"}[a]
		}
	}
	return out, nil
}

func breakPair(kind int, in, out string) error {
	edit := func(path string, f func(string) string) error {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(path, []byte(f(string(data))), 0o644)
	}
	switch kind {
	case 1:
		return os.WriteFile(in, []byte("[{"), 0o644)
	case 2:
		return os.WriteFile(out, []byte(`["B1"]`), 0o644)
	case 3:
		return os.Remove(out)
	case 4:
		return edit(in, func(s string) string { return strings.Replace(s, `"finding"`, `"findings"`, 1) })
	case 5:
		return edit(in, func(s string) string {
			i := strings.Index(s, `"candidates": {`)
			j := strings.Index(s[i:], "}")
			return s[:i] + `"candidates": null` + s[i+j+1:]
		})
	}
	return nil
}

func genPairs(t *goracle.Tape) pairHistory {
	var h pairHistory
	for range 1 + t.Intn(3) {
		p := pairSpec{Kind: []int{0, 0, 0, 1, 2, 3, 4, 5}[t.Intn(8)]}
		for range 3 {
			p.Answers = append(p.Answers, t.Intn(3))
		}
		h.Pairs = append(h.Pairs, p)
	}
	return h
}

var disagree = pairHistory{Pairs: []pairSpec{{Answers: []int{0, 0, 2}}, {Kind: 4, Answers: []int{1, 1, 1}}, {Answers: []int{1, 2, 0}}}}

func corruptVerdicts(f func(map[string]any)) func(goracle.Trace[map[string]any]) goracle.Trace[map[string]any] {
	return func(tr goracle.Trace[map[string]any]) goracle.Trace[map[string]any] {
		f(tr[0].Value)
		return tr
	}
}

var judgeNewerPair = goracle.Property[pairHistory, map[string]any]{
	ID: "bug-search.judge.newer-pair",
	Law: goracle.Law{Name: "newer pair",
		Statement: "For every request that two pairs answer differently, the newer pair's answer wins.",
		Authority: "Upstream decision (Kyle Mathews, 2026-11-24); judge.go loadJudgeCache doc (a newer pair's answer wins).",
		Limits:    "Newer is the out file's mtime, set a minute apart. Up to three requests and three pairs."},
	Owns:     []string{"judge.go#loadJudgeCache"},
	Cases:    []goracle.Case[pairHistory]{{Name: "disagree", History: disagree, Enters: []string{"two good pairs answer one request"}}},
	Generate: genPairs, Runs: 30, Seeds: []uint64{20261124},
	States: []string{"two good pairs answer one request"}, Measured: []string{"a pair of the wrong shape"},
	Constructed: []goracle.Construction[pairHistory]{{Name: "a newer good pair", Enters: []string{"two good pairs answer one request"}, Build: func(h pairHistory) pairHistory {
		h.Pairs = append([]pairSpec{{Answers: []int{0, 0, 0}}}, slices.Clone(h.Pairs[:min(1, len(h.Pairs))])...)
		h.Pairs = append(h.Pairs, pairSpec{Answers: []int{1, 1, 1}})
		return h
	}}},
	Model: pairModel, Driver: pairDriver,
	Calibrations: []goracle.Calibration[pairHistory, map[string]any]{{Name: "older wins", Case: "disagree", Law: "newer pair", Corrupt: corruptVerdicts(func(m map[string]any) { m["r0"] = "B1" })}},
}

var judgeMalformed = goracle.Property[pairHistory, map[string]any]{
	ID: "bug-search.judge.malformed-pair",
	Law: goracle.Law{Name: "malformed pair",
		Statement: "For every judge directory, a cache pair that cannot be read or has the wrong shape gives no verdicts, and judging carries on.",
		Authority: "Upstream decision (Kyle Mathews, 2026-11-24); judge.go validEntries doc.",
		Limits:    "Five shapes of a broken pair. Up to three requests and three pairs."},
	Owns:     []string{"judge.go#loadJudgeCache", "judge.go#validEntries"},
	Cases:    []goracle.Case[pairHistory]{{Name: "disagree", History: disagree, Enters: []string{"a pair of the wrong shape"}}},
	Generate: genPairs, Runs: 30, Seeds: []uint64{20261124},
	States: []string{"a pair of the wrong shape"}, Measured: []string{"two good pairs answer one request"},
	Constructed: []goracle.Construction[pairHistory]{{Name: "each broken kind", Enters: []string{"a pair of the wrong shape"}, Build: func(h pairHistory) pairHistory {
		h.Pairs = append(slices.Clone(h.Pairs[:min(1, len(h.Pairs))]), pairSpec{Kind: 1 + len(h.Pairs)%5, Answers: []int{1, 0, 1}})
		return h
	}}},
	Model: pairModel, Driver: pairDriver,
	Calibrations: []goracle.Calibration[pairHistory, map[string]any]{{Name: "broken pair read", Case: "disagree", Law: "malformed pair", Corrupt: corruptVerdicts(func(m map[string]any) { m["r1"] = "none" })}},
}

func TestJudgeCache(t *testing.T)         { judgeCache.Run(t) }
func TestJudgeNewerPair(t *testing.T)     { judgeNewerPair.Run(t) }
func TestJudgeMalformedPair(t *testing.T) { judgeMalformed.Run(t) }

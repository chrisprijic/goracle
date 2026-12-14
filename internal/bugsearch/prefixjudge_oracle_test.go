// This oracle owns what the prefix command shows the judge when two runs on
// one repo judge at once: each run's requests, as askJudge writes and asks
// them. It owns prefix.go#askJudge.
//
//	askJudge(dir, "lib", ja, o, requests with evidence a1, lines) // → its judge sees a1
//	askJudge(dir, "lib", jb, o, requests with evidence b1, lines) // → started while a waits: b's judge sees b1, a's still a1
//	askJudge(dir, "lib", jb, o, a's requests, lines)              // → after a: asks nothing, a's verdicts are reused
//
// Why can two runs on one repo show each other's evidence? A run writes each
// request as a file named by its bug, law and history. A second run that
// finds the same failure with other evidence would write the same file in
// between, so the first run's later batch would show the second run's value.
//
// The law. For every two prefix runs on one repo, concurrent or not, each
// run's judge is shown that run's own evidence for each of its requests, a
// run whose requests an earlier run had judged asks nothing, and the judge
// folder keeps only its verdict pairs (concurrent inputs).
//
// A history is two runs, A and B, each asking about the same zero to three
// requests, with B's evidence the same as A's or its own, B run after A or
// run whole while A's judge holds its first answer, and a judge that may
// leave odd laws unanswered. The judge answers one request per batch. The
// fake judge records the law, evidence, finding row and candidates of each
// request it is shown, read back from the text it is handed. The model is
// each request's own law and evidence in its run, in the order the runs ask.
//
// Limits: one repo, a judge that answers each request with its bug. The
// evidence is the Violation line, the text Go shows the judge.
package bugsearch

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/chrisprijic/goracle"
)

type jiHist struct {
	Requests                  int
	Same, Concurrent, Partial bool
}

type jiShown struct {
	Run      string
	Law      int
	Evidence string
	Finding  bool // the row names the request's property and history
	Cands    map[string]string
}

type jiSeen struct {
	Shown    []jiShown
	A, B     []bool // verdicts, sorted
	Left     []string
	LeftRuns []string
}

func jiEvidence(run string, i int, h jiHist) string {
	if run == "A" || h.Same {
		return fmt.Sprintf(`"a%d"`, i)
	}
	return fmt.Sprintf(`"b%d"`, i)
}

func jiAsks(run string, h jiHist) []JudgeAsk {
	var out []JudgeAsk
	for i := range h.Requests {
		bug := BugID(fmt.Sprintf("B%d", i%2))
		out = append(out, JudgeAsk{Bug: bug, Failure: Failure{
			Property: fmt.Sprintf("lib.law-%d", i), Law: "law", History: fmt.Sprintf(`{"x":%d}`, i),
			Difference: jiEvidence(run, i, h), Replay: Replay{Package: "lib", Test: fmt.Sprintf("^lib\\.law-%d$", i)},
		}})
	}
	return out
}

func jiAnswered(h jiHist, i int) bool { return !h.Partial || i%2 == 0 }

func jiModel(h jiHist) goracle.Trace[jiSeen] {
	shown := func(run string, skipAnswered bool) []jiShown {
		var out []jiShown
		for i := range h.Requests {
			if skipAnswered && jiAnswered(h, i) {
				continue
			}
			bug := fmt.Sprintf("B%d", i%2)
			out = append(out, jiShown{Run: run, Law: i, Evidence: jiEvidence(run, i, h), Finding: true, Cands: map[string]string{bug: bug + " | a bug | x | abcdef12 | 2024"}})
		}
		return out
	}
	want := jiSeen{Shown: []jiShown{}, A: []bool{}, B: []bool{}, Left: []string{}, LeftRuns: []string{}}
	if h.Concurrent {
		want.Shown = append(shown("B", false), shown("A", false)...)
	} else {
		want.Shown = append(shown("A", false), shown("B", h.Same)...)
	}
	for i := range h.Requests {
		if jiAnswered(h, i) {
			want.A, want.B = append(want.A, true), append(want.B, true)
		}
	}
	if len(want.Shown) == 0 {
		want.Shown = []jiShown{}
	}
	return goracle.Trace[jiSeen]{{Checkpoint: "runs", Value: want}}
}

var (
	jiLaw      = regexp.MustCompile(`(?m)^Property: lib\.law-(\d+)$`)
	jiViolates = regexp.MustCompile(`(?m)^Violation \(before the fix\): (.*)$`)
	jiHistory  = regexp.MustCompile(`(?m)^History: (.*)$`)
)

type recordJudge struct {
	run     string
	h       jiHist
	mu      *sync.Mutex
	shown   *[]jiShown
	calls   int
	waiting chan struct{} // closed when A's first batch is held
	go_     chan struct{} // closed when B is done
}

func (j *recordJudge) Decide(req JudgeRequest) (map[string]any, error) {
	j.calls++
	if j.run == "A" && j.h.Concurrent && j.calls == 1 {
		close(j.waiting)
		<-j.go_
	}
	out := map[string]any{}
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, e := range req.Entries {
		s := jiShown{Run: j.run, Law: -1, Cands: e.Candidates}
		if m := jiLaw.FindStringSubmatch(e.Repro); m != nil {
			fmt.Sscan(m[1], &s.Law)
		}
		if m := jiViolates.FindStringSubmatch(e.Repro); m != nil {
			s.Evidence = m[1]
		}
		if m := jiHistory.FindStringSubmatch(e.Repro); m != nil {
			s.Finding = strings.Contains(e.Finding, fmt.Sprintf("lib.law-%d: %s", s.Law, m[1]))
		}
		*j.shown = append(*j.shown, s)
		if jiAnswered(j.h, s.Law) {
			out[e.ID] = fmt.Sprintf("B%d", s.Law%2)
		}
	}
	return out, nil
}

func jiDriver(h jiHist, r *goracle.Recorder[jiSeen]) error {
	if h.Concurrent && !h.Same {
		r.Reach("two runs at once with different evidence")
	}
	if !h.Concurrent && h.Same {
		r.Reach("a run after another with the same evidence")
	}
	root, err := os.MkdirTemp("", "prefix-judge-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	judgeDir := filepath.Join(root, "judge", "lib")
	var mu sync.Mutex
	shown := []jiShown{}
	waiting, goA := make(chan struct{}), make(chan struct{})
	o := JudgeOptions{BatchSize: 1, Parallel: 1, Attempts: 1}
	lines := map[BugID]string{"B0": "B0 | a bug | x | abcdef12 | 2024", "B1": "B1 | a bug | x | abcdef12 | 2024"}
	ask := func(run string) (map[string]bool, error) {
		j := &recordJudge{run: run, h: h, mu: &mu, shown: &shown, waiting: waiting, go_: goA}
		return askJudge(judgeDir, "lib", j, o, jiAsks(run, h), lines)
	}
	var a, b map[string]bool
	var errA, errB error
	if h.Concurrent {
		done := make(chan struct{})
		go func() { a, errA = ask("A"); close(done) }()
		select {
		case <-waiting:
		case <-done:
		}
		b, errB = ask("B")
		close(goA)
		<-done
	} else {
		a, errA = ask("A")
		b, errB = ask("B")
	}
	if err := errorsJoin(errA, errB); err != nil {
		return err
	}
	seen := jiSeen{Shown: shown, A: jiValues(a), B: jiValues(b), Left: []string{}, LeftRuns: []string{}}
	entries, _ := os.ReadDir(judgeDir)
	pair := regexp.MustCompile(`^judge-(in|out)-.+\.json$`)
	for _, e := range entries {
		if !pair.MatchString(e.Name()) && e.Name() != "runs" {
			seen.Left = append(seen.Left, e.Name())
		}
	}
	runs, _ := os.ReadDir(filepath.Join(judgeDir, "runs"))
	for _, e := range runs {
		seen.LeftRuns = append(seen.LeftRuns, e.Name())
	}
	r.Observe("runs", seen)
	return nil
}

func errorsJoin(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

func jiValues(m map[string]bool) []bool {
	out := []bool{}
	for _, v := range m {
		out = append(out, v)
	}
	slices.SortFunc(out, func(x, y bool) int {
		if x == y {
			return 0
		}
		if !x {
			return -1
		}
		return 1
	})
	return out
}

func genJI(t *goracle.Tape) jiHist {
	return jiHist{Requests: t.Intn(4), Same: t.Intn(2) == 0, Concurrent: t.Intn(2) == 0, Partial: t.Intn(2) == 0}
}

func corruptShown(f func([]jiShown) []jiShown) func(goracle.Trace[jiSeen]) goracle.Trace[jiSeen] {
	return func(tr goracle.Trace[jiSeen]) goracle.Trace[jiSeen] {
		tr[0].Value.Shown = f(slices.Clone(tr[0].Value.Shown))
		return tr
	}
}

var prefixJudgeInputs = goracle.Property[jiHist, jiSeen]{
	ID: "bug-search.prefix.judge-inputs",
	Law: goracle.Law{Name: "concurrent inputs",
		Statement: "For every two prefix runs on one repo, concurrent or not, each run's judge is shown that run's own evidence for each of its requests, a run whose requests an earlier run had judged asks nothing, and the judge folder keeps only its verdict pairs.",
		Authority: "Upstream decision (Kyle Mathews, 2026-11-30): two prefix runs on one repo at once are supported. prefix.go askJudge doc (a run folder of its own, verdicts kept in the repo's judge folder). docs/bug-search.md, prefix judge cache.",
		Limits:    "One repo, two runs of up to three requests (none too), one request per batch, one batch at a time. A concurrent B runs whole while A's judge holds its first answer."},
	Owns: []string{"prefix.go#askJudge"},
	Cases: []goracle.Case[jiHist]{
		{Name: "three at once, other evidence", History: jiHist{Requests: 3, Concurrent: true}, Enters: []string{"two runs at once with different evidence"}},
		{Name: "three after, partial", History: jiHist{Requests: 3, Same: true, Partial: true}, Enters: []string{"a run after another with the same evidence"}},
		{Name: "none at all", History: jiHist{Concurrent: true}},
	},
	Generate: genJI, Runs: 20, Seeds: []uint64{20261201},
	States: []string{"two runs at once with different evidence", "a run after another with the same evidence"},
	Constructed: []goracle.Construction[jiHist]{
		{Name: "at once", Enters: []string{"two runs at once with different evidence"}, Build: func(h jiHist) jiHist {
			return jiHist{Requests: max(2, h.Requests), Concurrent: true, Partial: h.Partial}
		}},
		{Name: "after", Enters: []string{"a run after another with the same evidence"}, Build: func(h jiHist) jiHist {
			return jiHist{Requests: max(2, h.Requests), Same: true, Partial: h.Partial}
		}},
	},
	Model: jiModel, Driver: jiDriver,
	Calibrations: []goracle.Calibration[jiHist, jiSeen]{
		{Name: "a run's judge is shown the other run's value", Case: "three at once, other evidence", Law: "concurrent inputs", Corrupt: corruptShown(func(s []jiShown) []jiShown {
			s[len(s)-1].Evidence = `"b2"`
			return s
		})},
		{Name: "a run after another asks the same requests again", Case: "three after, partial", Law: "concurrent inputs", Corrupt: corruptShown(func(s []jiShown) []jiShown {
			return append(s, jiShown{Run: "B", Law: 0, Evidence: `"a0"`, Finding: true, Cands: map[string]string{"B0": "B0 | a bug | x | abcdef12 | 2024"}})
		})},
		{Name: "a request file left behind", Case: "three after, partial", Law: "concurrent inputs", Corrupt: func(tr goracle.Trace[jiSeen]) goracle.Trace[jiSeen] {
			tr[0].Value.LeftRuns = []string{"1f0e"}
			return tr
		}},
	},
}

func TestPrefixJudgeInputs(t *testing.T) { prefixJudgeInputs.Run(t) }

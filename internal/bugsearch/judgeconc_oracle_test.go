// This oracle owns the judge's promise to two callers that share one repo
// directory: two judgeItems calls on it, at once or one after the other, each
// judge reading its own request and each call's verdicts kept for a rerun.
// It owns judge.go#judgeItems and judge.go#judgeBatch.
//
//	go judgeItems("r", dir, itemsA, lines, ja, o)
//	go judgeItems("r", dir, itemsB, lines, jb, o)  // → before a has an answer
//	  // → each judge reads the batch of its own call
//	  // → a and b each get the verdicts their judge gave
//	judgeItems("r", dir, append(itemsA, itemsB...), lines, count, o) // → asks nothing
//
// What do two prefix runs on one repo share? The judge-in/judge-out pairs of
// the repo's judge folder. A call that named its pair by an index it found
// free would pick the index a call a moment earlier picked: its batch file
// replaces the other's before that judge reads it.
//
// The law. For every two judge calls in one repo directory, concurrent or
// not, neither replaces the other's verdicts nor reads the other's request
// (concurrent).
//
// A history is two calls' requests (one to four each, with the answer each
// gets), a batch size, the lanes each call has, how the second call starts
// (together, after, or during the first's first held batch), whether a's
// first batch fails after its judge wrote an answer file, and which call's
// held batch is answered next. The fake judge holds each batch until the
// driver releases it, then reads the batch file it was handed at that
// moment, as claude would, and answers the entries it finds there. The model
// reads the plan only.
//
// Limits: one attempt per batch, one to three lanes per call, the two calls'
// requests are different repros except b's first when a's first batch fails.
package bugsearch

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

var concValues = []string{"K1", "K2", "none"}

type concPlan struct {
	A, B                       []int // per request: an index into concValues
	BatchSize, Parallel, Start int   // Start: 0 together, 1 after, 2 during
	Fail                       bool
	Order                      []bool // true: answer b's batch next
}

type concSeen struct {
	A, B, Rerun []string // "<repro> <answer>", sorted
	MissA       int
	MissB       int
	Foreign     int
	RerunAsked  int
}

func concPath(p concPlan, call string, i int) string {
	if p.Fail && call == "b" && i == 0 {
		return "repros/famA/a0.txt"
	}
	return fmt.Sprintf("repros/famA/%s%d.txt", call, i)
}

// concRequests: each repro and its answer. A repro b shares with a gets a's answer.
func concRequests(p concPlan, call string) [][2]string {
	vals := map[string][]int{"a": p.A, "b": p.B}[call]
	var out [][2]string
	for i, v := range vals {
		if p.Fail && call == "b" && i == 0 {
			v = p.A[0]
		}
		out = append(out, [2]string{concPath(p, call, i), concValues[v]})
	}
	return out
}

func concLines(rs [][2]string) []string {
	out := []string{}
	for _, r := range rs {
		out = append(out, r[0]+" "+r[1])
	}
	slices.Sort(out)
	return out
}

func concModel(p concPlan) goracle.Trace[concSeen] {
	a, b := concRequests(p, "a"), concRequests(p, "b")
	failed := 0
	if p.Fail {
		failed = min(p.BatchSize, len(a))
	}
	kept := a[failed:]
	answered := map[string]string{}
	for _, r := range append(slices.Clone(kept), b...) {
		answered[r[0]] = r[1]
	}
	asked := 0
	for _, r := range append(slices.Clone(a), b...) {
		if _, ok := answered[r[0]]; !ok {
			asked++
		}
	}
	var rerun [][2]string
	for k, v := range answered {
		rerun = append(rerun, [2]string{k, v})
	}
	return goracle.Trace[concSeen]{{Checkpoint: "calls", Value: concSeen{
		A: concLines(kept), B: concLines(b), Rerun: concLines(rerun), MissA: failed, RerunAsked: asked,
	}}}
}

type heldBatch struct {
	call  string
	req   JudgeRequest
	reply chan error
	out   map[string]any
}

type holdJudge struct {
	call string
	fail string // the repro whose batch fails after writing an answer file
	held chan *heldBatch
	ans  map[string]string
}

func (j holdJudge) Decide(req JudgeRequest) (map[string]any, error) {
	h := &heldBatch{call: j.call, req: req, reply: make(chan error)}
	fails := slices.ContainsFunc(req.Entries, func(e JudgeEntry) bool { return e.ID == j.fail })
	if fails {
		wrong := map[string]any{}
		for _, e := range req.Entries {
			// An answer no judge gives for that repro.
			wrong[e.ID] = "K2"
			if j.ans[e.ID] == "K2" {
				wrong[e.ID] = "K1"
			}
		}
		data, _ := json.Marshal(wrong)
		if err := os.WriteFile(req.OutPath, data, 0o644); err != nil {
			return nil, err
		}
	}
	j.held <- h
	if err := <-h.reply; err != nil {
		return nil, err
	}
	if fails {
		return nil, errors.New("the judge passed its limit")
	}
	return h.out, nil
}

type countJudge struct {
	mu    sync.Mutex
	asked int
}

func (j *countJudge) Decide(req JudgeRequest) (map[string]any, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.asked += len(req.Entries)
	return map[string]any{}, nil
}

func concDriver(p concPlan, r *goracle.Recorder[concSeen]) error {
	reachConc(p, r)
	root, err := os.MkdirTemp("", "judge-concurrent-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	here := filepath.Join(root, "r")
	if err := os.MkdirAll(filepath.Join(here, "repros", "famA"), 0o755); err != nil {
		return err
	}
	ans := map[string]string{}
	items := map[string][]PendingItem{}
	for _, call := range []string{"a", "b"} {
		for _, rq := range concRequests(p, call) {
			file := filepath.Join(here, rq[0])
			ans[file] = rq[1]
			if err := os.WriteFile(file, []byte("the repro of "+rq[0]+"\n"), 0o644); err != nil {
				return err
			}
			items[call] = append(items[call], PendingItem{Repro: file})
		}
	}
	lines := map[BugID]string{"K1": "K1 | one bug", "K2": "K2 | another bug"}
	o := JudgeOptions{BatchSize: p.BatchSize, Parallel: p.Parallel, Attempts: 1}
	held := make(chan *heldBatch)
	failing := ""
	if p.Fail {
		failing = filepath.Join(here, concPath(p, "a", 0))
	}
	type result struct {
		verdict map[string]any
		missing int
		err     error
	}
	results := map[string]*result{}
	var wg sync.WaitGroup
	start := func(call string) {
		res := &result{}
		results[call] = res
		wg.Add(1)
		go func() {
			defer wg.Done()
			j := holdJudge{call: call, held: held, ans: ans}
			if call == "a" {
				j.fail = failing
			}
			res.verdict, res.missing, res.err = judgeItems("r", here, items[call], lines, j, o)
		}()
	}
	var pending []*heldBatch
	foreign, step := 0, 0
	release := func(h *heldBatch) {
		var read []JudgeEntry
		data, _ := os.ReadFile(h.req.InPath)
		_ = json.Unmarshal(data, &read)
		handed := map[string]bool{}
		for _, e := range h.req.Entries {
			handed[e.ID] = true
		}
		h.out = map[string]any{}
		for _, e := range read {
			if !handed[e.ID] {
				foreign++
			}
			h.out[e.ID] = ans[e.ID]
		}
		if len(read) != len(handed) {
			foreign++
		}
		h.reply <- nil
	}
	// collect takes what is held now, waiting up to d for a first batch.
	collect := func(d time.Duration) {
		timer := time.After(d)
		for {
			select {
			case h := <-held:
				pending = append(pending, h)
				timer = time.After(2 * time.Millisecond)
			case <-timer:
				return
			}
		}
	}
	drain := func() error {
		done := make(chan struct{})
		go func() { wg.Wait(); close(done) }()
		for idle := time.Now(); ; {
			select {
			case <-done:
				return nil
			default:
			}
			collect(5 * time.Millisecond)
			if len(pending) == 0 {
				if time.Since(idle) > 10*time.Second {
					return errors.New("the calls are stuck with no batch held")
				}
				continue
			}
			idle = time.Now()
			want := "a"
			if step < len(p.Order) && p.Order[step] {
				want = "b"
			}
			step++
			at := max(0, slices.IndexFunc(pending, func(h *heldBatch) bool { return h.call == want }))
			h := pending[at]
			pending = slices.Delete(pending, at, at+1)
			release(h)
		}
	}
	switch p.Start {
	case 0:
		start("a")
		start("b")
	case 1:
		start("a")
		if err := drain(); err != nil {
			return err
		}
		start("b")
	case 2:
		t0 := time.Now()
		start("a")
		for !slices.ContainsFunc(pending, func(h *heldBatch) bool {
			return h.call == "a" && (failing == "" || slices.ContainsFunc(h.req.Entries, func(e JudgeEntry) bool { return e.ID == failing }))
		}) {
			if time.Since(t0) > 10*time.Second {
				return errors.New("call a never handed its first batch")
			}
			collect(time.Second)
		}
		start("b")
	}
	if err := drain(); err != nil {
		return err
	}
	for _, res := range results {
		if res.err != nil {
			return res.err
		}
	}
	view := func(v map[string]any) []string {
		out := []string{}
		for id, x := range v {
			rel, _ := filepath.Rel(here, id)
			out = append(out, fmt.Sprintf("%s %v", filepath.ToSlash(rel), x))
		}
		slices.Sort(out)
		return out
	}
	count := &countJudge{}
	again, _, err := judgeItems("r", here, append(slices.Clone(items["a"]), items["b"]...), lines, count, o)
	if err != nil {
		return err
	}
	r.Observe("calls", concSeen{A: view(results["a"].verdict), B: view(results["b"].verdict), Rerun: view(again),
		MissA: results["a"].missing, MissB: results["b"].missing, Foreign: foreign, RerunAsked: count.asked})
	return nil
}

func reachConc(p concPlan, r *goracle.Recorder[concSeen]) {
	switch {
	case p.Start == 0:
		r.Reach("two calls at once")
		if len(p.A) > p.BatchSize*p.Parallel && len(p.B) > p.BatchSize*p.Parallel {
			r.Reach("two calls at once, each with more batches than lanes")
		}
	case p.Start == 1:
		r.Reach("one call after the other")
	case p.Fail:
		r.Reach("a call that starts while another's failing batch has written its answer")
	}
}

func genConc(t *goracle.Tape) concPlan {
	vals := func() []int {
		n := 1 + t.Intn(4)
		out := make([]int, n)
		for i := range out {
			out[i] = t.Intn(3)
		}
		return out
	}
	p := concPlan{A: vals(), B: vals(), BatchSize: 1 + t.Intn(3), Parallel: 1 + t.Intn(3), Start: t.Intn(3), Fail: t.Intn(2) == 0}
	n := t.Intn(9)
	for range n {
		p.Order = append(p.Order, t.Intn(2) == 0)
	}
	return p
}

var concStates = []string{"two calls at once", "one call after the other", "two calls at once, each with more batches than lanes", "a call that starts while another's failing batch has written its answer"}

var concTogether = concPlan{A: []int{0, 2, 1}, B: []int{1, 0}, BatchSize: 1, Parallel: 2, Order: []bool{true, false, true}}

var judgeConcurrent = goracle.Property[concPlan, concSeen]{
	ID: "bug-search.judge.concurrent",
	Law: goracle.Law{Name: "concurrent",
		Statement: "For every two judge calls in one repo directory, concurrent or not, neither replaces the other's verdicts nor reads the other's request.",
		Authority: "Upstream decision (Kyle Mathews, 2026-11-30): two prefix runs on one repo at once are supported, and each batch names its pair by an id no other batch has. judge.go judgeBatch (each asking batch claims a pair id no other call has).",
		Limits:    "One attempt per batch, one to three lanes per call, up to four requests per call, in one process. Which held batch arrives first is up to the scheduler."},
	Owns: []string{"judge.go#judgeItems", "judge.go#judgeBatch"},
	Cases: []goracle.Case[concPlan]{
		{Name: "three and two at once", History: concTogether, Enters: []string{"two calls at once"}},
		{Name: "a failing batch during", History: concPlan{A: []int{0, 1}, B: []int{2, 1}, BatchSize: 1, Parallel: 1, Start: 2, Fail: true, Order: []bool{true}}, Enters: []string{"a call that starts while another's failing batch has written its answer"}},
	},
	Generate: genConc, Runs: 40, Seeds: []uint64{20261130},
	States: concStates,
	Constructed: []goracle.Construction[concPlan]{
		{Name: "together", Enters: []string{"two calls at once"}, Build: func(p concPlan) concPlan { p.Start = 0; return p }},
		{Name: "after", Enters: []string{"one call after the other"}, Build: func(p concPlan) concPlan { p.Start = 1; return p }},
		{Name: "failed during", Enters: []string{"a call that starts while another's failing batch has written its answer"}, Build: func(p concPlan) concPlan { p.Start, p.Fail = 2, true; return p }},
		{Name: "many batches", Enters: []string{"two calls at once, each with more batches than lanes", "two calls at once"}, Build: func(p concPlan) concPlan {
			p.Start, p.BatchSize, p.Parallel = 0, 1, 1
			p.A = append([]int{0, 2}, p.A[:min(2, len(p.A))]...)
			p.B = append([]int{1, 0}, p.B[:min(2, len(p.B))]...)
			return p
		}},
	},
	Model: concModel, Driver: concDriver,
	Calibrations: []goracle.Calibration[concPlan, concSeen]{
		{Name: "a rerun that asks for verdicts a concurrent call wrote", Case: "three and two at once", Law: "concurrent", Corrupt: func(tr goracle.Trace[concSeen]) goracle.Trace[concSeen] {
			tr[0].Value.RerunAsked = 1
			return tr
		}},
		{Name: "a judge that read the other call's batch", Case: "three and two at once", Law: "concurrent", Corrupt: func(tr goracle.Trace[concSeen]) goracle.Trace[concSeen] {
			tr[0].Value.Foreign = 1
			return tr
		}},
		{Name: "the rejected answer kept", Case: "a failing batch during", Law: "concurrent", Corrupt: func(tr goracle.Trace[concSeen]) goracle.Trace[concSeen] {
			tr[0].Value.B[0] = "repros/famA/a0.txt K2"
			return tr
		}},
	},
}

func TestJudgeConcurrent(t *testing.T) { judgeConcurrent.Run(t) }

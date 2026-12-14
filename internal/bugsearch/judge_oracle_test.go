// This oracle owns the judge's promise to its caller: which requests go out
// in which batches and attempts, what counts as an answer, what is counted
// missing, and what the two judges that do not answer from a fake do. It
// owns judge.go#judgeItems, judge.go#CacheOnlyJudge.Decide and
// judge.go#ClaudeJudge.Decide.
//
//	judgeItems("r", dir, items, lines, judge, JudgeOptions{BatchSize: 12, Parallel: 6, Attempts: 2})
//	    // → each request asked at most once per attempt, in batches of at most 12
//	    // → a retry asks only what the first try left unanswered; missing counts what no try answered
//	judgeItems(..., JudgeOptions{BatchSize: 0}) // → error naming 0
//	CacheOnlyJudge{}.Decide(req)                // → no answer, and no model process starts
//	ClaudeJudge{Bin: "claude"}.Decide(req)      // → the object `claude -p --model haiku` wrote; error when none
//
// Why must a retry not ask the whole batch again? The first try's answers
// would be replaced by whatever the second try says, or lost when it fails,
// and each retry would cost a full batch.
//
// The batches cut the requests by the batch size; the attempts are the tries,
// each asking what is still unanswered and keeping what it has; an answer is
// an object the judge returns without error.
//
// The laws. For every set of requests, each request is sent at most once per
// attempt, in batches no larger than the batch size; a retry asks only the
// unanswered ones and keeps earlier answers; an error or no object counts as
// no answer; the unanswered count is missing (batches and retries). For every
// batch size below 1, judgeItems fails naming it (batch size). The cache-only
// judge gives no answer and starts no process (cache-only). The Claude judge
// runs `claude -p` with the haiku model and Read,Write tools on the batch
// file; its answer is the object written, an error when none or when its time
// limit stopped it, whatever its exit code (claude).
//
// The model gives each request a reply per attempt and each attempt one fate
// for all its calls, so the expected verdicts do not depend on the cut. The
// fake judge reads the batch file it is handed and compares it with the
// request. The Claude cases run a fake `claude` script that logs its argv.
//
// Limits: seven requests, batch sizes to 8, three attempts. Budget and the
// model name beyond haiku are not checked.
package bugsearch

import (
	"errors"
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

// writeItems writes request i as <run>/lib/repros/B1/r<i>.txt with text and
// its finding row, and returns them as pending items.
func writeItems(run string, texts []string) ([]PendingItem, error) {
	var items []PendingItem
	var rows strings.Builder
	for i, text := range texts {
		file := filepath.Join(run, "lib", "repros", "B1", fmt.Sprintf("r%d.txt", i))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			return nil, err
		}
		fmt.Fprintf(&rows, "| r%d | finding %d |\n", i, i)
		items = append(items, PendingItem{Repro: file, Candidates: []BugID{"B1"}})
	}
	if err := os.MkdirAll(filepath.Join(run, "lib", "out"), 0o755); err != nil {
		return nil, err
	}
	return items, os.WriteFile(filepath.Join(run, "lib", "out", "B1.md"), []byte(rows.String()), 0o644)
}

// Replies and fates of a batch history.
const (
	replyID = iota
	replyNone
	replyOmit
)

const (
	fateAnswer = iota
	fateError
	fateNil
)

type batchHistory struct {
	// Replies[attempt][request]; Fates[attempt].
	Replies   [][]int
	Fates     []int
	BatchSize int
	Parallel  int
}

type batchSeen struct {
	Verdicts map[string]any
	Missing  int
	// Asked[attempt] are the requests sent that attempt, sorted.
	Asked     [][]string
	TooBig    bool
	Repeated  bool
	FileIsReq bool
}

// fakeJudge answers per the plan and records what it was sent.
type fakeJudge struct {
	mu      sync.Mutex
	h       batchHistory
	asked   map[int][]string
	tooBig  bool
	fileBad bool
}

func (j *fakeJudge) Decide(req JudgeRequest) (map[string]any, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	var inFile []JudgeEntry
	if !validEntries(must2(os.ReadFile(req.InPath)), &inFile) || !slices.EqualFunc(inFile, req.Entries, func(a, b JudgeEntry) bool { return a.ID == b.ID && a.Repro == b.Repro }) {
		j.fileBad = true
	}
	j.tooBig = j.tooBig || len(req.Entries) > j.h.BatchSize
	out := map[string]any{}
	for _, e := range req.Entries {
		var i int
		fmt.Sscanf(filepath.Base(e.ID), "r%d.txt", &i)
		j.asked[req.Attempt] = append(j.asked[req.Attempt], fmt.Sprintf("r%d", i))
		switch j.h.Replies[req.Attempt][i] {
		case replyID:
			out[e.ID] = "B1"
		case replyNone:
			out[e.ID] = "none"
		}
	}
	switch j.h.Fates[req.Attempt] {
	case fateError:
		return out, errors.New("judge crashed")
	case fateNil:
		return nil, nil
	}
	return out, nil
}

func must2(b []byte, _ error) []byte { return b }

// batchModel: a request is asked on each attempt until one answers it.
func batchModel(h batchHistory) goracle.Trace[batchSeen] {
	n := len(h.Replies[0])
	want := batchSeen{Verdicts: map[string]any{}, Asked: [][]string{}, FileIsReq: true}
	open := make([]bool, n)
	for i := range open {
		open[i] = true
	}
	for a, fate := range h.Fates {
		var asked []string
		for i := range n {
			if !open[i] {
				continue
			}
			asked = append(asked, fmt.Sprintf("r%d", i))
			if fate == fateAnswer && h.Replies[a][i] != replyOmit {
				open[i] = false
				want.Verdicts[fmt.Sprintf("r%d", i)] = map[int]any{replyID: "B1", replyNone: "none"}[h.Replies[a][i]]
			}
		}
		if len(asked) == 0 {
			break
		}
		want.Asked = append(want.Asked, asked)
	}
	for _, o := range open {
		if o {
			want.Missing++
		}
	}
	return goracle.Trace[batchSeen]{{Checkpoint: "judged", Value: want}}
}

func batchDriver(h batchHistory, r *goracle.Recorder[batchSeen]) error {
	dir, err := os.MkdirTemp("", "judge-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	texts := make([]string, len(h.Replies[0]))
	for i := range texts {
		texts[i] = fmt.Sprintf("Law: request %d", i)
	}
	items, err := writeItems(filepath.Join(dir, "run"), texts)
	if err != nil {
		return err
	}
	if len(items) > h.BatchSize {
		r.Reach("more requests than one batch")
	}
	if slices.Contains(h.Fates[:len(h.Fates)-1], fateError) || slices.Contains(h.Fates[:len(h.Fates)-1], fateNil) {
		r.Reach("a retry after a failed try")
	}
	// The caller makes the judge folder, as askJudge does.
	if err := os.MkdirAll(filepath.Join(dir, "judge"), 0o755); err != nil {
		return err
	}
	j := &fakeJudge{h: h, asked: map[int][]string{}}
	verdict, missing, err := judgeItems("lib", filepath.Join(dir, "judge"), items, map[BugID]string{"B1": "B1 | x"}, j,
		JudgeOptions{BatchSize: h.BatchSize, Parallel: h.Parallel, Attempts: len(h.Fates)})
	if err != nil {
		return err
	}
	got := batchSeen{Verdicts: map[string]any{}, Missing: missing, Asked: [][]string{}, TooBig: j.tooBig, FileIsReq: !j.fileBad}
	for k, v := range verdict {
		got.Verdicts[strings.TrimSuffix(filepath.Base(k), ".txt")] = v
	}
	for a := 0; a < len(h.Fates) && len(j.asked[a]) > 0; a++ {
		s := slices.Clone(j.asked[a])
		slices.Sort(s)
		got.Repeated = got.Repeated || len(slices.Compact(slices.Clone(s))) != len(s)
		got.Asked = append(got.Asked, s)
	}
	r.Observe("judged", got)
	return nil
}

func genBatch(t *goracle.Tape) batchHistory {
	n, attempts := 1+t.Intn(7), 1+t.Intn(3)
	h := batchHistory{BatchSize: 1 + t.Intn(8), Parallel: 1 + t.Intn(3)}
	for range attempts {
		row := make([]int, n)
		for i := range row {
			row[i] = t.Intn(3)
		}
		h.Replies = append(h.Replies, row)
		h.Fates = append(h.Fates, []int{fateAnswer, fateAnswer, fateError, fateNil}[t.Intn(4)])
	}
	return h
}

var batchWitness = batchHistory{BatchSize: 2, Parallel: 2, Fates: []int{fateAnswer, fateError, fateAnswer},
	Replies: [][]int{{replyID, replyOmit, replyNone, replyOmit, replyOmit}, {replyID, replyID, replyID, replyID, replyID}, {replyNone, replyID, replyID, replyOmit, replyID}}}

var judgeBatches = goracle.Property[batchHistory, batchSeen]{
	ID: "bug-search.judge.batches-and-retries",
	Law: goracle.Law{Name: "batches and retries",
		Statement: "For every set of requests, each request is sent at most once per attempt, in batches no larger than the batch size; a retry asks only the unanswered ones and keeps earlier answers; an error or no object counts as no answer; and the unanswered count is missing.",
		Authority: "judge.go header (a batch it does not answer in full is asked again about its unanswered entries only); docs/bug-search.md (the count of unanswered requests); upstream bug-search.judge.batches-and-retries.",
		Limits:    "Up to seven requests, three attempts, batch sizes up to 8. Faults are per attempt, so any cut is accepted."},
	Owns:     []string{"judge.go#judgeItems"},
	Cases:    []goracle.Case[batchHistory]{{Name: "witness", History: batchWitness, Enters: []string{"more requests than one batch", "a retry after a failed try"}}},
	Generate: genBatch, Runs: 60, Seeds: []uint64{20261124},
	States: []string{"more requests than one batch", "a retry after a failed try"},
	Constructed: []goracle.Construction[batchHistory]{{Name: "small batches, failed first try", Enters: []string{"more requests than one batch", "a retry after a failed try"}, Build: func(h batchHistory) batchHistory {
		h.BatchSize = 1
		row := make([]int, max(2, len(h.Replies[0])))
		h.Replies = [][]int{row, row}
		h.Fates = []int{fateError, fateAnswer}
		return h
	}}},
	Model: batchModel, Driver: batchDriver,
	Calibrations: []goracle.Calibration[batchHistory, batchSeen]{
		{Name: "retry asks all", Case: "witness", Law: "batches and retries", Corrupt: func(tr goracle.Trace[batchSeen]) goracle.Trace[batchSeen] {
			tr[0].Value.Asked[1] = []string{"r0", "r1", "r2", "r3", "r4"}
			return tr
		}},
		{Name: "error answer kept", Case: "witness", Law: "batches and retries", Corrupt: func(tr goracle.Trace[batchSeen]) goracle.Trace[batchSeen] {
			tr[0].Value.Verdicts["r1"], tr[0].Value.Missing = "B1", 0
			return tr
		}},
	},
}

type sizeSeen struct{ Failed, Named bool }

func batchSizeDriver(size int, r *goracle.Recorder[sizeSeen]) error {
	if size < 1 {
		r.Reach("a batch size below 1")
	}
	dir, err := os.MkdirTemp("", "size-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	items, err := writeItems(dir, []string{"x"})
	if err != nil {
		return err
	}
	_, _, err = judgeItems("lib", dir, items, map[BugID]string{"B1": "B1 | x"}, CacheOnlyJudge{}, JudgeOptions{BatchSize: size, Parallel: 1, Attempts: 1})
	r.Observe("size", sizeSeen{Failed: err != nil, Named: err != nil && strings.Contains(err.Error(), fmt.Sprint(size))})
	return nil
}

var judgeBatchSize = goracle.Property[int, sizeSeen]{
	ID: "bug-search.judge.batch-size",
	Law: goracle.Law{Name: "batch size",
		Statement: "For every batch size below 1, judgeItems fails with an error that names the batch size.",
		Authority: "Upstream decision (Kyle Mathews, 2026-11-24): judgeItems with a batch size below 1 throws, naming the batch size; judge.go judgeItems.",
		Limits:    "0, -1 and -7, with 1 as the control. Go's int has no fraction."},
	Owns:   []string{"judge.go#judgeItems"},
	Cases:  []goracle.Case[int]{{Name: "zero", History: 0, Enters: []string{"a batch size below 1"}}, {Name: "minus one", History: -1, Enters: []string{"a batch size below 1"}}, {Name: "minus seven", History: -7, Enters: []string{"a batch size below 1"}}, {Name: "one", History: 1}},
	States: []string{"a batch size below 1"},
	Model: func(size int) goracle.Trace[sizeSeen] {
		return goracle.Trace[sizeSeen]{{Checkpoint: "size", Value: sizeSeen{Failed: size < 1, Named: size < 1}}}
	},
	Driver: batchSizeDriver,
	Calibrations: []goracle.Calibration[int, sizeSeen]{{Name: "zero taken as one", Case: "zero", Law: "batch size", Corrupt: func(tr goracle.Trace[sizeSeen]) goracle.Trace[sizeSeen] {
		tr[0].Value = sizeSeen{}
		return tr
	}}},
}

type cacheOnlySeen struct {
	NoAnswer  bool
	Processes int
	Missing   int
}

// cacheOnlyDriver asks the cache-only judge directly and through judgeItems,
// with a logging `claude` first on PATH.
func cacheOnlyDriver(n int, r *goracle.Recorder[cacheOnlySeen]) error {
	dir, err := os.MkdirTemp("", "cacheonly-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	log := filepath.Join(dir, "spawned")
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\necho x >> '"+log+"'\n"), 0o755); err != nil {
		return err
	}
	path := os.Getenv("PATH")
	defer os.Setenv("PATH", path)
	os.Setenv("PATH", bin+string(os.PathListSeparator)+path)
	texts := make([]string, n)
	items, err := writeItems(filepath.Join(dir, "run"), texts)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, "judge"), 0o755); err != nil {
		return err
	}
	answer, derr := CacheOnlyJudge{}.Decide(JudgeRequest{Repo: "lib", InPath: filepath.Join(dir, "in.json"), OutPath: filepath.Join(dir, "out.json")})
	got := cacheOnlySeen{NoAnswer: derr != nil || len(answer) == 0}
	_, got.Missing, err = judgeItems("lib", filepath.Join(dir, "judge"), items, map[BugID]string{"B1": "B1 | x"}, CacheOnlyJudge{}, JudgeOptions{BatchSize: 2, Parallel: 2, Attempts: 2})
	if err != nil {
		return err
	}
	data, _ := os.ReadFile(log)
	got.Processes = strings.Count(string(data), "x")
	r.Observe("cache-only", got)
	return nil
}

var judgeCacheOnly = goracle.Property[int, cacheOnlySeen]{
	ID: "bug-search.judge.cache-only",
	Law: goracle.Law{Name: "cache-only",
		Statement: "The cache-only judge never asks: for every request it gives no answer, and no model process starts.",
		Authority: "docs/bug-search.md --judge cache-only; judge.go CacheOnlyJudge doc; upstream bug-search.judge.cache-only (an error or an empty object are both no answer).",
		Limits:    "An empty cache; reuse from a filled cache is bug-search.judge.cache's."},
	Owns:  []string{"judge.go#CacheOnlyJudge.Decide"},
	Cases: []goracle.Case[int]{{Name: "three", History: 3}, {Name: "none", History: 0}},
	Model: func(n int) goracle.Trace[cacheOnlySeen] {
		return goracle.Trace[cacheOnlySeen]{{Checkpoint: "cache-only", Value: cacheOnlySeen{NoAnswer: true, Missing: n}}}
	},
	Driver: cacheOnlyDriver,
	Calibrations: []goracle.Calibration[int, cacheOnlySeen]{{Name: "asks the model", Case: "three", Law: "cache-only", Corrupt: func(tr goracle.Trace[cacheOnlySeen]) goracle.Trace[cacheOnlySeen] {
		tr[0].Value.Processes = 2
		return tr
	}}},
}

// What the fake claude writes, and its exit code.
type claudeHistory struct {
	Writes string // "object", "array", "string", "null", "nothing", "hang"
	Exit   int
}

type claudeSeen struct {
	Answer           map[string]any
	Failed           bool
	Haiku, Tools, P  bool
	ReadsBatch, Hung bool
}

func claudeModel(h claudeHistory) goracle.Trace[claudeSeen] {
	want := claudeSeen{Failed: h.Writes != "object", Haiku: true, Tools: true, P: true, ReadsBatch: true}
	if !want.Failed {
		want.Answer = map[string]any{"r0": "B1"}
	}
	return goracle.Trace[claudeSeen]{{Checkpoint: "claude", Value: want}}
}

func claudeDriver(h claudeHistory, r *goracle.Recorder[claudeSeen]) error {
	dir, err := os.MkdirTemp("", "claude-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	body := map[string]string{"object": `{"r0": "B1"}`, "array": `["B1"]`, "string": `"B1"`, "null": `null`}[h.Writes]
	write := ""
	if body != "" {
		write = fmt.Sprintf("printf '%%s' '%s' > \"$out\"\n", body)
	}
	if h.Writes == "hang" {
		r.Reach("a call past its limit")
		write = "sleep 30\n"
	}
	script := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"$@\" > '%s/argv'\nout=$(printf '%%s' \"$2\" | sed -n 's/.*Write \\(.*\\) as a JSON object.*/\\1/p')\n%sexit %d\n", dir, write, h.Exit)
	bin := filepath.Join(dir, "claude")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		return err
	}
	in := filepath.Join(dir, "judge-in-x.json")
	if err := os.WriteFile(in, []byte("[]"), 0o644); err != nil {
		return err
	}
	answer, derr := ClaudeJudge{Bin: bin, Timeout: 2 * time.Second}.Decide(JudgeRequest{InPath: in, OutPath: filepath.Join(dir, "judge-answer-x.json")})
	argv, _ := os.ReadFile(filepath.Join(dir, "argv"))
	args := strings.Split(string(argv), "\n")
	got := claudeSeen{Answer: answer, Failed: derr != nil, P: slices.Contains(args, "-p"),
		Haiku: slices.Index(args, "--model") >= 0 && slices.Index(args, "--model")+1 < len(args) && args[slices.Index(args, "--model")+1] == "haiku",
		Tools: slices.Contains(args, "Read,Write"), ReadsBatch: strings.Contains(string(argv), in)}
	if derr != nil {
		got.Answer = nil
	}
	r.Observe("claude", got)
	return nil
}

var judgeClaude = goracle.Property[claudeHistory, claudeSeen]{
	ID: "bug-search.judge.claude",
	Law: goracle.Law{Name: "claude",
		Statement: "For every batch, the Claude judge runs claude -p with the haiku model alias on the batch file, with the Read,Write tools, and its answer is the object the process writes: decide returns that object, and fails when no object was written; a call past its time limit gives no answer; the exit code does not change the answer.",
		Authority: "docs/bug-search.md --judge claude; judge.go ClaudeJudge doc; upstream bug-search.judge.claude.",
		Limits:    "A 2 s limit for the call that hangs. The budget and the model name beyond haiku are not checked."},
	Owns: []string{"judge.go#ClaudeJudge.Decide"},
	Cases: []goracle.Case[claudeHistory]{
		{Name: "object", History: claudeHistory{Writes: "object"}}, {Name: "object then exit 3", History: claudeHistory{Writes: "object", Exit: 3}},
		{Name: "array", History: claudeHistory{Writes: "array"}}, {Name: "string", History: claudeHistory{Writes: "string"}},
		{Name: "null", History: claudeHistory{Writes: "null"}}, {Name: "nothing", History: claudeHistory{Writes: "nothing", Exit: 1}},
		{Name: "hang", History: claudeHistory{Writes: "hang"}, Enters: []string{"a call past its limit"}},
	},
	States: []string{"a call past its limit"},
	Model:  claudeModel, Driver: claudeDriver,
	Calibrations: []goracle.Calibration[claudeHistory, claudeSeen]{
		{Name: "array taken", Case: "array", Law: "claude", Corrupt: func(tr goracle.Trace[claudeSeen]) goracle.Trace[claudeSeen] {
			tr[0].Value = claudeSeen{Answer: map[string]any{}, Haiku: true, Tools: true, P: true, ReadsBatch: true}
			return tr
		}},
		{Name: "another model", Case: "object", Law: "claude", Corrupt: func(tr goracle.Trace[claudeSeen]) goracle.Trace[claudeSeen] {
			tr[0].Value.Haiku = false
			return tr
		}},
	},
}

func TestJudgeBatchesAndRetries(t *testing.T) { judgeBatches.Run(t) }
func TestJudgeBatchSize(t *testing.T)         { judgeBatchSize.Run(t) }
func TestJudgeCacheOnly(t *testing.T)         { judgeCacheOnly.Run(t) }
func TestJudgeClaude(t *testing.T)            { judgeClaude.Run(t) }

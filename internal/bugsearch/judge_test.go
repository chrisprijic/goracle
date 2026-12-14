package bugsearch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// scriptedJudge answers by attempt: answers[attempt] maps an entry's file name to its answer.
type scriptedJudge struct {
	mu      sync.Mutex
	answers []map[string]any
	asked   [][]string
	failAt  int
}

func (j *scriptedJudge) Decide(_ context.Context, req JudgeRequest) (map[string]any, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	var names []string
	out := map[string]any{}
	for _, e := range req.Entries {
		name := filepath.Base(e.ID)
		names = append(names, name)
		if req.Attempt < len(j.answers) {
			if v, ok := j.answers[req.Attempt][name]; ok {
				out[e.ID] = v
			}
		}
	}
	j.asked = append(j.asked, names)
	// A judge that wrote its answer file and then failed leaves no verdict.
	_ = os.WriteFile(req.OutPath, []byte(`{"x":"B1"}`), 0o644)
	if req.Attempt+1 == j.failAt {
		return out, errors.New("judge crashed")
	}
	return out, nil
}

func pending(t *testing.T, run string, names ...string) []PendingItem {
	var items []PendingItem
	for _, n := range names {
		p := filepath.Join(run, "lib", "repros", "B1", n)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("Law: "+n), 0o644); err != nil {
			t.Fatal(err)
		}
		items = append(items, PendingItem{Repro: p, Candidates: []BugID{"B1"}})
	}
	return items
}

func TestJudgeRetriesOnlyUnansweredAndKeepsVerdicts(t *testing.T) {
	dir := t.TempDir()
	lines := map[BugID]string{"B1": "B1 | line"}
	items := pending(t, filepath.Join(t.TempDir(), "run1"), "a.txt", "b.txt", "c.txt")
	j := &scriptedJudge{answers: []map[string]any{{"a.txt": "B1"}, {"b.txt": "none"}}}
	got, missing, err := judgeItems(t.Context(), "lib", dir, items, lines, j, JudgeOptions{BatchSize: 2, Parallel: 1, Attempts: 2})
	if err != nil {
		t.Fatal(err)
	}
	if missing != 1 || got[items[0].Repro] != "B1" || got[items[1].Repro] != "none" {
		t.Fatalf("got %v missing %d", got, missing)
	}
	if strings.Join(flatten(j.asked), " ") != "a.txt b.txt b.txt c.txt c.txt" {
		t.Fatalf("asked %v", j.asked)
	}
	if answers, _ := filepath.Glob(filepath.Join(dir, "judge-answer-*")); len(answers) != 0 {
		t.Fatalf("answer files left: %v", answers)
	}
	// A copied run folder still hits the verdicts: the key holds the path from <repo> on.
	again := pending(t, filepath.Join(t.TempDir(), "run2"), "a.txt", "b.txt", "c.txt")
	j2 := &scriptedJudge{answers: []map[string]any{{"c.txt": "B1"}}}
	got, missing, err = judgeItems(t.Context(), "lib", dir, again, lines, j2, JudgeOptions{BatchSize: 12, Parallel: 3, Attempts: 2})
	if err != nil || missing != 0 || len(got) != 3 || strings.Join(flatten(j2.asked), " ") != "c.txt" {
		t.Fatalf("got %v missing %d asked %v err %v", got, missing, j2.asked, err)
	}
	cached, _, err := judgeItems(t.Context(), "lib", dir, again, lines, CacheOnlyJudge{}, JudgeOptions{BatchSize: 1, Parallel: 2, Attempts: 2})
	if err != nil || len(cached) != 3 {
		t.Fatalf("cache-only: %v %v", cached, err)
	}
}

func TestJudgeFailureGivesNoAnswer(t *testing.T) {
	items := pending(t, t.TempDir(), "a.txt")
	j := &scriptedJudge{answers: []map[string]any{{"a.txt": "B1"}}, failAt: 1}
	got, missing, err := judgeItems(t.Context(), "lib", t.TempDir(), items, map[BugID]string{"B1": "x"}, j, JudgeOptions{BatchSize: 1, Parallel: 1, Attempts: 1})
	if err != nil || missing != 1 || len(got) != 0 {
		t.Fatalf("got %v missing %d err %v", got, missing, err)
	}
	if _, _, err := judgeItems(t.Context(), "lib", t.TempDir(), items, nil, j, JudgeOptions{BatchSize: 0}); err == nil {
		t.Fatal("batch size 0 accepted")
	}
}

func TestJudgeEntryReadsFindingAndCandidates(t *testing.T) {
	run := filepath.Join(t.TempDir(), "lib")
	items := pending(t, filepath.Dir(run), "abc.txt")
	if err := os.MkdirAll(filepath.Join(run, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(run, "out", "B1.md"), []byte("00:00 | other | x |\n00:00 | abc | the finding |\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e, err := judgeEntry(PendingItem{Repro: items[0].Repro}, map[BugID]string{"B1": "one", "B2": "two"})
	if err != nil || e.Finding != "00:00 | abc | the finding |" || len(e.Candidates) != 2 || e.Repro != "Law: abc.txt" {
		t.Fatalf("%+v %v", e, err)
	}
	if relativeID(items[0].Repro) != "lib/repros/B1/abc.txt" {
		t.Fatal(relativeID(items[0].Repro))
	}
}

func flatten(xs [][]string) []string {
	var out []string
	for _, x := range xs {
		out = append(out, x...)
	}
	return out
}

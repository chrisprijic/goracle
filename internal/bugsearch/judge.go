package bugsearch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// The judge confirms a flip: shown a finding and candidate key lines, it
// names the class or "none". Requests go in batches; a batch it does not
// answer in full is asked again about its unanswered entries only. Verdicts
// are kept as judge-in-<id>.json / judge-out-<id>.json pairs and reused while
// what the judge sees is unchanged.

// JudgeEntry is one request as the judge reads it.
type JudgeEntry struct {
	ID         string            `json:"id"`
	Finding    string            `json:"finding"`
	Repro      string            `json:"repro"`
	Candidates map[string]string `json:"candidates"`
}

// JudgeRequest is one batch: its pair id, attempt, the written input file and where to answer.
type JudgeRequest struct {
	Repo, Batch     string
	Attempt         int
	InPath, OutPath string
	Entries         []JudgeEntry
}

// Judge answers a batch with entry id -> class or "none"; it may answer only
// some. It stops when ctx ends.
type Judge interface {
	Decide(ctx context.Context, req JudgeRequest) (map[string]any, error)
}

func judgePrompt(inPath, outPath string) string {
	return fmt.Sprintf(`Read %s. For each entry decide which single candidate key class its repro and finding demonstrate `+
		`(the same caller-visible behavior, same root cause), or "none". Write %s as a JSON object `+
		`{"<id>": "<class or none>"} with one key per entry. Run nothing. Reply with one line: the number of entries.`, inPath, outPath)
}

// ClaudeJudge runs `claude -p` with a low-cost model that reads the batch
// file and writes the answer file. A missing or non-object answer, or a call
// past its limit, is no answer.
type ClaudeJudge struct {
	Bin     string
	Timeout time.Duration
}

// Decide asks claude about req's batch.
func (j ClaudeJudge) Decide(ctx context.Context, req JudgeRequest) (map[string]any, error) {
	_ = os.Remove(req.OutPath)
	r, err := runCapture(ctx, j.Bin, []string{"-p", judgePrompt(req.InPath, req.OutPath), "--model", "haiku", "--output-format", "json",
		"--tools", "Read,Write", "--allowedTools", "Read", "Write", "--add-dir", filepath.Dir(req.InPath), "--max-budget-usd", "0.50"},
		RunOptions{Timeout: j.Timeout})
	if err != nil {
		return nil, err
	}
	if r.TimedOut {
		return nil, fmt.Errorf("the judge passed its %s limit", j.Timeout)
	}
	data, err := os.ReadFile(req.OutPath)
	if err != nil {
		return nil, err
	}
	var got map[string]any
	if json.Unmarshal(data, &got) != nil || got == nil {
		return nil, errors.New("judge output is not an object")
	}
	return got, nil
}

// CacheOnlyJudge answers nothing: with the cache, a rescore never calls a model.
type CacheOnlyJudge struct{}

// Decide answers nothing.
func (CacheOnlyJudge) Decide(context.Context, JudgeRequest) (map[string]any, error) {
	return nil, errors.New("cache-only judge: no verdict for this entry")
}

// findingLine is the `| <n> |` line of out/<family>.md that a repro belongs to.
func findingLine(repro string) string {
	fam := filepath.Base(filepath.Dir(repro))
	n := filepath.Base(repro)
	if ext := filepath.Ext(n); ext != "" && ext != n {
		n = strings.TrimSuffix(n, ext)
	}
	out := filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(repro))), "out", fam+".md")
	text, err := readTextLossy(out)
	if err != nil {
		return ""
	}
	re := regexp.MustCompile(`\|[` + pyWSClass + `]*` + regexp.QuoteMeta(n) + `[` + pyWSClass + `]*\|`)
	for _, line := range strings.Split(text, "\n") {
		if re.MatchString(line) {
			return codePointSlice(pyStrip(line), 400)
		}
	}
	return ""
}

// PendingItem is a repro to judge and its candidate classes (none: every key class).
type PendingItem struct {
	Repro      string
	Candidates []BugID
}

func judgeEntry(item PendingItem, lines map[BugID]string) (JudgeEntry, error) {
	src, err := readTextLossy(item.Repro)
	if err != nil {
		return JudgeEntry{}, err
	}
	cands := item.Candidates
	if len(cands) == 0 {
		for id := range lines {
			cands = append(cands, id)
		}
	}
	e := JudgeEntry{ID: item.Repro, Finding: findingLine(item.Repro), Repro: codePointSlice(src, 1500), Candidates: map[string]string{}}
	for _, c := range cands {
		e.Candidates[string(c)] = lines[c]
	}
	return e, nil
}

var relativeIDPattern = regexp.MustCompile(`([^/\\]+[/\\]repros[/\\][^/\\]+[/\\][^/\\]+)$`)

// relativeID is a repro's id within its run: <repo>/repros/<family>/<file>.
func relativeID(id string) string {
	if m := relativeIDPattern.FindStringSubmatch(id); m != nil {
		return strings.ReplaceAll(m[1], `\`, "/")
	}
	return id
}

// jsonText encodes without HTML escapes, as JSON.stringify does.
func jsonText(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSuffix(b.String(), "\n")
}

// entryKey is the verdict cache key: the entry's inputs without the run folder.
func entryKey(e JudgeEntry) string {
	cands := make([][2]string, 0, len(e.Candidates))
	for _, c := range sortedKeys(e.Candidates) {
		cands = append(cands, [2]string{c, e.Candidates[c]})
	}
	h := sha256.Sum256([]byte(jsonText([]any{relativeID(e.ID), e.Finding, e.Repro, cands})))
	return hex.EncodeToString(h[:])
}

var judgeInName = regexp.MustCompile(`^judge-in-(.+)\.json$`)

// loadJudgeCache reads the verdicts of the pairs in dir; a newer pair's answer wins.
func loadJudgeCache(dir string) map[string]any {
	type pair struct {
		mtime   time.Time
		entries []JudgeEntry
		out     map[string]any
	}
	var pairs []pair
	names, _ := os.ReadDir(dir)
	for _, f := range names {
		m := judgeInName.FindStringSubmatch(f.Name())
		if m == nil {
			continue
		}
		outPath := filepath.Join(dir, "judge-out-"+m[1]+".json")
		in, err1 := os.ReadFile(filepath.Join(dir, f.Name()))
		out, err2 := os.ReadFile(outPath)
		st, err3 := os.Stat(outPath)
		var p pair
		if errors.Join(err1, err2, err3) != nil || !validEntries(in, &p.entries) || json.Unmarshal(out, &p.out) != nil || p.out == nil {
			continue
		}
		p.mtime = st.ModTime()
		pairs = append(pairs, p)
	}
	sort.SliceStable(pairs, func(i, j int) bool { return pairs[i].mtime.Before(pairs[j].mtime) })
	cache := map[string]any{}
	for _, p := range pairs {
		for _, e := range p.entries {
			if v, ok := p.out[e.ID]; ok {
				cache[entryKey(e)] = v
			}
		}
	}
	return cache
}

// validEntries parses a judge input file: a list of entries with every field the key reads.
func validEntries(data []byte, into *[]JudgeEntry) bool {
	var raw []map[string]json.RawMessage
	if json.Unmarshal(data, &raw) != nil || raw == nil {
		return false
	}
	for _, r := range raw {
		var e JudgeEntry
		for name, to := range map[string]any{"id": &e.ID, "finding": &e.Finding, "repro": &e.Repro, "candidates": &e.Candidates} {
			if v, ok := r[name]; !ok || json.Unmarshal(v, to) != nil {
				return false
			}
		}
		if e.Candidates == nil {
			return false
		}
		*into = append(*into, e)
	}
	return true
}

// JudgeOptions sizes the judge's work.
type JudgeOptions struct {
	BatchSize, Parallel, Attempts int
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// judgeItems asks the judge about items and returns the answered verdicts by
// repro and how many no attempt answered.
func judgeItems(ctx context.Context, repo, dir string, items []PendingItem, lines map[BugID]string, judge Judge, o JudgeOptions) (map[string]any, int, error) {
	if o.BatchSize < 1 {
		return nil, 0, fmt.Errorf("judgeItems: batch size must be at least 1, got %d", o.BatchSize)
	}
	if len(items) == 0 {
		return map[string]any{}, 0, nil
	}
	cache := loadJudgeCache(dir)
	var chunks [][]PendingItem
	for i := 0; i < len(items); i += o.BatchSize {
		chunks = append(chunks, items[i:min(i+o.BatchSize, len(items))])
	}
	parts, err := mapPool(ctx, chunks, o.Parallel, func(ctx context.Context, chunk []PendingItem) (map[string]any, error) {
		return judgeBatch(ctx, repo, dir, chunk, lines, judge, o.Attempts, cache)
	})
	if err != nil {
		return nil, 0, err
	}
	verdict := map[string]any{}
	for _, p := range parts {
		for k, v := range p {
			verdict[k] = v
		}
	}
	missing := 0
	for _, it := range items {
		if _, ok := verdict[it.Repro]; !ok {
			missing++
		}
	}
	return verdict, missing, nil
}

func judgeBatch(ctx context.Context, repo, dir string, chunk []PendingItem, lines map[BugID]string, judge Judge, attempts int, cache map[string]any) (map[string]any, error) {
	payload := make([]JudgeEntry, len(chunk))
	got := map[string]any{}
	for i, it := range chunk {
		e, err := judgeEntry(it, lines)
		if err != nil {
			return nil, err
		}
		payload[i] = e
		if v, ok := cache[entryKey(e)]; ok {
			got[e.ID] = v
		}
	}
	unanswered := func() []JudgeEntry {
		var todo []JudgeEntry
		for _, e := range payload {
			if _, ok := got[e.ID]; !ok {
				todo = append(todo, e)
			}
		}
		return todo
	}
	// A batch that asks nothing writes no pair.
	if len(unanswered()) == 0 {
		return got, nil
	}
	// Each asking batch claims a pair id no other call has. The judge answers
	// in a file of its own; only an accepted answer becomes a verdict.
	k := randomUUID()
	inPath := filepath.Join(dir, "judge-in-"+k+".json")
	outPath := filepath.Join(dir, "judge-out-"+k+".json")
	answerPath := filepath.Join(dir, "judge-answer-"+k+".json")
	for attempt := 0; attempt < attempts; attempt++ {
		todo := unanswered()
		if len(todo) == 0 {
			break
		}
		if err := writeJSON(inPath, todo); err != nil {
			return nil, err
		}
		answer, err := judge.Decide(ctx, JudgeRequest{Repo: repo, Batch: k, Attempt: attempt, InPath: inPath, OutPath: answerPath, Entries: todo})
		_ = os.Remove(answerPath)
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		if err != nil {
			continue
		}
		for _, e := range todo {
			if v, ok := answer[e.ID]; ok {
				got[e.ID] = v
			}
		}
	}
	if err := writeJSON(inPath, payload); err != nil {
		return nil, err
	}
	return got, writeJSON(outPath, got)
}

func randomUUID() string {
	h := randomHex(16)
	return h[:8] + "-" + h[8:12] + "-4" + h[13:16] + "-" + h[16:20] + "-" + h[20:]
}

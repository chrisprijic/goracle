package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/chrisprijic/goracle/internal/ownership"
	"github.com/chrisprijic/goracle/internal/reuse"
)

type job struct {
	row      result
	eligible []string
	key      string
	cached   *result
	audit    bool
	err      error
}

func digest(parts ...any) string {
	h := sha256.New()
	enc := json.NewEncoder(h)
	for _, p := range parts {
		if err := enc.Encode(p); err != nil {
			panic(err)
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func (r *runner) check() (report, error) {
	out := report{Package: r.pkg, Seed: r.seed, Partial: r.sample != 0 || r.diffBase != "" || r.gapsOf != "" || len(r.only) > 0, Results: []result{}}
	var store *reuse.Store
	var fp string
	var err error
	if !r.noStore {
		if fp, err = reuse.Fingerprint(r.pkg, r.inputs); err == nil {
			store, err = reuse.Open(r.pkg)
		}
		if err != nil {
			r.say("note", "reuse disabled: %v", err)
		}
	}
	g, err := ownership.Analyze(r.pkg)
	if err != nil {
		return out, refuse("Make the package's production code build and type-check without cgo, then check again.", "%v", err)
	}
	overlay, mutations, err := r.load(g)
	if err != nil {
		return out, err
	}
	out.judgedOnly = r.judgedOnly
	for _, problem := range g.Problems() {
		r.say("note", "%s", problem.Error())
	}
	r.say("baseline", "checking original and instrumented tests")
	plain, err := r.compile(nil)
	if err != nil {
		for _, problem := range g.Problems() {
			file, _, _ := strings.Cut(problem.Position, ":")
			if problem.Test == "" && strings.HasSuffix(file, "_test.go") && filepath.Base(file) == file && !slices.Contains(r.omitted, file) {
				r.omitted = append(r.omitted, file)
			}
		}
		if len(r.omitted) == 0 {
			return out, refuse("Make go test build the package, then check again.", "the package's tests do not compile: %v", err)
		}
		r.say("blocked", "%v failed to compile: %v", r.omitted, err)
		plain, err = r.compile(nil)
		if err != nil {
			return out, refuse("Make go test build the package, then check again.", "the package's tests do not compile: %v", err)
		}
	}
	compiled, err := r.compile(overlay)
	if err != nil {
		return out, err
	}
	b, ordinary, err := r.baseline(plain, compiled, g, mutations)
	if err != nil {
		return out, err
	}
	out.Excluded = b.excluded
	out.Findings = b.findings
	for _, finding := range b.findings {
		r.say("finding", "unchanged code, %s, %s failed %q at %q. Verify the law and replay before diagnosing a bug.", finding.Comparison, finding.Test, finding.Law, finding.Checkpoint)
	}
	out.Omitted = r.omitted
	for _, name := range names(b.rows) {
		rec := b.rows[name]
		if err := g.Validate(rec.Owns); err != nil {
			return out, refuse("Correct the Owns entry as docs/ownership.md describes.", "%s: %v", name, err)
		}
		out.Baseline = append(out.Baseline, rec)
		if reason := b.excluded[name]; reason != "" {
			r.say("excluded", "%s %s", name, reason)
		}
		if rec.Clocked {
			store = nil
		}
	}
	out.Provisional = len(b.excluded)+len(r.omitted) > 0
	if b.untracked {
		r.say("note", "input outside the fingerprint, reuse disabled")
		store = nil
	}
	if out.Provisional {
		store = nil
	}
	baseKey := digest(fp, overlay, r.sources, r.seed, r.explicitSeed, r.prefix, r.timeout, r.hang, ordinary, out.Baseline, b.work)
	jobs := make([]job, len(mutations))
	for i, m := range mutations {
		j := &jobs[i]
		j.row, j.eligible = b.targets(g, m)
		if store == nil || len(j.eligible) == 0 {
			continue
		}
		j.key = digest(baseKey, m, m.patch, j.eligible)
		buf, hit := store.Get(j.key)
		var v result
		if hit && json.Unmarshal(buf, &v) == nil && v.ID == m.ID && v.Key == m.Key && cacheable(v) {
			j.cached = &v
			n := sha256.Sum256([]byte(j.key))
			j.audit = r.audit == 1 || float64(binary.BigEndian.Uint64(n[:8]))/math.Exp2(56) < r.audit
		}
	}
	r.say("run", "%d mutants, %d contexts, %s", len(jobs), r.contexts, r.pool)
	var wg sync.WaitGroup
	pending := make(chan *job)
	for range min(len(jobs), r.contexts) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range pending {
				if j.cached != nil && !j.audit {
					j.row = *j.cached
				} else if len(j.eligible) > 0 {
					j.row, j.err = r.judge(compiled, b, j.row, j.eligible, ordinary)
				} else if j.row.Outcome == "unreached" && len(ordinary) > 0 {
					j.row, j.err = r.ordinaryResults(compiled, j.row.ID, j.row, ordinary)
				}
				j.row.finish()
				if j.row.gap() {
					r.say("gap", "%s %s [%s] %s to %s", j.row.ID, j.row.category(), j.row.Key, j.row.From, j.row.To)
				} else {
					r.say("progress", "%s %s", j.row.ID, j.row.category())
				}
			}
		}()
	}
	for i := range jobs {
		pending <- &jobs[i]
	}
	close(pending)
	wg.Wait()
	if err := r.ctx.Err(); err != nil {
		return out, err
	}
	if store != nil {
		now, err := reuse.Fingerprint(r.pkg, r.inputs)
		if err != nil || now != fp {
			return out, refuse("Keep the package and its declared inputs unchanged while the check runs, then check again.", "the inputs changed during the check")
		}
	}
	for _, j := range jobs {
		if j.err != nil {
			return out, j.err
		}
		v := j.row
		if j.cached != nil && !j.audit {
			out.Evidence.Reused++
		} else if len(j.eligible) > 0 {
			out.Evidence.Ran++
			if j.audit {
				out.Evidence.Audited++
				if digest(v) != digest(j.cached) {
					out.Evidence.Mismatches = append(out.Evidence.Mismatches, v.ID)
					r.say("audit", "mismatch for %s", v.ID)
				}
			}
			if store != nil && !v.untracked && (cacheable(v) || j.audit) {
				buf, err := json.Marshal(v)
				if err != nil {
					return out, err
				}
				if err := store.Put(j.key, buf); err != nil {
					r.say("note", "cache write failed: %v", err)
				}
			}
		}
		switch v.Outcome {
		case "unowned":
			out.Unowned++
		case "killed":
			out.Killed++
		default:
			out.Gaps++
		}
		out.Results = append(out.Results, v)
	}
	if len(out.Evidence.Mismatches) > 0 && out.Evidence.Reused > 0 {
		r.say("audit", "discarding unaudited evidence")
		r.noStore = true
		fresh, err := r.check()
		fresh.Evidence.Audited = out.Evidence.Audited
		fresh.Evidence.Mismatches = out.Evidence.Mismatches
		return fresh, err
	}
	return out, nil
}

func cacheable(row result) bool {
	return (row.Outcome == "killed" || row.Outcome == "survived" && row.Class != "indeterminate") && len(row.Ordinary) == 0
}

func (r *runner) judge(binary string, b baseline, row result, eligible, ordinary []string) (result, error) {
	id := row.ID
	limit := uint64(100000)
	for _, name := range eligible {
		limit = max(limit, b.rows[name].Work*10)
	}
	if row.authored() {
		var err error
		binary, err = r.compile(map[string][]byte{row.File: row.patch})
		if err != nil {
			row.Outcome, row.Detail = "setup-error", err.Error()
			return row, nil
		}
		id = ""
	}
	run := func() (result, error) {
		x, err := r.execute(binary, id, rootsOf(eligible), limit, eligible...)
		if err != nil {
			return row, err
		}
		row.untracked = row.untracked || x.Untracked
		return b.classify(row, eligible, x), nil
	}
	first, err := run()
	if err != nil {
		return row, err
	}
	if first.Outcome == "killed" {
		second, err := run()
		if err != nil {
			return row, err
		}
		if first.Outcome != second.Outcome || first.Test != second.Test || first.Law != second.Law || first.Detail != second.Detail || !slices.Equal(first.By, second.By) {
			first = row
			first.Outcome, first.Class, first.Detail = "survived", "indeterminate", "law failure did not repeat"
		}
		first.untracked = row.untracked
	}
	if first.Outcome == "survived" && len(ordinary) > 0 {
		return r.ordinaryResults(binary, id, first, ordinary)
	}
	return first, nil
}

func (r *runner) ordinaryResults(binary, id string, first result, ordinary []string) (result, error) {

	x, err := r.execute(binary, id, rootsOf(ordinary), 0)
	if err != nil {
		return first, err
	}
	first.untracked = first.untracked || x.Untracked
	if len(x.Failed) > 0 {
		y, err := r.execute(binary, id, rootsOf(ordinary), 0)
		if err != nil {
			return first, err
		}
		first.untracked = first.untracked || y.Untracked
		for _, name := range x.Failed {
			if slices.Contains(y.Failed, name) {
				first.Ordinary = append(first.Ordinary, name)
			}
		}
	}
	return first, nil
}

package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/internal/ownership"
	"github.com/chrisprijic/goracle/internal/reuse"
)

// A schedule is the tests of a whole run. untracked says the run that chose
// them has unknown inputs, which then decide the mutant's result too.
type schedule struct {
	filter    string
	untracked bool
}

type job struct {
	row     result
	reached []string
	// unchanged says the mutant changed no value in the baseline, so it
	// needs no run.
	unchanged bool
	// chunks are the mutant's runs before any whole one, or nil when a
	// whole run is its first.
	chunks []chunk
	// schedule gives the tests the mutant's whole run runs.
	schedule func() (schedule, error)
	key      string
	cached   *result
	audit    bool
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
	out := report{Results: []result{}}
	r.say("config", "%s", cmp.Or(r.config, "none"))
	var store *reuse.Store
	var err error
	if !r.noStore {
		if r.reads, err = reuse.ReadInputs(r.ctx, r.pkg, r.inputs); err == nil {
			store, err = reuse.Open(r.ctx, r.pkg)
		}
		if err != nil {
			r.say("note", "reuse disabled: %v", err)
		} else if r.reads.All != "" {
			r.say("note", "a change to any environment variable runs every mutant again: %s can read them all", r.reads.All)
		}
	}
	g, err := ownership.Analyze(r.ctx, r.pkg)
	if err != nil {
		return out, refuse("Make the package's production code build and type-check without cgo, then check again.", "%v", err)
	}
	// Every declaration is checked before any selection, as upstream's
	// analysis refuses an entry it cannot read or that names nothing
	// (analysis.mjs lines 282 to 344): either would hide gaps.
	decl := g.Declarations()
	for _, test := range names(decl) {
		if err := g.Validate(decl[test]); err != nil {
			return out, refuse("Correct the Owns entry as docs/ownership.md describes.", "%s: %v", test, err)
		}
	}
	for _, problem := range g.Problems() {
		if problem.Test != "" {
			return out, refuse("Write the Owns list in the test files, as docs/ownership.md describes, such as Owns: []string{\"quota.go#Spend\"}.", "%v", problem)
		}
		r.say("note", "%s", problem.Error())
	}
	// With no --source, the check judges every file an Owns entry names
	// (plan.mjs judgedSources).
	if len(r.sources) == 0 {
		for _, entries := range decl {
			for _, entry := range entries {
				file, _, _ := strings.Cut(entry, "#")
				r.sources = append(r.sources, file)
			}
		}
		slices.Sort(r.sources)
		if r.sources = slices.Compact(r.sources); len(r.sources) == 0 {
			return out, refuse("Declare Owns on the property that judges the code, such as Owns: []string{\"quota.go#Quota.Spend\"}, or pass --source.", "no test declares an Owns entry, so the check judges no file")
		}
	}
	overlay, mutations, err := r.load(g, decl)
	if err != nil {
		return out, err
	}
	// The options after the selection, whose only holds the --gaps-of keys.
	out.Options, out.judgedOnly = r.settings(), r.judgedOnly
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
		out.loadError, _, _ = strings.Cut(err.Error(), "\n")
		var again error
		if plain, again = r.compile(nil); again != nil {
			return out, refuse("Make go test build the package, then check again.", "the package's tests do not compile: %v", err)
		}
	}
	compiled, err := r.compile(overlay)
	if err != nil {
		return out, err
	}
	b, ordinary, err := r.baseline(plain, compiled, g, decl, mutations)
	if err != nil {
		return out, err
	}
	out.Excluded = b.excluded
	out.Findings = b.findings
	out.Omitted = r.omitted
	for _, name := range names(b.rows) {
		rec := b.rows[name]
		// A test can change its entries before it registers them, past what
		// the declarations show, so each registered entry is checked too.
		if err := g.Validate(rec.Owns); err != nil {
			return out, refuse("Correct the Owns entry as docs/ownership.md describes.", "%s: %v", name, err)
		}
		out.Baseline = append(out.Baseline, rec)
		if rec.Clocked {
			store = nil
		}
	}
	// A failing test makes the report provisional. A nondeterministic one
	// is left out, named in the report, and blocks nothing, as upstream's.
	out.Provisional = len(r.omitted) > 0
	unstable := 0
	for _, why := range b.excluded {
		if why.failing() {
			out.Provisional = true
		} else {
			unstable++
		}
	}
	// The oracle files are those of the tests that declare Owns: as their
	// records name them, and as their syntax does for a test that did not
	// run, since the baseline runs only the owners of what the run judges.
	oracleFiles, ran := map[string]bool{}, map[string]bool{}
	for _, rec := range out.Baseline {
		root, _, _ := strings.Cut(rec.Test, "/")
		ran[root] = true
		if len(rec.Owns) > 0 && rec.File != "" {
			oracleFiles[rec.File] = true
		}
	}
	for root, entries := range decl {
		if file := g.TestFile(root); !ran[root] && len(entries) > 0 && file != "" {
			oracleFiles[evidence.TestFile(filepath.Join(r.pkg, file))] = true
		}
	}
	if out.Run, err = r.identity(slices.DeleteFunc(slices.Clone(mutations), func(m mutation) bool { return !m.authored() }), len(oracleFiles)); err != nil {
		return out, err
	}
	for _, line := range baselineLines(out) {
		r.print(line)
	}
	passes := fmt.Sprintf("%.1fs and %.1fs", b.seconds[0], b.seconds[1])
	if r.noMutants {
		passes = fmt.Sprintf("%.1fs", b.seconds[0])
	}
	r.say("progress", "unmutated: %s in %s; nondeterministic: %d", counted(len(out.Baseline), "test"), passes, unstable)
	if b.untracked {
		r.say("note", "input outside the fingerprint, reuse disabled")
		store = nil
	}
	if out.Provisional {
		store = nil
	}
	baseKey := ""
	if store != nil {
		r.reads.Ask(b.asked)
		baseKey = r.baseKey(b, overlay, ordinary)
	}
	// The whole schedule needs no check that it reproduces the baseline.
	schedules := map[string]func() (schedule, error){b.schedule: func() (schedule, error) { return schedule{filter: b.schedule}, nil }}
	unmutated := map[string]func() (execution, error){}
	jobs := make([]job, len(mutations))
	for i, m := range mutations {
		j := &jobs[i]
		if j.row, j.reached = b.targets(g, m); len(j.reached) == 0 {
			continue
		}
		// A mutant that changes nothing needs no run, and no store.
		if j.unchanged = b.unchanged(j.row, j.reached); j.unchanged {
			continue
		}
		j.chunks = r.plan(compiled, b, j.row, j.reached, unmutated)
		j.schedule = schedules[b.schedule]
		if kept := b.selection(g, j.row); kept != nil {
			filter := rootsOf(kept)
			if schedules[filter] == nil {
				schedules[filter] = sync.OnceValues(func() (schedule, error) {
					run, err := r.execute(compiled, "", filter, limits{})
					if err != nil || !b.reproduces(kept, run) {
						return schedule{b.schedule, r.untracked(run)}, err
					}
					return schedule{filter, r.untracked(run)}, nil
				})
			}
			j.schedule = schedules[filter]
		}
		if store == nil || m.foreign {
			continue
		}
		// The key holds whether an owner lists the mutant, so a stored
		// result never keeps an obligation that the entries no longer give.
		// An authored mutant's edit can read variables that the package does
		// not. The units' times, which no other part holds, decide which
		// units share a chunk, and so the state each finds.
		variables := ""
		if m.patch != nil {
			variables = r.reads.With(m.patch).Variables()
		}
		var filters []string
		for _, c := range j.chunks {
			filters = append(filters, c.filter)
		}
		j.key = digest(baseKey, m, m.patch, variables, j.reached, j.row.listed, filters)
		buf, hit := store.Get(j.key)
		var v result
		if hit && json.Unmarshal(buf, &v) == nil && v.ID == m.ID && v.Key == m.Key && cacheable(v) {
			v.Detail = r.reads.Local(v.Detail)
			j.cached = &v
			j.audit = audited(j.key, r.audit)
		}
	}
	// Results are appended as they finish, so a stopped check keeps them
	// (check.mjs lines 3295 to 3298 and 3549).
	partial, err := os.Create(filepath.Join(r.out, "results.jsonl"))
	if err != nil {
		return out, err
	}
	defer partial.Close()
	// The first error ends the check, as upstream's check throws at its
	// first: the jobs after it do not start, and the runs it cuts short
	// report nothing. The runs see the cancel through r.ctx.
	outer := r.ctx
	ctx, cancel := context.WithCancel(outer)
	defer cancel()
	r.ctx = ctx
	var mu sync.Mutex
	var failure error
	judged, gaps, began := 0, 0, time.Now()
	var wg sync.WaitGroup
	pending := make(chan *job)
	for range min(len(jobs), r.contexts) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range pending {
				var err error
				if j.cached != nil && !j.audit {
					j.row = *j.cached
				} else {
					j.row, err = r.judge(compiled, b, j, ordinary)
				}
				mu.Lock()
				// A job that the first error or a stop cut short reports
				// nothing, though its compile failed as a setup error.
				if err == nil && ctx.Err() != nil {
					mu.Unlock()
					continue
				}
				if err == nil {
					var line []byte
					if line, err = json.Marshal(j.row); err == nil {
						_, err = partial.Write(append(line, '\n'))
					}
				}
				if err != nil {
					failure = cmp.Or(failure, err)
					cancel()
					mu.Unlock()
					continue
				}
				// Each gap as its mutant is judged, and a count every 25
				// mutants (check.mjs lines 3541 to 3558).
				judged++
				if j.row.gap() {
					gaps++
					r.print(gapLine(j.row))
				}
				if judged%25 == 0 {
					r.say("progress", "judged %d of %d mutants: %d gaps so far, %d not gaps", judged, len(jobs), gaps, judged-gaps)
				}
				mu.Unlock()
			}
		}()
	}
	for i := 0; i < len(jobs) && ctx.Err() == nil; i++ {
		select {
		case pending <- &jobs[i]:
		case <-ctx.Done():
		}
	}
	close(pending)
	wg.Wait()
	r.ctx = outer
	if err := cmp.Or(outer.Err(), failure); err != nil {
		return out, err
	}
	r.say("progress", "mutant phase: %s in %.1fs", counted(len(jobs), "mutant"), time.Since(began).Seconds())
	if store != nil {
		now, err := reuse.ReadInputs(r.ctx, r.pkg, r.inputs)
		if err != nil || now.Digest != r.reads.Digest {
			return out, refuse("Keep the package and its declared inputs unchanged while the check runs, then check again.", "the inputs changed during the check")
		}
	}
	if r.audit > 0 {
		out.Evidence.Audit = &Audit{Differed: []differed{}}
	}
	for _, j := range jobs {
		v := j.row
		if j.unchanged {
			out.Evidence.Unchanged++
		} else if j.cached != nil && !j.audit {
			out.Evidence.Reused++
		} else if len(j.reached) > 0 {
			out.Evidence.Computed++
			if j.audit {
				out.Evidence.Audited++
				if stored, computed := cmp.Or(j.cached.Class, j.cached.Outcome), cmp.Or(v.Class, v.Outcome); stored != computed {
					out.Evidence.Differed = append(out.Evidence.Differed, differed{v.ID, stored, computed})
				}
			}
			switch {
			case j.key != "" && !v.untracked && (cacheable(v) || j.audit):
				stored := v
				stored.Detail = r.reads.Portable(v.Detail)
				buf, err := json.Marshal(stored)
				if err != nil {
					return out, err
				}
				if err := store.Put(j.key, buf); err != nil {
					r.say("note", "cache write failed: %v", err)
				}
			case j.audit:
				// The fresh result cannot replace the stored one it judged
				// again, so the stored one goes, and the next check runs
				// fresh.
				if err := store.Delete(j.key); err != nil {
					r.say("note", "cache write failed: %v", err)
				}
			}
		}
		out.Results = append(out.Results, v)
	}
	// The audit's finding: the report gives each audited mutant's fresh result,
	// and a stored result that differed means the store missed an input
	// (check.mjs lines 3490 to 3598).
	if r.audit > 0 {
		audit := fmt.Sprintf("the reuse audit judged %s again from fresh runs; ", counted(out.Evidence.Audited, "mutant"))
		if len(out.Evidence.Differed) == 0 {
			audit += "each had the outcome its stored runs gave"
		} else {
			var named []string
			for _, d := range out.Evidence.Differed[:min(10, len(out.Evidence.Differed))] {
				named = append(named, fmt.Sprintf("%s (stored %s, fresh %s)", d.ID, d.Stored, d.Computed))
			}
			audit += fmt.Sprintf("%d had another outcome than its stored runs gave, so the store missed an input of theirs: %s", len(out.Evidence.Differed), strings.Join(named, ", "))
			if n := len(out.Evidence.Differed); n > 10 {
				audit += fmt.Sprintf(", and %d more", n-10)
			}
		}
		r.say("note", "%s", audit)
	}
	return out, nil
}

// baseKey digests what decides the run of every mutant. A field that can
// change a result and is missing here lets a stale one be reused.
func (r *runner) baseKey(b baseline, overlay map[string][]byte, ordinary []string) string {
	// The left out tests count by name only, since a nondeterministic test's
	// records differ from run to run. Their work still sets the most work of
	// their files, which sets each unit's work limit and each mutant's budget.
	kept := maps.Clone(b.rows)
	maps.DeleteFunc(kept, func(name string, _ evidence.Record) bool { return b.excluded[name] != "" })
	return digest(
		r.reads.Digest, r.reads.Variables(), overlay, // the code and what it reads
		r.sources, r.seed, r.explicitSeed, r.prefix, r.timeout, r.hang, // the options
		ordinary, kept, b.excluded, b.work, b.most, // the unmodified runs
	)
}

// audited reports whether --audit-reuse fraction judges the stored mutant
// with this store key again. The key's hash places it in [0, 1), so the same
// mutants are audited each run, where upstream draws at random.
func audited(key string, fraction float64) bool {
	sum := sha256.Sum256([]byte(key))
	return fraction >= 1 || float64(binary.BigEndian.Uint64(sum[:8]))/math.Exp2(64) < fraction
}

// cacheable reports whether a stored row stands for a fresh run: a kill,
// or a survivor whose class a run decides, listed or uncovered.
func cacheable(row result) bool {
	return (row.Outcome == outcomeKilled || row.Class != "" && row.Class != classIndeterminate) && len(row.Ordinary) == 0
}

// judge runs a mutant that a judging owner reached and classifies its runs,
// settles what the owners owe the row, and runs the ordinary tests where
// --ordinary asks.
func (r *runner) judge(binary string, b baseline, j *job, ordinary []string) (result, error) {
	row, reached := j.row, j.reached
	// An authored mutant's copy holds its edit, and its name, which the
	// busy line and the test log show, matches no site of the copy.
	if row.authored() && len(reached) > 0 {
		var err error
		if binary, err = r.compile(row.overlay); err != nil {
			row.Outcome, row.Detail, reached = outcomeSetupError, err.Error(), nil
		}
	}
	if len(reached) > 0 {
		// The two baseline passes already set aside the tests whose results
		// vary, so no run is repeated.
		var err error
		if row, err = r.runs(binary, b, j); err != nil {
			return row, err
		}
	}
	if row = row.settle(); row.ordinary() && len(ordinary) > 0 {
		return r.ordinaryResults(binary, row, ordinary)
	}
	return row, nil
}

func (r *runner) ordinaryResults(binary string, row result, ordinary []string) (result, error) {
	run, err := r.execute(binary, row.ID, rootsOf(ordinary), limits{})
	if err != nil {
		return row, err
	}
	row.untracked = row.untracked || r.untracked(run)
	row.Ordinary = run.Failed
	return row, nil
}

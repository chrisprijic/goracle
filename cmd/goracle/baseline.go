package main

import (
	"context"
	"maps"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/internal/ownership"
	"github.com/chrisprijic/goracle/route"
)

func (r *runner) baseline(plain, instrumented string, g *ownership.Graph, decl map[string][]string, selected []mutation) (baseline, []string, error) {
	// The baseline has no backstop, so a test past the per-test limit ends the
	// process and leaves the tests after it unrun.
	slow := refuse("Raise --test-timeout above the slowest test's time, or make the test end, then check again.", "incomplete baseline (timeout): a test ran past the per-test limit of %s, or the package's start past the hang limit of %s, with no mutant active", r.timeout, r.hang)
	// The ordinary tests are the listed tests that declare no Owns and record
	// nothing in the plain run.
	var listed []string
	if r.ordinary {
		// The package starts here, so the hang limit bounds the listing as
		// it bounds a run's start.
		ctx, cancel := context.WithTimeout(r.ctx, r.hang)
		defer cancel()
		cmd := exec.CommandContext(ctx, plain, "-test.list", "^Test")
		cmd.Dir = r.pkg
		// A TestMain runs here, and may start processes that hold the
		// output open, so a stop ends them all as it does a test run's.
		cmd.WaitDelay = 2 * time.Second
		supervise(cmd)
		list, err := cmd.Output()
		reap(cmd)
		if r.ctx.Err() == nil && ctx.Err() != nil {
			return baseline{}, nil, slow
		}
		if err != nil {
			return baseline{}, nil, err
		}
		for _, name := range strings.Fields(string(list)) {
			if _, ok := decl[name]; strings.HasPrefix(name, "Test") && !ok {
				listed = append(listed, name)
			}
		}
	}
	// The baseline runs the tests of the owners' test files that declare
	// Owns, and the ordinary tests only with --ordinary (plan.mjs
	// firstPassOwners and firstPassFiles). A run that names its mutants runs
	// their owners, and any other run the owners of the judged files' code:
	// every test with an entry when no --source names the files. When no
	// test owns the named mutants, nothing runs, and they are uncovered.
	byName := (len(r.only) > 0 || r.gapsOf != "") && !r.noMutants
	var owners []string
	for root, entries := range decl {
		if byName && slices.ContainsFunc(selected, func(m mutation) bool { return g.Owns(entries, m.File, m.Function) }) ||
			!byName && slices.ContainsFunc(r.sources, func(file string) bool { return g.OwnsAny(entries, file) }) {
			owners = append(owners, root)
		}
	}
	decl = maps.Clone(decl)
	maps.DeleteFunc(decl, func(root string, _ []string) bool {
		return !slices.ContainsFunc(owners, func(owner string) bool { return g.SharesFile(root, owner) })
	})
	if len(decl) == 0 {
		return baseline{excluded: map[string]string{}, findings: []evidence.Record{}}, nil, nil
	}
	filter := rootsOf(slices.Concat(names(decl), listed))
	all, err := r.execute(plain, "", filter, 0)
	if err != nil {
		return baseline{}, nil, err
	}
	if all.Status == "timeout" {
		return baseline{}, nil, slow
	}
	tests := map[string]bool{}
	for name := range all.Records {
		root, _, _ := strings.Cut(name, "/")
		tests[root] = true
	}
	for root := range decl {
		tests[root] = true
	}
	var ordinary []string
	for _, name := range listed {
		if !tests[name] && !slices.Contains(all.Failed, name) {
			ordinary = append(ordinary, name)
		}
	}
	var passes [2]execution
	var seconds [2]float64
	schedule := rootsOf(names(tests))
	for i := range passes {
		// With --no-mutants nothing is judged, so no second pass compares.
		if i == 1 && r.noMutants {
			passes[1] = passes[0]
			break
		}
		began := time.Now()
		x, err := r.execute(instrumented, "", schedule, 0)
		seconds[i] = time.Since(began).Seconds()
		if err != nil {
			return baseline{}, nil, err
		}
		if x.Status == "timeout" {
			return baseline{}, nil, slow
		}
		passes[i] = x
	}
	// The backstop is the base plus 300 times the slower pass's time, as
	// upstream's is plus 300 times a file's slower time (check.mjs lines 2853
	// and 2919 to 2923). Go runs a package in one process, so the time is the
	// package's.
	unmutated := time.Duration(max(seconds[0], seconds[1]) * float64(time.Second))
	r.backstop, r.spare = r.hang+300*unmutated, mutantLimit(unmutated)
	for _, pass := range []execution{all, passes[0], passes[1]} {
		if pass.Status != "" {
			return baseline{}, nil, refuse("Make the owning tests end without a crash or a timeout with no mutant active, then check again.", "incomplete baseline (%s): %s", pass.Status, pass.Log)
		}
	}
	b := compareRuns(passes[0], passes[1])
	b.schedule = schedule
	b.untracked = all.Untracked || passes[0].Untracked || passes[1].Untracked
	b.seconds = seconds
	for name := range b.rows {
		if plain, ok := all.Records[name]; !ok || plain.Key != b.rows[name].Key {
			b.excluded[name] = "missing from plain baseline"
		}
	}
	b.findings = []evidence.Record{}
	same := func(x, y evidence.Record) bool { return x.Digest == y.Digest && x.Kind == y.Kind }
	var differing []string
	for _, name := range names(all.Records) {
		clean := all.Records[name]
		if clean.Kind == "violation" && clean.Route != route.Calibration && clean.Law != "reach agreement" {
			b.findings = append(b.findings, clean)
		}
		got, ok := b.rows[name]
		if !ok {
			b.rows[name] = clean
			b.excluded[name] = "broken instrumented test"
			continue
		}
		if (b.excluded[name] == "" || got.Kind != "" && passes[1].Records[name].Kind == got.Kind) && !same(clean, got) {
			differing = append(differing, name)
		}
	}
	// A test that the plain and the instrumented runs disagree on may only
	// be flaky. Each side runs up to three more times, and a test that
	// varies within either side is nondeterministic. A difference that
	// stays the same on every run is instrumentation's.
	varied := map[string]bool{}
	for i := 0; i < 3 && len(varied) < len(differing); i++ {
		again, err := r.execute(plain, "", filter, 0)
		if err != nil {
			return baseline{}, nil, err
		}
		instrumentedAgain, err := r.execute(instrumented, "", schedule, 0)
		if err != nil {
			return baseline{}, nil, err
		}
		for _, name := range differing {
			if !same(again.Records[name], all.Records[name]) || !same(instrumentedAgain.Records[name], b.rows[name]) {
				varied[name] = true
			}
		}
	}
	for _, name := range differing {
		if !varied[name] {
			return b, nil, refuse("Keep "+name+" independent of the source text of --source files. If it is, report this as a goracle gaps bug.", "instrumentation changed the baseline for %s", name)
		}
		if !failing(b.excluded[name]) {
			b.excluded[name] = "nondeterministic"
		}
	}
	// The plain run comes first, and upstream keeps the failure of a first
	// run whatever the next one gave. The failure stands with what the
	// instrumented run reached, which the plain one does not record.
	for name, clean := range all.Records {
		if got := b.rows[name]; clean.Kind != "" && !failing(b.excluded[name]) {
			clean.Work, clean.Hits, clean.Infected, clean.Operands = got.Work, got.Hits, got.Infected, got.Operands
			b.rows[name], b.excluded[name] = clean, "failing "+clean.Kind
		}
	}
	// A record made here for a test that wrote none names the file that
	// declares its top-level test, as goracle replay reads it.
	fileOf := func(root string) string { return evidence.TestFile(filepath.Join(r.pkg, g.TestFile(root))) }
	// A test that failed while none of its subtests did failed on its own.
	// The units under it, as under a t.Error beside goracle.Run, judge
	// nothing, as upstream's tests under a failed hook judge nothing, and a
	// nondeterministic one is failing (classify.mjs lines 333 to 341). One
	// that holds no unit, such as a setup subtest, is a failing test beside
	// the units of its top-level test, which still judge, as upstream's
	// passing tests beside a failing one do (classify.mjs lines 280 to 316).
	for _, x := range []execution{all, passes[0], passes[1]} {
		for _, test := range x.Failed {
			if _, unit := b.rows[test]; unit || slices.ContainsFunc(x.Failed, func(name string) bool { return strings.HasPrefix(name, test+"/") }) {
				continue
			}
			root, _, _ := strings.Cut(test, "/")
			held, beside := false, ""
			for _, name := range names(b.rows) {
				switch {
				case strings.HasPrefix(name, test+"/"):
					held = true
					if !failing(b.excluded[name]) {
						b.excluded[name] = test + " failed outside its units"
					}
				case beside == "" && strings.HasPrefix(name, root+"/"):
					beside = name
				}
			}
			if !held && beside != "" {
				b.rows[test] = evidence.Record{Key: evidence.Key{File: fileOf(root), Test: test}, Prefix: b.rows[beside].Prefix, Detail: x.Printed[test]}
				b.excluded[test] = "failed outside every unit"
			}
		}
	}
	for root, entries := range decl {
		if len(entries) == 0 {
			continue
		}
		reached := false
		for name := range b.rows {
			if name == root || strings.HasPrefix(name, root+"/") {
				reached = true
				break
			}
		}
		if !reached {
			rec := evidence.Record{Key: evidence.Key{Test: root}, Kind: "broken", Owns: entries, Detail: passes[0].Printed[root]}
			if slices.Contains(passes[0].Failed, root) {
				rec.File = fileOf(root)
			}
			b.rows[root] = rec
			b.excluded[root] = "broken test"
		}
	}
	// A test left out, for any of the reasons above, judges nothing, so its
	// work is charged to no budget and shows no rise (classify.mjs lines 346
	// to 371).
	for name := range b.excluded {
		delete(b.work, name)
	}
	if len(b.rows) == 0 {
		return b, nil, refuse("Make at least one owning property run to its end with no mutant active, then check again.", "no completed property: %s", passes[0].Log)
	}
	return b, ordinary, nil
}

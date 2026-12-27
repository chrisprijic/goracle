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

// exclusion is why a test is left out of judging, or empty when it judges.
// Reports print it.
type exclusion string

// nondeterministic is the only exclusion that isn't a failure: the test gave
// different results in runs of the same code.
const nondeterministic exclusion = "nondeterministic"

// failing reports whether the reason counts as a failure with no mutant
// active. Such a test can block a mutant, and makes the report provisional.
func (e exclusion) failing() bool { return e != "" && e != nondeterministic }

type baseline struct {
	findings []evidence.Record
	rows     records
	excluded map[string]exclusion
	// work is the work of each counted unit: one that ran alike in both
	// instrumented passes, with no clock.
	work map[string]uint64
	// most is the most work any unit of each test file did in either
	// instrumented pass, clocked or not.
	most map[string]uint64
	// infected holds the sites at which each unit changed a value in either
	// instrumented pass.
	infected map[string]map[string]bool
	// schedule selects the tests the instrumented passes ran.
	schedule string
	// first is the first instrumented pass, which a mutant's selection of
	// tests must reproduce.
	first execution
	// failed are the tests that failed in any run of the baseline.
	failed    []string
	untracked bool
	asked     []string   // the environment variables its runs read by name
	seconds   [2]float64 // each instrumented pass's time
}

// compareRuns sets aside each test that failed in the first instrumented
// pass or ran differently in the second, and keeps the work of each that
// ran alike with no clock.
func compareRuns(first, second execution) baseline {
	b := baseline{rows: maps.Clone(first.Records), first: first, excluded: map[string]exclusion{}, work: map[string]uint64{}, most: map[string]uint64{}, infected: map[string]map[string]bool{}}
	for _, run := range []execution{first, second} {
		for name, rec := range run.Records {
			b.most[rec.File] = max(b.most[rec.File], rec.Work)
			for site, infected := range rec.Infected {
				if infected {
					if b.infected[name] == nil {
						b.infected[name] = map[string]bool{}
					}
					b.infected[name][site] = true
				}
			}
		}
	}
	for name, recA := range first.Records {
		recB, ok := second.Records[name]
		switch {
		case recA.Kind != "":
			b.excluded[name] = exclusion("failing " + recA.Kind)
		case !ok || recB.Key != recA.Key || recB.Kind != "" || recA.Digest != recB.Digest || recA.Route != recB.Route || !slices.Equal(recA.Owns, recB.Owns):
			b.excluded[name] = nondeterministic
		case recA.Work == recB.Work && !recA.Clocked && !recB.Clocked:
			b.work[name] = recA.Work
		}
	}
	for name, recB := range second.Records {
		if _, ok := b.rows[name]; !ok {
			b.rows[name] = recB
			b.excluded[name] = nondeterministic
		}
	}
	return b
}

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
		return baseline{excluded: map[string]exclusion{}, findings: []evidence.Record{}}, nil, nil
	}
	filter := rootsOf(slices.Concat(names(decl), listed))
	all, err := r.execute(plain, "", filter, limits{})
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
		pass, err := r.execute(instrumented, "", schedule, limits{})
		seconds[i] = time.Since(began).Seconds()
		if err != nil {
			return baseline{}, nil, err
		}
		if pass.Status == "timeout" {
			return baseline{}, nil, slow
		}
		passes[i] = pass
	}
	// The limits follow the slower pass's time, which is the package's, since
	// Go runs a package in one process.
	unmutated := time.Duration(max(seconds[0], seconds[1]) * float64(time.Second))
	r.backstop, r.spare = backstop(r.hang, unmutated), mutantLimit(unmutated)
	for _, pass := range []execution{all, passes[0], passes[1]} {
		if pass.Status != "" {
			return baseline{}, nil, refuse("Make the owning tests end without a crash or a timeout with no mutant active, then check again.", "incomplete baseline (%s): %s", pass.Status, pass.Log)
		}
	}
	b := compareRuns(passes[0], passes[1])
	b.schedule = schedule
	b.untracked = all.Untracked || passes[0].Untracked || passes[1].Untracked
	b.failed = slices.Concat(all.Failed, passes[0].Failed, passes[1].Failed)
	b.asked = slices.Concat(all.Asked, passes[0].Asked, passes[1].Asked)
	b.seconds = seconds
	for name := range b.rows {
		if plain, ok := all.Records[name]; !ok || plain.Key != b.rows[name].Key {
			b.excluded[name] = "missing from plain baseline"
		}
	}
	b.findings = []evidence.Record{}
	same := func(recA, recB evidence.Record) bool { return recA.Digest == recB.Digest && recA.Kind == recB.Kind }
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
		again, err := r.execute(plain, "", filter, limits{})
		if err != nil {
			return baseline{}, nil, err
		}
		instrumentedAgain, err := r.execute(instrumented, "", schedule, limits{})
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
		if !b.excluded[name].failing() {
			b.excluded[name] = nondeterministic
		}
	}
	// The plain run comes first, and upstream keeps the failure of a first
	// run whatever the next one gave. The failure stands with what the
	// instrumented run reached, which the plain one does not record.
	for name, clean := range all.Records {
		if got := b.rows[name]; clean.Kind != "" && !b.excluded[name].failing() {
			clean.Work, clean.Hits, clean.Infected, clean.Operands = got.Work, got.Hits, got.Infected, got.Operands
			b.rows[name], b.excluded[name] = clean, exclusion("failing "+clean.Kind)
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
	for _, pass := range []execution{all, passes[0], passes[1]} {
		for _, test := range pass.failedOutside(b.rows) {
			root, _, _ := strings.Cut(test, "/")
			held, beside := false, ""
			for _, name := range names(b.rows) {
				switch {
				case strings.HasPrefix(name, test+"/"):
					held = true
					if !b.excluded[name].failing() {
						b.excluded[name] = exclusion(test + " failed outside its units")
					}
				case beside == "" && strings.HasPrefix(name, root+"/"):
					beside = name
				}
			}
			if !held && beside != "" {
				b.rows[test] = evidence.Record{Key: evidence.Key{File: fileOf(root), Test: test}, Prefix: b.rows[beside].Prefix, Detail: pass.Printed[test]}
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
	// work is charged to no budget and shows no rise.
	for name := range b.excluded {
		delete(b.work, name)
	}
	if len(b.rows) == 0 {
		return b, nil, refuse("Make at least one owning property run to its end with no mutant active, then check again.", "no completed property: %s", passes[0].Log)
	}
	return b, ordinary, nil
}

// failedOutside returns the tests of the run that failed on their own,
// outside every unit: none is a unit of units or of the run, and none of its
// subtests failed.
func (run execution) failedOutside(units records) []string {
	return slices.DeleteFunc(slices.Clone(run.Failed), func(test string) bool {
		_, known := units[test]
		_, ran := run.Records[test]
		return known || ran || slices.ContainsFunc(run.Failed, func(name string) bool { return strings.HasPrefix(name, test+"/") })
	})
}

// failedOnlyHere returns the tests of the run that failed on their own and
// failed in no run of the baseline.
func (b baseline) failedOnlyHere(run execution) (failures []verdict) {
	for _, test := range run.failedOutside(b.rows) {
		if !slices.Contains(b.failed, test) {
			failures = append(failures, verdict{test: test, detail: run.Printed[test]})
		}
	}
	return failures
}

// workFloor is the least work limit and work budget.
const workFloor = 100000

// unitLimit is where each unit of a mutant's run stops: 100 times the most
// work of any unit of the package, since one process runs the package.
func (b baseline) unitLimit() uint64 {
	limit := uint64(workFloor)
	for _, most := range b.most {
		limit = max(limit, 100*most)
	}
	return limit
}

// budget is the work that a mutant's units share: 10 times the most work of
// a unit of each of the files, those where an owner reached the mutant.
func (b baseline) budget(files map[string]bool) uint64 {
	sum := uint64(0)
	for file := range files {
		sum += 10 * b.most[file]
	}
	return max(sum, workFloor)
}

// selection is the top-level tests a mutant's run needs, or nil when it
// needs the baseline's whole schedule: those with a unit that the test file
// of an owner declares. Upstream starts each file at its first test that
// reached the mutant (check.mjs lines 3120 to 3146), and a mutant can then
// fail a test only because an earlier one did not set the state it reads. An
// authored mutant and a site that startup reached can change any test, so
// they need all.
func (b baseline) selection(g *ownership.Graph, row result) []string {
	if row.authored() || b.first.Startup[row.ID] {
		return nil
	}
	owners, kept := map[string]bool{}, map[string]bool{}
	for _, name := range row.Owners {
		root, _, _ := strings.Cut(name, "/")
		owners[root] = true
	}
	for name := range b.first.Records {
		root, _, _ := strings.Cut(name, "/")
		for owner := range owners {
			if g.SharesFile(root, owner) {
				kept[root] = true
			}
		}
	}
	if len(kept) == 0 {
		return nil
	}
	return names(kept)
}

// reproduces reports whether run, a run of the kept tests with no mutant
// active, gave each of their units the observations, result, work, reach
// and infections of the first pass (check.mjs lines 3147 to 3159). A test
// left out may have set state that a kept one reads. The state can leave
// the observations alone and still decide whether a mutant changes a
// value, as an input of -1 or 0 does for n > 0 and n >= 0. A kept test that
// reads it outside its units fails there.
func (b baseline) reproduces(kept []string, run execution) bool {
	for name, want := range b.first.Records {
		root, _, _ := strings.Cut(name, "/")
		got, ok := run.Records[name]
		if slices.Contains(kept, root) && (!ok || got.Key != want.Key || got.Digest != want.Digest || got.Kind != want.Kind || got.Work != want.Work ||
			!maps.Equal(got.Hits, want.Hits) || !maps.Equal(got.Infected, want.Infected)) {
			return false
		}
	}
	return run.Status == "" && len(b.failedOnlyHere(run)) == 0
}

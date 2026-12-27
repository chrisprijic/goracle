package main

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/route"
)

// A unitKind is where a unit that reached a mutant falls in its chunks.
type unitKind int

const (
	namedUnit unitKind = iota // a case, or a fixed or constructed history
	generatedUnit
	determinismUnit
	// calibrationUnit judges the oracle and kills no mutant, so it runs in
	// no chunk.
	calibrationUnit
)

// generated matches the raw name of a campaign's unit of generated
// histories.
var generated = regexp.MustCompile(`^(?:fixed seed \d+|random seed): generated$`)

func kindOf(rec evidence.Record) unitKind {
	switch {
	case rec.Unit == "determinism" || strings.HasPrefix(rec.Unit, "determinism: "):
		return determinismUnit
	case rec.Route == route.Calibration:
		return calibrationUnit
	case generated.MatchString(rec.Unit):
		return generatedUnit
	}
	return namedUnit
}

// stepOf is a unit time's coarse step: 0 under 100 ms, and otherwise the
// largest of 100 ms, 200 ms, 400 ms, ... that it reaches, so that noise in a
// fast unit's time orders nothing.
func stepOf(d time.Duration) time.Duration {
	step := 100 * time.Millisecond
	if d < step {
		return 0
	}
	for step*2 <= d {
		step *= 2
	}
	return step
}

// chunks are the units that reached the mutant, but its calibrations, as the
// test processes of its runs run them, or nil when one whole run judges it:
// an authored mutant, or one whose site startup reached, can change any
// test. Named histories come first, then generated units, then determinism
// units. Within each kind, the units in which either pass saw a forced
// condition change come first, in chunks of their own. Each group runs its
// fastest units first, by coarse step and then in run order, and a chunk
// closes once its steps reach those of every chunk before it, and at least a
// second. A mutant that only calibrations reached has no chunk.
func (b baseline) chunks(row result, reached []string) [][]string {
	if row.authored() || b.first.Startup[row.ID] {
		return nil
	}
	var groups [2 * calibrationUnit][]string
	for _, name := range reached {
		kind := kindOf(b.rows[name])
		if kind == calibrationUnit {
			continue
		}
		group := 2*kind + 1
		if row.forced() && b.excluded[name] != nondeterministic && b.infected[name][row.ID] {
			group--
		}
		groups[group] = append(groups[group], name)
	}
	step := func(name string) time.Duration { return stepOf(b.first.Times[name]) }
	chunks, before := [][]string{}, time.Duration(0)
	for _, group := range groups {
		slices.SortFunc(group, func(x, y string) int {
			return cmp.Or(cmp.Compare(step(x), step(y)), cmp.Compare(b.first.Records[x].Seq, b.first.Records[y].Seq), strings.Compare(x, y))
		})
		start, sum := 0, time.Duration(0)
		for i, name := range group {
			if sum += step(name); sum >= max(time.Second, before) || i == len(group)-1 {
				chunks = append(chunks, b.inRunOrder(group[start:i+1]))
				start, before, sum = i+1, before+sum, 0
			}
		}
	}
	return chunks
}

// inRunOrder returns units in the order the first pass ran them.
func (b baseline) inRunOrder(units []string) []string {
	return slices.SortedFunc(slices.Values(units), func(x, y string) int {
		return cmp.Or(cmp.Compare(b.first.Records[x].Seq, b.first.Records[y].Seq), strings.Compare(x, y))
	})
}

// unitFilter is the -test.run filter that selects exactly units. Go splits
// it at each top-level |, and then each alternative at /.
func unitFilter(units []string) string {
	patterns := make([]string, len(units))
	for i, name := range units {
		patterns[i] = evidence.Pattern(name)
	}
	return strings.Join(patterns, "|")
}

// A chunk is units that one test process of a mutant's runs runs.
type chunk struct {
	units  []string // in the order they run
	filter string
	// unmutated runs the chunk with no mutant active, which decides whether
	// a kill in it stands, or is nil for the mutant's whole run, whose kill
	// always does.
	unmutated func() (execution, error)
}

// longestFilter is the longest filter a chunk can have. Windows limits a
// command line to 32767 characters.
const longestFilter = 30000

// plan returns the mutant's chunks, or nil when one whole run judges it, as
// it does when a chunk's filter would be too long. Mutants with the same
// chunk share its run with no mutant active, through unmutated.
func (r *runner) plan(binary string, b baseline, row result, reached []string, unmutated map[string]func() (execution, error)) []chunk {
	units := b.chunks(row, reached)
	if units == nil {
		return nil
	}
	chunks := make([]chunk, len(units))
	for i, c := range units {
		filter := unitFilter(c)
		if len(filter) > longestFilter {
			return nil
		}
		if unmutated[filter] == nil {
			unmutated[filter] = sync.OnceValues(func() (execution, error) { return r.execute(binary, "", filter, limits{}) })
		}
		chunks[i] = chunk{c, filter, unmutated[filter]}
	}
	return chunks
}

// stands reports whether a kill in a chunk stands, given run, the chunk run
// with no mutant active: it ended, and no unit failed, and no test outside
// its units, that did not in the baseline. A test fails there when one that
// the chunk leaves out set state that it reads, and then the mutant did not
// kill it. That holds for a nondeterministic unit too, since it passed.
func (b baseline) stands(run execution) bool {
	for name, rec := range run.Records {
		if rec.Kind != "" && !b.excluded[name].failing() {
			return false
		}
	}
	return run.Status == "" && len(b.failedOnlyHere(run)) == 0
}

// unchanged reports whether the mutant runs as the unmutated code does, so
// that the first pass stands for its run: its site records each value it
// changes, it changed none in either pass, and no nondeterministic unit
// reached it. A unit's changes include those of the package's startup.
func (b baseline) unchanged(row result, reached []string) bool {
	if row.authored() || !row.measured() || slices.ContainsFunc(reached, func(name string) bool { return b.excluded[name] == nondeterministic }) {
		return false
	}
	for _, sites := range b.infected {
		if sites[row.ID] {
			return false
		}
	}
	return true
}

// runs classifies the mutant by its runs, one test process each. A mutant
// that changes nothing has none, and the first pass stands for its run. The
// chunks run in order until the row so far is killed or a timeout, or a
// failing unit ended short, which blocks the mutant. A kill, or a failure
// outside every unit, that its chunk does not confirm, and a mutant with no
// chunks, get one whole run instead,
// which alone decides. The runs share the mutant's time. A run with no
// mutant active that chose a run or confirmed a kill counts toward whether
// the row's inputs are known.
func (r *runner) runs(binary string, b baseline, j *job) (result, error) {
	if j.unchanged {
		return b.classify(j.row, j.reached, b.first), nil
	}
	limit := operatorLimit
	if j.row.authored() {
		limit = r.spare
	}
	var run execution
	whole := func() ([]chunk, error) {
		s, err := j.schedule()
		run = execution{Spent: run.Spent, Untracked: run.Untracked || s.untracked}
		return []chunk{{units: b.inRunOrder(j.reached), filter: s.filter}}, err
	}
	chunks, units := j.chunks, j.reached
	if chunks == nil {
		var err error
		if chunks, err = whole(); err != nil {
			return j.row, err
		}
	} else {
		units = nil
		for _, c := range chunks {
			units = append(units, c.units...)
		}
	}
	row := b.classify(j.row, units, run)
	for len(chunks) > 0 {
		c := chunks[0]
		chunks = chunks[1:]
		next := execution{Status: "timeout", Cause: errOutOfTime.Error(), Running: c.units[0]}
		if run.Spent < limit {
			var err error
			if next, err = r.execute(binary, j.row.ID, c.filter, limits{work: b.unitLimit(), tests: limit - run.Spent}); err != nil {
				return j.row, err
			}
			next.Untracked = r.untracked(next)
		}
		run.add(next)
		row = b.classify(j.row, units, run)
		if (row.Outcome == outcomeKilled || len(b.failedOnlyHere(next)) > 0) && c.unmutated != nil {
			clean, err := c.unmutated()
			if err != nil {
				return j.row, err
			}
			run.Untracked = run.Untracked || r.untracked(clean)
			if !b.stands(clean) {
				if chunks, err = whole(); err != nil {
					return j.row, err
				}
				units = j.reached
				continue
			}
		}
		blocked := slices.ContainsFunc(c.units, func(name string) bool { return b.excluded[name].failing() && endedShort(next.Records[name]) })
		if row.Outcome == outcomeKilled || row.Outcome == outcomeTimeout || run.Status == "timeout" || blocked {
			break
		}
	}
	row.untracked = run.Untracked
	if run.Cause == errOutOfTime.Error() && !row.authored() {
		row.Cut = &cut{Of: len(units)}
		for _, name := range units {
			if _, ok := run.Records[name]; ok && name != run.Running {
				row.Cut.Ran++
			}
		}
	}
	return row, nil
}

// add appends next, a later run of the same mutant, to run, as classify reads
// them: next's units start after run's, and its status, when it has one,
// replaces run's.
func (run *execution) add(next execution) {
	if run.Records == nil {
		run.Records, run.Verdicts, run.Printed = records{}, map[string][]evidence.Record{}, map[string]string{}
	}
	last := uint64(0)
	for _, rec := range run.Records {
		last = max(last, rec.Seq)
	}
	for name, rec := range next.Records {
		rec.Seq += last
		run.Records[name] = rec
	}
	maps.Copy(run.Verdicts, next.Verdicts)
	run.Failed = append(run.Failed, next.Failed...)
	maps.Copy(run.Printed, next.Printed)
	if next.Status != "" {
		run.Status, run.Log, run.Cause, run.Running = next.Status, next.Log, next.Cause, next.Running
	}
	run.Spent += next.Spent
	run.Untracked = run.Untracked || next.Untracked
}

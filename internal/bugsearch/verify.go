package bugsearch

import (
	"context"
	"fmt"
	"strings"
)

// Verify checks a key as the scorer uses it: each bug's repro exits 1 on the
// snapshot, and for some listed fix, 1 on fix^ and 0 on fix.

// ClassRun is one class's runs: its repro is missing, or its exits.
type ClassRun struct {
	ID BugID
	// Missing names the repro path that was looked for; empty when it ran.
	Missing string
	Snap    ExitStatus
	Pairs   []ExitPair
}

// ExitPair is a repro's exits on fix^ and on fix.
type ExitPair struct{ Before, After ExitStatus }

func (r ClassRun) passes() bool {
	if r.Missing != "" || !r.Snap.is(1) {
		return false
	}
	for _, p := range r.Pairs {
		if p.Before.is(1) && p.After.is(0) {
			return true
		}
	}
	return false
}

// VerifyReport is the printed rows and the counts.
type VerifyReport struct {
	Lines   []string
	OK, Bad int
}

// verifyReport is one row per bug in key order, a warning per lookalike, and a total.
func verifyReport(order []BugID, runs []ClassRun, unusable []Unusable, lookalikes []string) VerifyReport {
	var rep VerifyReport
	rows := map[BugID]string{}
	for _, u := range unusable {
		rows[u.ID] = fmt.Sprintf("%s\tFAIL\t%s", u.ID, u.Reason)
		rep.Bad++
	}
	for _, r := range runs {
		if r.Missing != "" {
			rows[r.ID] = fmt.Sprintf("%s\tFAIL\tmissing %s", r.ID, r.Missing)
			rep.Bad++
			continue
		}
		pairs := make([]string, len(r.Pairs))
		for i, p := range r.Pairs {
			pairs[i] = fmt.Sprintf("(%s, %s)", p.Before.repr(), p.After.repr())
		}
		verdict := "FAIL"
		if r.passes() {
			verdict = "OK"
			rep.OK++
		} else {
			rep.Bad++
		}
		rows[r.ID] = fmt.Sprintf("%s\t%s\tsnap=%s pairs=[%s]", r.ID, verdict, r.Snap, strings.Join(pairs, ", "))
	}
	for _, id := range order {
		rep.Lines = append(rep.Lines, rows[id])
	}
	for _, l := range lookalikes {
		rep.Lines = append(rep.Lines, strings.TrimSpace(l)+"\tWARN\tlooks like a bug line, but it is indented or bulleted, so it is not checked")
	}
	total := "FAIL"
	if rep.Bad == 0 {
		total = "OK"
	}
	rep.Lines = append(rep.Lines, fmt.Sprintf("%s %d ok, %d failing", total, rep.OK, rep.Bad))
	return rep
}

// namedTrees answers a tree request with the revision itself, building nothing.
type namedTrees struct{ TreeSource }

func (n namedTrees) Tree(ctx context.Context, repo *Repo, rev string) (string, bool, error) {
	ok, err := n.Has(ctx, repo, rev)
	return rev, ok, err
}

// VerifyOptions are verify's collaborators.
type VerifyOptions struct {
	Trees    TreeSource
	RunRepro ReproRunner
	// Parallel bounds repros at once.
	Parallel int
	Warn     func(string)
}

// Verify checks repo's key and returns its report.
func Verify(ctx context.Context, repo *Repo, o VerifyOptions) (VerifyReport, error) {
	if _, err := assertSnapshotIntact(ctx, repo); err != nil {
		return VerifyReport{}, err
	}
	key, err := ReadKey(repo.Key)
	if err != nil {
		return VerifyReport{}, err
	}
	order, err := keyCommits(ctx, repo.Full, key, o.Warn)
	if err != nil {
		return VerifyReport{}, err
	}
	// A bug whose repro is missing builds no tree.
	var with, without []Bug
	for _, b := range key.Bugs {
		if reproFile(repo.KeyReproDir, b.ID) != "" {
			with = append(with, b)
		} else {
			without = append(without, b)
		}
	}
	ran, err := keyClasses(ctx, repo, order, o.Trees, with, key.Lines)
	if err != nil {
		return VerifyReport{}, err
	}
	named, err := keyClasses(ctx, repo, order, namedTrees{o.Trees}, without, key.Lines)
	if err != nil {
		return VerifyReport{}, err
	}
	var missing []ClassRun
	for _, c := range named.Classes {
		missing = append(missing, ClassRun{ID: c.ID, Missing: missingRepro(repo.KeyReproDir, c.ID)})
	}
	// A class runs its repros one after another, so the lanes bound the repros in flight.
	runs, err := mapPool(ctx, ran.Classes, o.Parallel, func(ctx context.Context, c KeyClass) (ClassRun, error) {
		repro := reproFile(repo.KeyReproDir, c.ID)
		run := ClassRun{ID: c.ID}
		var err error
		if run.Snap, err = o.RunRepro(ctx, repo, repro, repo.Snap); err != nil {
			return run, err
		}
		for _, p := range c.Pairs {
			var pair ExitPair
			if pair.Before, err = o.RunRepro(ctx, repo, repro, p.Before); err != nil {
				return run, err
			}
			if pair.After, err = o.RunRepro(ctx, repo, repro, p.After); err != nil {
				return run, err
			}
			run.Pairs = append(run.Pairs, pair)
		}
		return run, nil
	})
	if err != nil {
		return VerifyReport{}, err
	}
	ids := make([]BugID, len(key.Bugs))
	for i, b := range key.Bugs {
		ids[i] = b.ID
	}
	return verifyReport(ids, append(runs, missing...), append(ran.Unusable, named.Unusable...), key.Lookalikes), nil
}

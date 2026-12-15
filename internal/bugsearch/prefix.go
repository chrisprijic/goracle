package bugsearch

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/chrisprijic/goracle/internal/evidence"
)

// Prefix: which known bugs an oracle catches on one repo. It explores each
// fix's parent with the oracle files, replays every failure on the snapshot
// and on the fix, asks the judge about the stable flips, and scores.

// PrefixOptions are one prefix command's inputs.
type PrefixOptions struct {
	Repo *Repo
	// OracleRoot holds StagedFiles (every file) and OracleFiles (*_oracle_test.go).
	OracleRoot               string
	OracleFiles, StagedFiles []string
	Trees                    TreeSource
	// Judge is nil for --judge none: any stable flip counts.
	Judge        Judge
	JudgeOptions JudgeOptions
	Placebo      bool
	Seed         uint64
	TestLimit    time.Duration
	// CacheRoot is <cache>/prefix: run records, judge files, staged and scratch folders.
	CacheRoot string
	Framework string
	Warn      func(string)
}

// PrefixResult is the score with what the report needs beside it.
type PrefixResult struct {
	Score    PrefixScore
	Unusable []Unusable
	Lines    map[BugID]string
}

// Prefix scores the oracle files. The runs use copies of the oracle files
// taken once when it begins, so an edit while it runs changes nothing. It
// stops when ctx ends, with ctx's cause.
func Prefix(ctx context.Context, o PrefixOptions) (PrefixResult, error) {
	done, err := readSnapDone(o.Repo)
	if err != nil {
		return PrefixResult{}, err
	}
	if done == nil {
		return PrefixResult{}, fmt.Errorf("%s: its snapshot is not finished; run: goracle bug-search snapshot %s", o.Repo.Name, o.Repo.Name)
	}
	if _, err := assertSnapshotIntact(ctx, o.Repo); err != nil {
		return PrefixResult{}, err
	}
	stage := filepath.Join(o.CacheRoot, "staged", randomUUID())
	defer os.RemoveAll(stage)
	for _, f := range o.StagedFiles {
		data, err := os.ReadFile(filepath.Join(o.OracleRoot, f))
		if err == nil {
			err = os.MkdirAll(filepath.Dir(filepath.Join(stage, f)), 0o755)
		}
		if err == nil {
			err = os.WriteFile(filepath.Join(stage, f), data, 0o644)
		}
		if err != nil {
			return PrefixResult{}, err
		}
	}
	o.OracleRoot = stage
	return o.run(ctx, done.Seal)
}

type prefixRun struct {
	PrefixOptions
	seal, framework string
	files           [][2]string
}

// cachedRuns serves kept records and runs the rest in one batch, keeping each cacheable result.
func (p prefixRun) cachedRuns(ctx context.Context, jobs []OracleJob) (map[string]RunRecord, error) {
	run := OracleRun{OracleRoot: p.OracleRoot, OracleFiles: p.OracleFiles, StagedFiles: p.StagedFiles,
		Framework: p.Framework, TestLimit: p.TestLimit, ScratchDir: filepath.Join(p.CacheRoot, "scratch")}
	toolchains, err := run.toolchains(ctx, jobs)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(p.CacheRoot, p.Repo.Name, "runs")
	file := func(j OracleJob) string {
		return filepath.Join(dir, cacheKey(j, p.files, p.TestLimit.Seconds(), p.seal, p.framework, toolchains[j.ID])+".json")
	}
	out := map[string]RunRecord{}
	var todo []OracleJob
	for _, j := range jobs {
		var kept RunRecord
		// A record a crash left torn is no record.
		if data, err := os.ReadFile(file(j)); err == nil && json.Unmarshal(data, &kept) == nil {
			out[j.ID] = kept
		} else {
			todo = append(todo, j)
		}
	}
	if len(todo) == 0 {
		return out, nil
	}
	ran, err := run.Run(ctx, todo)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	for _, j := range todo {
		r := ran[j.ID]
		out[j.ID] = r
		if !r.cacheable() {
			continue
		}
		data, err := json.Marshal(r)
		if err != nil {
			return nil, err
		}
		tmp := file(j) + "." + randomUUID() + ".tmp"
		if err := os.WriteFile(tmp, data, 0o644); err != nil {
			return nil, err
		}
		if err := os.Rename(tmp, file(j)); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (o PrefixOptions) run(ctx context.Context, seal string) (PrefixResult, error) {
	repo := o.Repo
	key, err := ReadKey(repo.Key)
	if err != nil {
		return PrefixResult{}, err
	}
	order, err := keyCommits(ctx, repo.Full, key, o.Warn)
	if err != nil {
		return PrefixResult{}, err
	}
	kc, err := keyClasses(ctx, repo, order, o.Trees, key.Bugs, key.Lines)
	if err != nil {
		return PrefixResult{}, err
	}
	p := prefixRun{PrefixOptions: o, seal: seal}
	staged := slices.Clone(o.StagedFiles)
	slices.Sort(staged)
	for _, f := range staged {
		data, err := os.ReadFile(filepath.Join(o.OracleRoot, f))
		if err != nil {
			return PrefixResult{}, err
		}
		p.files = append(p.files, [2]string{f, string(data)})
	}
	if p.framework, err = frameworkID(ctx, o.Framework); err != nil {
		return PrefixResult{}, err
	}
	keyShas := map[SHA]bool{}
	for _, b := range key.Bugs {
		for _, s := range fixShas(b, order) {
			keyShas[s] = true
		}
	}

	explores := explorations(kc.Classes)
	skips := map[fixRef]PlaceboSkip{}
	if o.Placebo {
		for _, c := range kc.Classes {
			for _, pair := range c.Pairs {
				parent, err := revParse(ctx, repo.Full, string(pair.SHA)+"^")
				if err != nil {
					return PrefixResult{}, err
				}
				in := placeboInput{fixRef: fixRef{c.ID, pair.SHA}, ParentSHA: parent}
				if !keyShas[in.ParentSHA] {
					if in.Grandparent, _, err = o.Trees.Tree(ctx, repo, string(pair.SHA)+"^^"); err != nil {
						return PrefixResult{}, err
					}
				}
				if skips[in.fixRef] = placebo(in, keyShas); skips[in.fixRef] == "" {
					explores = append(explores, exploreJob{in.fixRef, PlaceboSide, in.Grandparent})
				}
			}
		}
	}
	exploreJobs := make([]OracleJob, len(explores))
	for i, e := range explores {
		exploreJobs[i] = OracleJob{ID: fmt.Sprintf("explore %d", i), Tree: e.Tree, Env: exploreEnv(o.Seed)}
	}
	explored, err := p.cachedRuns(ctx, exploreJobs)
	if err != nil {
		return PrefixResult{}, err
	}
	found := map[Side]map[fixRef]Exploration{RealSide: {}, PlaceboSide: {}}
	for i, e := range explores {
		found[e.Side][e.fixRef] = exploration(explored[exploreJobs[i].ID])
	}

	plan := append(replays(kc.Classes, RealSide, found[RealSide], repo.Snap, func(k KeyPair) string { return k.After }),
		replays(kc.Classes, PlaceboSide, found[PlaceboSide], repo.Snap, func(k KeyPair) string { return k.Before })...)
	replayJobs := make([]OracleJob, len(plan))
	for i, r := range plan {
		replayJobs[i] = OracleJob{ID: fmt.Sprintf("replay %d", i), Tree: r.Tree, Env: r.Failure.Replay.Env,
			Package: r.Failure.Replay.Package, Test: evidence.Pattern(r.Failure.Replay.Test)}
	}
	replayed, err := p.cachedRuns(ctx, replayJobs)
	if err != nil {
		return PrefixResult{}, err
	}
	results := map[string]ReplayResult{}
	for i, r := range plan {
		results[r.key()] = replayResult(replayed[replayJobs[i].ID], r.Failure)
	}
	replaysOf := func(side Side, ref fixRef, v Version) Replays {
		out := Replays{}
		for _, f := range found[side][ref].Failures {
			if r, ok := results[replayJob{ref, side, f, v, ""}.key()]; ok {
				out[failureKey(f)] = r
			}
		}
		return out
	}

	var bugRuns []BugRuns
	for _, c := range kc.Classes {
		b := BugRuns{ID: c.ID}
		for _, pair := range c.Pairs {
			ref := fixRef{c.ID, pair.SHA}
			f := FixRuns{Explore: found[RealSide][ref], Snapshot: replaysOf(RealSide, ref, OnSnapshot), Fix: replaysOf(RealSide, ref, OnFix)}
			if skip, ok := skips[ref]; ok {
				f.Placebo = &PlaceboRuns{Skip: skip}
				if skip == "" {
					f.Placebo.Explore = found[PlaceboSide][ref]
					f.Placebo.Snapshot = replaysOf(PlaceboSide, ref, OnSnapshot)
					f.Placebo.After = replaysOf(PlaceboSide, ref, OnFix)
				}
			}
			b.Fixes = append(b.Fixes, f)
		}
		bugRuns = append(bugRuns, b)
	}
	var judgedVerdicts map[string]bool
	if o.Judge != nil {
		dir := filepath.Join(o.CacheRoot, "judge", repo.Name)
		if judgedVerdicts, err = askJudge(ctx, dir, repo.Name, o.Judge, o.JudgeOptions, judgeRequests(bugRuns), kc.Lines); err != nil {
			return PrefixResult{}, err
		}
	}
	return PrefixResult{Score: score(bugRuns, judgedVerdicts), Unusable: kc.Unusable, Lines: kc.Lines}, nil
}

// askJudge writes each request as a file the judge reads, in a run folder of
// its own (no two runs see each other's evidence), and keeps the verdicts in
// the repo's judge folder, keyed by the request's path from <repo> on.
func askJudge(ctx context.Context, dir, repo string, judge Judge, o JudgeOptions, asked []JudgeAsk, lines map[BugID]string) (map[string]bool, error) {
	runRoot := filepath.Join(dir, "runs", randomUUID())
	defer os.RemoveAll(runRoot)
	run := filepath.Join(runRoot, repo)
	items := make([]PendingItem, len(asked))
	cands := map[BugID]string{}
	rows := map[BugID]string{}
	for i, a := range asked {
		text, finding, _ := requestText(lines[a.Bug], a.Bug, a.Failure)
		name := sha256Hex([]byte(requestKey(a.Bug, a.Failure)))[:12]
		file := filepath.Join(run, "repros", string(a.Bug), name+".txt")
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(file, []byte(text+"\n"), 0o644); err != nil {
			return nil, err
		}
		rows[a.Bug] += fmt.Sprintf("00:00:00 | %s | %s |\n", name, finding)
		cands[a.Bug] = lines[a.Bug]
		items[i] = PendingItem{Repro: file, Candidates: []BugID{a.Bug}}
	}
	for bug, text := range rows {
		if err := os.MkdirAll(filepath.Join(run, "out"), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(run, "out", string(bug)+".md"), []byte(text), 0o644); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	verdict, _, err := judgeItems(ctx, repo, dir, items, cands, judge, o)
	if err != nil {
		return nil, err
	}
	answers := map[string]any{}
	for i, a := range asked {
		if v, ok := verdict[items[i].Repro]; ok {
			answers[requestKey(a.Bug, a.Failure)] = v
		}
	}
	return verdicts(asked, answers), nil
}

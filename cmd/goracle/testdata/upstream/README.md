# Comparing the gap check with upstream

Read when: changing how `goracle gaps` judges a mutant, porting a change to upstream's judge, changing where the check keeps its results, changing what `goracle gaps watch` returns, or moving the pinned upstream commit.

`TestUpstreamJudging` in [`upstream_test.go`](../../upstream_test.go) fetches upstream TanStack Oracles at `upstream.Commit`, in [`internal/upstream`](../../../../internal/upstream/upstream.go), has it judge 10,000 generated mutants through `judge.mjs`, and compares every field of its decisions with the Go judge's. The judge imports no package, so nothing is installed.

`TestUpstreamStore` in [`upstream_store_test.go`](../../upstream_store_test.go) makes Git repositories with and without an origin, has `store.mjs` print the folder in which upstream stores the results of a package in each, and checks that Go stores them there.

`TestUpstreamWatch` in [`upstream_watch_test.go`](../../upstream_watch_test.go) writes 3,000 logs, and cursors and arguments, has `watch.mjs` read them with upstream's functions, and checks that `goracle gaps watch` returns the same lines, starts at the same line, and accepts the same options.

The first run at a commit needs the network. The checkout then stays in `goracle/upstream` in your user cache directory. Without Node, Git or a checkout the test skips, except in CI, where it fails.

This pin is newer than the runner's, [`ef99779`](../../../../testdata/upstream/README.md), because the Go judge follows upstream's rule that a property must list the code it judges, which came later.

## Move the pin

[A daily job](../../../../.github/workflows/upstream.yml) runs these tests against upstream's `main`. When one fails, upstream has changed. Run the same comparison:

```sh
GORACLE_UPSTREAM=main go test -count=1 -v -run TestUpstream ./cmd/goracle
```

Port the change, or add it to `accepted` with its reason, then set `upstream.Commit` to the commit that the test printed and run `go generate ./skills`, since [the skills](../../../../docs/agent-guide.md#how-the-skills-follow-tanstack-oracles) are compiled from the same commit. `GORACLE_UPSTREAM` takes a branch or a full commit SHA.

## Compare more cases

`GORACLE_UPSTREAM_CASES` sets the number of cases. A larger number keeps the first ones and adds to them.

```sh
GORACLE_UPSTREAM_CASES=400000 go test -count=1 -run TestUpstreamJudging ./cmd/goracle
```

## What a case holds

| Field | Meaning |
| --- | --- |
| `mutant` | The operator, the original text, and the evidence that no input shows it |
| `listed` | `false` when the owners only reach the mutant's code through calls |
| `authored` | `true` for a mutant that an author wrote, which has no site |
| `tests[].reaches`, `ratio`, `route` | Whether the test reached the mutant, its work bound, and its route |
| `tests[].first` | The first unmutated run: what it observed, its work (100 when absent), whether the mutant changed a value in it, whether it read a clock, the law it broke, and how it ended |
| `tests[].second`, `run` | What differs from `first` in the second unmutated run, and in the mutant's |
| `want` | What upstream decided |

`end` is `driver` for an error of the driver, `timeout` for a test past its time limit, `spin` for a cut at the work limit, and `idle` for a deadlock.

A mutant that no owner reached gets no run, as in upstream's check. Every case has an owner, since a mutant with none is `uncovered` before any judging.

`limits` holds upstream's limits, each with its inputs first: a unit's work, a mutant's work, the backstop and a mutant's time.

## Differences kept on purpose

`accepted` in `upstream_test.go` lists each one with its reason and the exact result Go owes instead. The test fails on any other difference, and when a listed one no longer occurs. [The gaps guide](../../../../docs/gaps.md#deliberate-differences) says what they mean to a user.

## Not covered

- Which tests a mutant's run selects, and the order they run in.
- A mutant's shared work budget being passed. `limits` compares its size, and `TestWorkBudget` covers the cut.
- Ownership, a check's arguments, printed lines, and how a run is captured.
- How a background run starts and ends. `TestBackground` and `TestBackgroundEnds` run the commands. Upstream also accepts an option without its dashes, such as `log x`, which Go refuses, and Go accepts `-log`.
- A failure outside every unit, and a test that wrote no record.

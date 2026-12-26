# Upstream recording of the gap check's judge

Read when: changing how `goracle gaps` judges a mutant, porting a change to upstream's judge, or moving the pinned upstream commit.

`judging.json` holds 1,500 generated mutants, how each one's tests ran, and what upstream TanStack Oracles decided at `a554455`. [`upstream_test.go`](../../upstream_test.go) gives the same runs to the Go judge and compares every field of the two decisions. It needs no Node, so `make check` runs it.

This pin is newer than the runner's, [`ef99779`](../../../../testdata/upstream/README.md), because the Go judge follows upstream's rule that a property must list the code it judges, which came later.

## Record

From the module root:

```sh
cmd/goracle/testdata/upstream/record.sh a554455 [CHECKOUT]
```

It takes upstream at the commit from `CHECKOUT`, a clone of upstream, or clones https://github.com/TanStack/oracles when none is given. The judge imports no package, so nothing is installed. It prints `no difference from judging.json at a554455` and exits 0, or prints the difference, replaces `judging.json` and exits 1. Run `go test -count=1 -run TestUpstream ./cmd/goracle` after the recording changes, and update the commit above when it moves.

## Compare more cases

`record.mjs` takes a number of cases and a seed after the commit. Use it when you port a rule or move the pin, to compare many more cases than the repository keeps. `CHECKOUT` is an upstream working tree at the commit.

```sh
node cmd/goracle/testdata/upstream/record.mjs CHECKOUT a554455 100000 7 >/tmp/cases.json
GORACLE_JUDGING=/tmp/cases.json go test -count=1 -run TestUpstreamJudging ./cmd/goracle
```

## Format

| Field | Meaning |
| --- | --- |
| `limits` | Upstream's limits: a unit's work, a mutant's work, the backstop and a mutant's time, each with its inputs first |
| `mutant` | The operator, the original text, and the evidence that no input shows it |
| `listed` | `false` when the owners only reach the mutant's code through calls |
| `authored` | `true` for a mutant that an author wrote, which has no site |
| `tests[].reaches`, `ratio`, `route` | Whether the test reached the mutant, its work bound, and its route |
| `tests[].first` | The first unmutated run: what it observed, its work (100 when absent), whether the mutant changed a value in it, whether it read a clock, the law it broke, and how it ended |
| `tests[].second`, `run` | What differs from `first` in the second unmutated run, and in the mutant's |
| `want` | What upstream decided |

`end` is `driver` for an error of the driver, `timeout` for a test past its time limit, `spin` for a cut at the work limit, and `idle` for a deadlock.

A mutant that no owner reached gets no run, as in upstream's check. Every case has an owner, since a mutant with none is `uncovered` before any judging.

## Differences kept on purpose

`accepted` in `upstream_test.go` lists each one with its reason and the exact result Go owes instead. The test fails on any other difference, and when a listed one no longer occurs. [The gaps guide](../../../../docs/gaps.md#deliberate-differences) says what they mean to a user.

## Not covered

- Which tests a mutant's run selects, and the order they run in.
- A mutant's shared work budget being passed. `limits` compares its size, and `TestWorkBudget` covers the cut.
- Ownership, arguments, printed lines, and how a run is captured.
- A failure outside every unit, and a test that wrote no record.

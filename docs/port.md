# Go port map

Read when moving an oracle suite from [TanStack Oracles at ef99779](https://github.com/TanStack/oracles/tree/ef99779e3cee77c93fa87e4792f38e0084d294ac) or checking coverage of the three upstream packages.

| Upstream capability | Go entry | Verification |
| --- | --- | --- |
| Law, history grammar, model, driver, check | [Property](reference.md) and [examples](../examples) | `go test -count=1 . ./examples/...` |
| Fixed and generated units, shrinking, generation | `Run`, [gen](../gen/gen.go) | `go test -count=1 . ./gen` |
| Data, trace isolation and error fidelity | [Data](data.md), `Exact`, `Differs` | `go test ./internal/data .` |
| Registration, routes, configuration and replay evidence | `Config`, [route](../route/route.go), `goracle replay` | `go test ./route .`, `TestReplayGuard` |
| Reach, calibration, probe controls, controlled time | `probe.Report`, `Calibration`, `UseClock`, `ClockTest`, `Settled`, `ScheduleFrom` | [Calibration fixtures](../testdata/calibrations/calibrations_test.go), [search](../examples/search/find_oracle_test.go) and `go test -race -run 'Clock|Schedul|Settled' .` |
| Declarations, call trees and test discovery | [declarations.Read](../declarations/declarations.go) | `go test ./internal/ownership` |
| Mutation switches, site evidence and authored edits | [goracle gaps](gaps.md), [site](instrument.md) | `TestTypedOverlay`, `TestCompiledCommand` |
| Baseline exclusions, classification, work budgets, ordinary tests and report filtering | `goracle gaps` | `TestJudgingEligibility`, `TestDeterministicWork`, `TestPersistentReports` |
| Cache, reuse audits and per-package daemon | [Reuse](reuse.md) | `go test -race ./internal/reuse ./cmd/goracle` |
| All nine ESLint rules and three configurations | [goracle lint](lint.md) and [lint.Check](../lint/lint.go) | `go test ./cmd/goracle ./internal/oraclelint` |
| Snapshot, verify, prefix, private keys, judge modes and scoring | [goracle bug-search](bug-search.md), [upstream's manifests](https://github.com/TanStack/oracles/tree/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/bug-search/bench) | `go test ./cmd/goracle ./internal/bugsearch` |
| Exploration, design, review, evaluation and setup workflows | [Five agent skills and installer](agent-guide.md) | `go test ./skills/...` |

## History sources

[Upstream `histories`](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L630-L728) maps to [`Property.Histories`](reference.md#histories-and-reach).

| Upstream | Go |
| --- | --- |
| Plain array or `EnumeratedHistories` | `Enumerated[H]` with a `Cases` slice |
| `GeneratedHistories` with a fast-check arbitrary | `Generated[H]` with a `gen.Arbitrary[H]` |
| `fixed` and `constructed` | `Fixed` and `Constructed` slices of `FixedHistory[H]` and `ConstructedHistory[H]` |
| `runOne` | `RunOne(t, h)` checks one supplied history |

## Where the runtimes differ

Go subtests and the gen package replace Vitest tasks and fast-check. Replay tokens, shrink paths and mutation keys belong to the Go suite. A JavaScript path or corpus cannot be loaded into a Go generator. A Go driver receives an explicit probe context. It must arrange for the code under test to use it. Where time matters it runs that code inside `UseClock`, which makes package `time` virtual instead of replacing timers.

The gap checker targets one pure Go package per invocation. It uses Go build constraints and type information in place of a TypeScript config, Vite plugins and JavaScript loaders. Both pool names isolate test binaries in processes. The [operators and measurement boundaries](instrument.md) cover Go syntax. A gap report concerns the chosen code and inputs only. The [linter](lint.md) reads Go syntax, with Go-specific checks for test registration and build constraints.

The benchmark accepts upstream manifests and Node reproduction scripts. Oracles run as Go tests. The public manifests point at upstream projects and may require their own toolchains. Private answers and live patches are external inputs. The automation tests use isolated local Git histories and a fixture judge. They do not contact a live judge.

The [reference](reference.md#deliberate-differences-from-upstream) lists where the runner differs from upstream on purpose.

## Cross-checking upstream

With Node installed and a checkout of the reference revision, run the following command from this module.

```sh
ORACLES_REFERENCE=/path/to/oracles go test -count=1 -v ./cmd/goracle -run TestUpstreamVerdicts
```

This compares outcomes and credited laws on 32,768 ordered triples, including multiple laws and excluded tests. The reference must be clean at the pinned revision. Without Node or a reference checkout the regular gate verifies the same matrix against a digest of the upstream results. Separate compiled Go tests exercise site reach, work limits, replay and caching. The optional comparison does not prove equivalence for arbitrary programs.

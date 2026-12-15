# Go port map

Read when moving an oracle suite from [TanStack Oracles at ef99779](https://github.com/TanStack/oracles/tree/ef99779e3cee77c93fa87e4792f38e0084d294ac) or checking coverage of the three upstream packages.

| Upstream capability | Go entry | Verification |
| --- | --- | --- |
| Law, history grammar, model, driver, check | [Property](reference.md) and [examples](../examples) | `go test -count=1 . ./examples/...` |
| Fixed and generated units, shrinking, native generation | `Run`, `Tape`, `Fuzz`, `FailureReport` | `go test -count=1 .` |
| Data, trace isolation and error fidelity | [Data](data.md), `Exact`, `Differs`, `AtCheckpoint` | `go test ./internal/data .` |
| Registration, routes, configuration and replay evidence | `Configure`, `ReadRunConfig`, `Parameters`, `RunCampaign`, `goracle replay` | `TestParameterProvenance`, `TestReplayGuard` |
| Reach, calibration, probe controls, logical time | `Probe`, `Clock`, `ScheduleFrom`, `WithinTurns` | [Control tests](../controls_test.go) and [search](../examples/search/find_oracle_test.go) |
| Declarations, call trees and test discovery | [declarations.Analyze](../declarations/declarations.go) | `go test ./internal/ownership` |
| Mutation switches, site evidence and authored edits | [goracle gaps](gaps.md), [site](instrument.md) | `TestTypedOverlay`, `TestCompiledCommand` |
| Baseline exclusions, classification, work budgets, ordinary tests and report filtering | `goracle gaps` | `TestJudgingEligibility`, `TestDeterministicWork`, `TestPersistentReports` |
| Cache, reuse audits and per-package daemon | [Reuse](reuse.md) | `go test -race ./internal/reuse ./cmd/goracle` |
| All nine ESLint rules and three configurations | [goracle lint](lint.md) and [lint.Check](../lint/lint.go) | `go test ./cmd/goracle ./internal/oraclelint` |
| Snapshot, verify, prefix, private keys, judge modes and scoring | [goracle bug-search](bug-search.md), [public manifests](../bench) | `go test ./cmd/goracle ./internal/bugsearch` |
| Exploration, design, review, evaluation and setup workflows | [Five agent skills and installer](agent-guide.md) | `go test ./skills/...` |

## History sources

[Upstream `histories`](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L630-L728) maps to [`Property.Histories`](reference.md#histories-and-reach).

| Upstream | Go |
| --- | --- |
| Plain array or `EnumeratedHistories` | `EnumeratedHistories[H]` with an `Enumerated` slice |
| `GeneratedHistories` with a fast-check arbitrary | `GeneratedHistories[H]` with an `Arbitrary` function that draws from a `Tape` |
| `fixed` and `constructed` | `Fixed` and `Constructed` slices of `FixedHistory[H]` and `ConstructedHistory[H]` |
| `runOne` | `Property.RunOne(h)` checks one supplied history |

Go also supports [`DiscoveryHistories[H]`](reference.md#pbt-discovery) for native pbt generators. Keep failures in `Fixed` for replay and mutation evidence.

## Where the runtimes differ

Go subtests and native fuzz inputs replace Vitest tasks and fast-check. Replay tokens, shrink paths and mutation keys belong to the Go suite. A JavaScript path or corpus cannot be loaded into a Go generator. A Go driver receives an explicit probe context and controlled clock. It must arrange for the code under test to use them. A Go scheduler yield does not guarantee another goroutine has run.

The gap checker targets one pure Go package per invocation. It uses Go build constraints and type information in place of a TypeScript config, Vite plugins and JavaScript loaders. Both pool names isolate test binaries in processes. The [operators and measurement boundaries](instrument.md) cover Go syntax. A gap report concerns the chosen code and inputs only. The [linter](lint.md) reads Go syntax, with Go-specific checks for test registration and build constraints.

The benchmark accepts upstream manifests and Node reproduction scripts. Oracles run as Go tests. The public manifests point at upstream projects and may require their own toolchains. Private answers and live patches are external inputs. The automation tests use isolated local Git histories and a fixture judge. They do not contact a live judge.

### The runner in `next/`

`next/` holds the new runner until it replaces the root package. `TestUpstream` compares it with a recording of upstream's own scenarios, described in [the recording's README](../next/testdata/upstream/README.md). It differs from upstream on purpose in these places.

- `Observe` never panics for bad data. The first value that is not data fails the history after the driver returns, even when the driver recovered. Later calls record nothing. Upstream throws into the driver instead.
- Default reach takes a value of string kind at checkpoint `reach` as the state's name. Any other value names the state by its data encoding, so no `String` or `Error` method runs. Upstream calls `String(value)`.
- An observation is a deep copy, except that error values inside it are shared, so `errors.Is` still matches sentinels.
- `Exact` marks an owed observation that was never recorded. That violation never outranks a driver error, even when an earlier observation has the owed checkpoint. Upstream compares checkpoint names only.
- Determinism compares two recordings by data equality, so map order never counts. When the two sides print alike, as `1` and `1.0` do, or differ only past the 2,000 bytes shown, the failure says so.
- `RunOne` runs under the property's `Timeout`, as a campaign unit does.
- Upstream fails a test at its timeout. Go cannot stop a goroutine, so a unit waits for its driver to return and then fails, and its failure names the history whose driver ran at the deadline. A driver still running at the deadline gets one notice on standard error at once, and `go test -timeout` ends one that never returns. A driver that returns as soon as its context is cancelled may get no notice, since nothing waits for it.
- A unit whose Timeout passes while it shrinks still fails as a timeout, and its text holds the failure the shrink had found, with that failure's command lines. The notice at the deadline holds the same report and names the running history as a shrink attempt. An attempt that ends past the deadline is discarded, whatever it returned. Upstream's timeout message holds no counterexample.
- A unit with a Timeout keeps a timer pending, and the Go runtime reports no deadlock while one is pending. So `goracle gaps` sees a deadlocked mutant under the no progress law only in a property with `Timeout: NoTimeout`. Otherwise the unit times out.
- `Run` checks every declaration and reports the first problem of each, then registers nothing if any failed. Upstream throws at the first problem of the first failing call.
- An ID or unit name may hold any character. Its subtest name escapes `%`, `/` and `#`, and an empty name runs as `%empty`. Go rejects a blank ID, which a replay could never select, and two names that Go's subtest rewriting makes equal. A property or unit whose subtest name another subtest of the same test took first fails with that reason, since its printed commands would select the other subtest.
- A Rerun line selects exactly one unit: each element of the test's name is anchored and quoted, and characters a shell reads are hex escapes. Upstream turns those characters into `.`, which can match a sibling.
- A campaign draws history `i` from its own generator, seeded with the campaign seed and `i`, so it draws other numbers than fast-check does. A Replay line replays Go's own stream.
- A history that misses a state it must enter names the states it did enter, for a constructed history as for a fixed one.
- A shrink keeps the first failure's kind, and a history that enters an undeclared state fails with a kind of its own. Upstream checks undeclared states outside its kind filter, so there a smaller history that enters one replaces a law failure (recorded scenario STRAY).
- A failed campaign unit also prints the first three smaller histories that failed another way, in the order the shrink tried them, and how many more there were. Upstream drops them. When the shrink tree panics, the last failure the shrink reached still decides, and the panic prints after it.
- A failed case, fixed history or campaign unit also prints a Saved line. It sets `GORACLE_REPLAY` to a token that holds the failing history as data and names the unit by test, file, property and name, so a replay judges that one history once and skips every other unit. A token names no prefix, so under a prefix other than `GORACLE` the line passes it to `goracle replay` with `--env-prefix`. A history whose data encoding does not decode back to the same bytes, such as one that holds a func, prints `no saved token` and the reason instead. So does a token that does not read back exactly as written, such as one that owes a state whose name is not valid UTF-8, and a token longer than 120 KiB, which a command line on Linux cannot carry. Upstream has no tokens.
- A calibration's `Difference` is a Go regular expression, and `Contains` builds one that matches text literally. A failure names a literal pattern as text the difference must contain, as upstream names a string.
- A calibration's corruption returns a trace whose every value must be data, or the unit fails. Upstream judges whatever the corruption returns.
- A bound calibration whose clean run breaks the law prints that violation in full. Upstream names only its law.
- A calibration without a history searches candidates, as upstream's does, and its corruption receives a copy of the clean trace, as a bound one's does. Upstream's search hands the corruption the recorded trace itself. When a candidate fails to build, resolve, record or judge, the failure names the calibration and the candidate. Upstream throws the bare error.
- A collect-only run, with `GORACLE_MANIFEST` set, appends one line per declaration as upstream's does, and adds the test's name and `Owns`. It names the file relative to the repository root, as a printed command does, where upstream writes the path Vitest gives. With `GORACLE_TARGET_FILE` set, a `Run` called from another test file registers nothing, whether or not the run collects, so the goracle command can run one file of a package. Upstream has no such variable.
- With `GORACLE_EVIDENCE_DIR` set, each unit writes the evidence record the goracle command reads, in the root package's format. Each unit has one route. A determinism, reach or calibration unit runs on the calibration route. A fixed seed unit stays on the fixed seed route for its drawn bases, as upstream's does. A random unit runs on the fixed seed route when `GORACLE_SEED` chose its seed and `GORACLE_DRAWN_SEED` is not `true`. A path replay runs on the fixed history route, and so does a token replay, except that the token of a case replays on the case route. The digest covers every observation of the unit, calibration and determinism recordings included, as upstream's does. A failure that is no violation, timeout or cut at `GORACLE_WORK_LIMIT` records the kind `crash`. A campaign failure's record also holds what its Replay line selects, which bug-search replays. The record holds no Saved token.
- A path or token replay with `GORACLE_REPLAY_WITNESS` set appends one witness line once its unit has judged the history in time, with the test and unit beside upstream's fields. A replay that judged nothing, such as one whose path has no such shrink child, writes none. The seed and path are `null` when a token has none, where upstream leaves out a missing path. A failed write prints to standard error, where upstream drops it.
- A probe control's clean histories are set in `State.Histories`, beside the `Probe` they force. Upstream keys them by state name in an option of their own. A repeated state takes them from its last declaration with a `Probe`, and a declaration with `Histories` but no `Probe` fails registration.

## Cross-checking upstream

With Node installed and a checkout of the reference revision, run the following command from this module.

```sh
ORACLES_REFERENCE=/path/to/oracles go test -count=1 -v ./cmd/goracle -run TestUpstreamVerdicts
```

This compares outcomes and credited laws on 32,768 ordered triples, including multiple laws and excluded tests. The reference must be clean at the pinned revision. Without Node or a reference checkout the regular gate verifies the same matrix against a digest of the upstream results. Separate compiled Go tests exercise site reach, work limits, replay and caching. The optional comparison does not prove equivalence for arbitrary programs.

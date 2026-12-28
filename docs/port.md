# Go port map

Read when moving an oracle suite from [TanStack Oracles at ef99779](https://github.com/TanStack/oracles/tree/ef99779e3cee77c93fa87e4792f38e0084d294ac) or checking coverage of the three upstream packages.

| Upstream capability | Go entry | Verification |
| --- | --- | --- |
| Law, history grammar, model, driver, check | [Property](reference.md) and [examples](../examples) | `go test -count=1 . ./examples/...` |
| Fixed and generated units, shrinking, generation | `Run`, [gen](../gen/gen.go) and its [fast-check coverage](fast-check.md) | `go test -count=1 . ./gen` |
| Data, trace isolation and error fidelity | [Data](data.md), `Exact`, `Differs` | `go test ./internal/data .` |
| Registration, routes, configuration and replay evidence | `Config`, [route](../route/route.go), `goracle replay` | `go test ./route .`, `TestReplayGuard` |
| Reach, calibration, probe controls, controlled time | `probe.Report`, `Calibration`, `UseClock`, `ClockTest`, `Settled`, `ScheduleFrom` | [Calibration fixtures](../testdata/calibrations/calibrations_test.go), [search](../examples/search/find_oracle_test.go) and `go test -race -run 'Clock|Schedul|Settled' .` |
| Declarations, call trees and test discovery | [declarations.Read](../declarations/declarations.go) | `go test ./internal/ownership` |
| Mutation switches, site evidence and authored edits | [goracle gaps](gaps.md), [site](instrument.md) | `TestTypedOverlay`, `TestCompiledCommand` |
| Baseline exclusions, classification, work budgets, ordinary tests and report filtering | `goracle gaps` | `TestJudgingEligibility`, `TestDeterministicWork`, `TestPersistentReports` |
| Cache, reuse audits and per-package daemon | [Reuse](reuse.md) | `go test -race ./internal/reuse ./cmd/goracle` |
| All nine ESLint rules, the `recommended` and `production` configurations, and Go's own `strict` | [goracle lint](lint.md) and [lint.Check](../lint/lint.go) | `go test ./cmd/goracle ./internal/oraclelint` |
| Snapshot, verify, prefix, private keys, judge modes and scoring | [goracle bug-search](bug-search.md), [upstream's manifests](https://github.com/TanStack/oracles/tree/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/bug-search/bench) | `go test ./cmd/goracle ./internal/bugsearch` |
| The seven agent skills and the docs they link to | [Compiled from upstream's](agent-guide.md#how-the-skills-follow-tanstack-oracles), and an installer | `go test ./skills/...` |

## Laws

goracle checks its own runner with oracles. Each one states a law of upstream's own oracle in full, except for the parts named here. Its model reads [pretend tests](../pretend_test.go) and [campaigns](../pretend_campaign_test.go), whose events are known in advance. A plain Go test compares the runner with the same model, since a broken runner also judges its own oracle.

| Upstream law | Oracle | Plain Go test | Left out |
| --- | --- | --- | --- |
| [`verdict`](https://github.com/TanStack/oracles/blob/a554455eb75338eaf9d2fd482b9fdd1b1e9a0711/packages/oracles/tests/oracle-property-self-oracle-suite.ts#L75-L82) | [`TestVerdict`](../verdict_oracle_test.go) | `TestVerdictInPlainGo`, `TestCampaignInPlainGo` | A trace that a clock spin cut short, until law `clock`. A history that holds a bigint, since a `*big.Int` is not data in goracle |
| [`reach`](https://github.com/TanStack/oracles/blob/a554455eb75338eaf9d2fd482b9fdd1b1e9a0711/packages/oracles/tests/oracle-property-self-oracle-suite.ts#L113-L132) | [`TestReach`](../reach_oracle_test.go) | `TestReachInPlainGo`, `TestCampaignInPlainGo` | Unknown keys of a source, and a state that is not a name, which do not compile in Go |
| [`agreement`](https://github.com/TanStack/oracles/blob/a554455eb75338eaf9d2fd482b9fdd1b1e9a0711/packages/oracles/tests/oracle-property-self-oracle-suite.ts#L199-L223) | [`TestAgreement`](../agreement_oracle_test.go), [`TestLateProbeCalls`](../late_oracle_test.go) | `TestAgreementInPlainGo` | Forced controls on selected histories, which law `calibration` covers. Two cases that Go has no counterpart for: a state named like a member of a JavaScript object, such as `constructor`, and late calls under a faked `queueMicrotask`. A late call after its test ended stops the process, and one after a timeout is ignored |
| [`calibration`](https://github.com/TanStack/oracles/blob/a554455eb75338eaf9d2fd482b9fdd1b1e9a0711/packages/oracles/tests/oracle-property-self-oracle-suite.ts#L133-L174) | [`TestCalibration`](../calibration_oracle_test.go), [`TestCalibrationChoice`](../calibration_choice_oracle_test.go) | `TestCalibrationInPlainGo`, `TestCalibrationChoiceInPlainGo`, `TestCalibrationKeepsPanics` | A wrong driver that makes a controlled clock spin, until law `clock`. How a reader may parse the text of a failure, since Go callers get the cause as an error. Extra properties on a fixed history, and a required difference that is not text, which do not compile in Go. The seeds of a search, which `TestMutantSearch` checks. Two histories with one name, which fail to load before any choice, as law `registration` says. That the chosen history is the very object that was declared, since goracle gives each run a copy of its data, until law `ownership`. The warning about a calibration without a history, which `TestWarnFirst`, `TestWarnSecond` and `TestSearchWarning` check in child processes |
| [`determinism`](https://github.com/TanStack/oracles/blob/a554455eb75338eaf9d2fd482b9fdd1b1e9a0711/packages/oracles/tests/oracle-property-self-oracle-suite.ts#L175-L185) | [`TestDeterminism`](../determinism_oracle_test.go), [`TestAgreement`](../agreement_oracle_test.go) for the probes | `TestDeterminismInPlainGo`, `TestDeterminismOfAList` for which cases of a list run twice, `TestDeterminismNamesTheHistory` | The order of keys in a map, which Go does not keep. A run that a controlled clock cut short, until law `clock`; `TestDeterminismSaysWhereTheRunsDiffer` has two. A property inside an enclosing suite, since a probe finds its run through the context, not the name of a test |
| [`registration`](https://github.com/TanStack/oracles/blob/a554455eb75338eaf9d2fd482b9fdd1b1e9a0711/packages/oracles/tests/oracle-property-self-oracle-suite.ts#L16-L45) | [`TestRegistration`](../registration_oracle_test.go), [`TestRegistrationNames`](../registration_names_oracle_test.go) | `TestRegistrationInPlainGo`, `TestRegistrationInGo` for what TypeScript checks and Go cannot | An ID names one law in its test here, not in its file, since Go runs a test by name. Two cases that differ only in a space and an underscore do not load without a `Label`, since `go test` shows them alike. The [reference](reference.md#deliberate-differences-from-upstream) lists the other names and seeds that load only once here. `Bases` of 0 means five, and a `Ratio` of 0 means no bound, since Go cannot tell 0 from a field left out. An `Owns` that is not a literal list, which `goracle lint` reports. Which values are data, until law `data`. Unknown keys, a probe on a list and a fraction of a base, which do not compile in Go |
| [`shrink`](https://github.com/TanStack/oracles/blob/a554455eb75338eaf9d2fd482b9fdd1b1e9a0711/packages/oracles/tests/oracle-property-self-oracle-suite.ts#L83-L85), [`shrink budget`](https://github.com/TanStack/oracles/blob/a554455eb75338eaf9d2fd482b9fdd1b1e9a0711/packages/oracles/tests/oracle-property-self-oracle-suite.ts#L86-L95), [`first failure`](https://github.com/TanStack/oracles/blob/a554455eb75338eaf9d2fd482b9fdd1b1e9a0711/packages/oracles/tests/oracle-property-self-oracle-suite.ts#L96-L99) | [`TestShrink`](../shrink_oracle_test.go) | `TestShrinkInPlainGo` | A `Timeout` of 0 means two minutes, since Go cannot tell 0 from a field left out, so only a negative one is none. An undeclared state never replaces the first failure here, as the [reference](reference.md#deliberate-differences-from-upstream) says. A deadlock on a controlled clock, until law `clock`. A run that takes longer than half of the timeout, a generator that panics while it shrinks and the text of a report, which `TestChildFixtures` checks |
| [`units`](https://github.com/TanStack/oracles/blob/a554455eb75338eaf9d2fd482b9fdd1b1e9a0711/packages/oracles/tests/oracle-property-self-oracle-suite.ts#L46-L61), [`constructed independence`](https://github.com/TanStack/oracles/blob/a554455eb75338eaf9d2fd482b9fdd1b1e9a0711/packages/oracles/tests/oracle-property-self-oracle-suite.ts#L62-L74), [`campaign budget`](https://github.com/TanStack/oracles/blob/a554455eb75338eaf9d2fd482b9fdd1b1e9a0711/packages/oracles/tests/oracle-property-self-oracle-suite.ts#L186-L192), [`seed-log`](https://github.com/TanStack/oracles/blob/a554455eb75338eaf9d2fd482b9fdd1b1e9a0711/packages/oracles/tests/oracle-property-self-oracle-suite.ts#L292-L297) | [`TestUnits`](../units_oracle_test.go), [`TestAppended`](../units_oracle_test.go) | `TestUnitsInPlainGo`, `TestAppendedInPlainGo` | goracle draws with a stream of its own, so it draws other numbers than fast-check, as the [reference](reference.md#deliberate-differences-from-upstream) says. `Bases` of 0 means five. The runs multiplier, which upstream leaves at one here. A path replay of a smaller history is in `TestShrink`. The bases that a failing build stops, and which bases are built and then dropped, which `TestChildFixtures` checks |
| [`membership`](https://github.com/TanStack/oracles/blob/a554455eb75338eaf9d2fd482b9fdd1b1e9a0711/packages/oracles/tests/oracle-property-self-oracle-suite.ts#L100-L112) | [`TestMembership`](../membership_oracle_test.go), [`TestRegistration`](../registration_oracle_test.go) for its place after every other mistake but one: two units of one name come last | `TestMembershipInPlainGo` | Which values each part of a generator takes back, such as `gen.Chain` or a filter, which the tests of package `gen` check. A generator that panics, and the text of a failure, which `TestChildFixtures` checks |

## History sources

[Upstream `histories`](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L630-L728) maps to [`Property.Histories`](reference.md#histories-and-reach).

| Upstream | Go |
| --- | --- |
| Plain array or `EnumeratedHistories` | `Enumerated[H]` with a `Cases` slice |
| `GeneratedHistories` with a fast-check arbitrary | `Generated[H]` with a `gen.Arbitrary[H]` |
| `fixed` and `constructed` | `Fixed` and `Constructed` slices of `FixedHistory[H]` and `ConstructedHistory[H]` |
| `runOne` | `RunOne(t, h)` checks one supplied history |

## Where the runtimes differ

Go subtests replace Vitest tasks. The gen package stands in for fast-check but does not cover all of it yet: [the fast-check coverage report](fast-check.md) lists each export with its Go form or the gap that remains, and the goal of eventual equivalence. Replay tokens, shrink paths and mutation keys belong to the Go suite. A JavaScript path or corpus cannot be loaded into a Go generator. A Go driver receives an explicit probe context. It must arrange for the code under test to use it. Where time matters it runs that code inside `UseClock`, which makes package `time` virtual instead of replacing timers.

The gap checker targets one pure Go package per invocation. It uses Go build constraints and type information in place of a TypeScript config, Vite plugins and JavaScript loaders. Both pool names isolate test binaries in processes. The [operators and measurement boundaries](instrument.md) cover Go syntax. A gap report concerns the chosen code and inputs only. The [linter](lint.md) reads Go syntax, with Go-specific checks for test registration and build constraints.

The benchmark accepts upstream manifests and Node reproduction scripts. Oracles run as Go tests. The public manifests point at upstream projects and may require their own toolchains. Private answers and live patches are external inputs. The automation tests use isolated local Git histories and a fixture judge. They do not contact a live judge.

The [reference](reference.md#deliberate-differences-from-upstream) lists where the runner differs from upstream on purpose.

## Upstream sources

Read when comparing a Go function with the upstream code it follows. Comments in the root package and gen name upstream functions but cite no lines. The lines are here, at ef99779.

| Go | Upstream | Lines |
| --- | --- | --- |
| `ResolvedProperty.collect` | `oracleProperty` | [oracle-property.ts 875–949](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L875-L949) |
| `collection.declare` | `oracleProperty`'s ID and `owns` checks | [oracle-property.ts 880–890](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L880-L890) |
| `defaultTimeout` | `timeoutOf` | [oracle-property.ts 951](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L951) |
| `property.selectReplay` | `assertReplayUnit` | [oracle-property.ts 962–982](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L962-L982) |
| `property.enumeratedUnits` | `enumeratedTests` | [oracle-property.ts 1014–1098](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L1014-L1098) |
| `property.decide`, a state outside a closed domain | `assertDeclared` in `enumeratedTests` | [oracle-property.ts 1049](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L1049) |
| `property.determinism` | `repeatedRecord` | [oracle-property.ts 1202–1236](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L1202-L1236) |
| `compareRuns`, its cut to 2000 | `determinismTest` | [oracle-property.ts 1584](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L1584) |
| `property.exec` | `runOne` and `judge` | [oracle-property.ts 1605–1664](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L1605-L1664), [oracle-property.ts 1749–1821](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L1749-L1821) |
| `property.clocked` | the clock spin in `runOne` | [oracle-property.ts 1621–1662](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L1621-L1662) |
| `record`, a forced probe | `close` in `recordGuarded` | [oracle-property.ts 1691–1700](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L1691-L1700) |
| `campaigns.build` | `buildBases` | [oracle-property.ts 1839–1862](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L1839-L1862) |
| `calibrationSeed` | `calibrationSeed` | [oracle-property.ts 1865–1870](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L1865-L1870) |
| `Calibration.rejects` | `calibrationRejection` | [oracle-property.ts 1961–1989](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L1961-L1989) |
| `property.bound` | `runBoundCalibration` | [oracle-property.ts 1992–2100](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L1992-L2100) |
| `property.calibrationUnits` | `calibrationTests` | [oracle-property.ts 2110–2271](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L2110-L2271) |
| `property.controls` | `forcedCalibrations` in `calibrationTests` | [oracle-property.ts 2122–2167](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L2122-L2167) |
| `warnedSearch` | `warnedCalibrationProperties` | [oracle-property.ts 2181–2191](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L2181-L2191) |
| `property.search` | the candidate search in `calibrationTests` | [oracle-property.ts 2208–2267](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L2208-L2267) |
| `property.generatedUnits` | `generatedTests`: its checks, then its units | [oracle-property.ts 2490–2669](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L2490-L2669), [oracle-property.ts 2903–2913](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L2903-L2913) |
| `property.bind` | the `probes` map in `generatedTests` | [oracle-property.ts 2496–2500](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L2496-L2500) |
| `campaigns.shrink` | `predicateFor` | [oracle-property.ts 2583–2632](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L2583-L2632) |
| `campaigns.constructedBases` | `constructedBases` | [oracle-property.ts 2650–2660](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L2650-L2660) |
| `campaigns.candidates` | `namedHistories` and the calibration candidates | [oracle-property.ts 2867–2902](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L2867-L2902) |
| `manifestLine` | `recordRegistration` | [oracle-property.ts 2957–2975](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-property.ts#L2957-L2975) |
| `Config.Read`, a fixed seed | `readOracleRunConfig` | [oracle-config.ts 149–153](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-config.ts#L149-L153) |
| `selectSeed` | `oracleCampaignSeed` | [oracle-config.ts 163–172](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-config.ts#L163-L172) |
| `Campaign.RandomParameters` | `oracleRandomParameters` | [oracle-config.ts 185–253](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-config.ts#L185-L253) |
| `WithFixedHistories` | `withOracleFixedHistories` | [oracle-config.ts 261–276](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-config.ts#L261-L276) |
| `Config.read` | `readRunConfig` | [oracle-environment.ts 123–227](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-environment.ts#L123-L227) |
| `collection.witness` | `witnessChannel`, `appendWitness` and `oracleReplayReporter` | [oracle-replay-witness.ts 20–60](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-replay-witness.ts#L20-L60), [oracle-replay-witness.ts 111–154](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-replay-witness.ts#L111-L154) |
| `Campaign.RecordReplay` | `recordOracleReplay` | [oracle-replay-witness.ts 81–92](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-replay-witness.ts#L81-L92) |
| `primary` | `primaryFingerprint` | [oracle-failure-fidelity.ts 38–51](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-failure-fidelity.ts#L38-L51) |
| `campaign.report` | the `OracleFailureReport` message | [oracle-failure-fidelity.ts 74–80](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-failure-fidelity.ts#L74-L80) |
| `Campaign.Run` | `run` in `createOracleFailureFidelity` | [oracle-failure-fidelity.ts 96–116](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-failure-fidelity.ts#L96-L116) |
| `Custom.run` | `assert` in `createOracleFailureFidelity` | [oracle-failure-fidelity.ts 117–136](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/src/oracle-failure-fidelity.ts#L117-L136) |
| `digest`, and `record` adding to it | `__oracleObserve` | [capture-setup.mjs 1110–1116](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/oracle-gaps/capture-setup.mjs#L1110-L1116) |
| `collection.runUnit`, a verdict after a cut | `earlyVerdictsOf` | [check.mjs 169–191](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/oracle-gaps/check.mjs#L169-L191) |

## Cross-checking upstream

`make check` compares the Go port with what upstream decides:

- `TestUpstream` compares the runner with [a recording](../testdata/upstream/README.md) of upstream at `ef99779`, and needs no Node.
- `TestUpstreamJudging` compares the gap check's judge with [upstream itself](../cmd/goracle/testdata/upstream/README.md), at the commit in `upstreamCommit`. It needs Node and Git, and fetches upstream once. A daily job runs it against upstream's `main`.
- `TestUpstreamStore` compares the folder that holds a package's results with the one upstream uses, in repositories with and without an origin.

Each test lists the differences the port keeps on purpose, and fails on any other. A change that ports upstream behavior adds a case for it. Its comments explain the behavior and cite no upstream file or line.

Separate compiled Go tests exercise site reach, work limits, replay and caching. These comparisons do not prove equivalence for arbitrary programs.

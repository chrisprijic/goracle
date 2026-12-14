# Upstream self-oracle coverage

Read when checking which upstream promises the Go tests exercise. See [the local commands and evidence](self-testing.md) for the enforcement rules.

The [reference checkout](https://github.com/TanStack/oracles/tree/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages) contained 145 property registrations in 55 files. Upstream HEAD still pointed at this revision on 2026-12-14. The inventory includes the self-oracle and replay-observation files outside the 53 `*.property.test.*` files. It expands the declaration, runtime-source, law-block, and ownership registrations. It excludes generated fixture strings. The guarded replay suite uses ordinary Vitest tests and appears separately below.

| Source under `packages/` | Files | Registered IDs |
| --- | ---: | ---: |
| `oracles/tests` | 5 | 5 |
| `oracles/oracle-gaps` | 20 | 45 |
| `eslint-plugin-oracles/tests` | 9 | 16 |
| `bug-search/tests/oracle` | 21 | 79 |

Of the 145 registrations, 131 have a runnable Go counterpart, including partial matches. Fourteen depend entirely on facilities the Go port lacks. Those rows show a dash and the reason. A registration can cover several laws. A Go property can test multiple upstream cases. The [execution list](../internal/selfcheck/testdata/properties.txt) names the Go subtests required to produce histories and calibrations. Ordinary tests are supporting evidence. Runtime-specific clauses and open gaps are listed separately.

## Runtime

| File | Registration | Go property | Behavior and limits |
| --- | --- | --- | --- |
| `config-oracle.property.test.ts` | `self-oracle.configuration` | `TestProcessConfig` | Fresh processes check the first registry read, prefix, selection, calibration, caller copies, and refusal without side effects. Go freezes prefix and registry after reading. |
| `route-oracle.property.test.ts` | `self-oracle.route` | `TestRouteHistory`, `TestProcessConfig` | A source model tracks seed declarations across reassignment, copying, JSON, reconstruction, and path replay. A campaign records the winning registration. Go passes parameters by value. |
| `oracle-property-scheduler-oracle.property.test.ts` | `self-oracle.scheduler` | `TestQueueModel`, `TestStepResult`, `TestFirstWord` | Ordered queue heads, bounded drain, child enqueue, and implicit and explicit queue names. A leading space gives an empty prefix in both runtimes. Upstream splits only at a literal space. Chris confirmed that Go also splits at tabs and newlines. Choices are unsigned integers. Synchronous callbacks have no promise settlement. |
| `within-turns-oracle.property.test.ts` | `self-oracle.within-turns` | `TestTurnDeadline` | Ready, idle, buffered, and nil channels with bounds from negative one through three. Go yields cannot establish the turn when another goroutine runs. |
| `oracle-property-self-oracle.test.ts` | `self-oracle.framework` | `TestSelfRegistration` and the framework laws below | Synthetic properties exercise the framework through its public execution paths. |

### Framework laws

The `self-oracle.framework` registration declares 22 laws. Its calibrations also require `trace` violations for incomplete evidence. Each parent runs synthetic properties in child copies of its own test binary. The independent checks read outcomes, histories, log lines and evidence records. Failures of the synthetic properties are inputs to those checks. A child that ends without a final status fails the driver.

| Upstream law | Go property | Behavior and limits |
| --- | --- | --- |
| `registration` | `TestSelfRegistration` | Generated specs over the full unit grammar predict every case, `fixed seed S`, `random seed`, `fixed history`, calibration, probe-control, reach and determinism unit. Injected faults cover owns, work ratio, duplicate id, registry, bases, runs, required state without construction, undeclared state, reserved and duplicate names, non-data history and calibration. goracle documents no load-error order, so Check accepts any applicable fault where upstream orders them. Missing probe bindings and missing predictions are checked separately. |
| `units` | `TestSelfUnits` | Two seeded child runs (98, 99) judge relations: each unit runs members of the language, a fixed history unit runs its case, drawn bases equal the same-named random unit at the same index, fixed bases are stable across runs. Upstream `seed + k` sampling is replaced by name-keyed streams, so the model checks relations, not a reimplemented stream. Passing alphabet only. A failing unit's shrink order is judged by `TestSelfShrink`. |
| `constructed independence` | `TestSelfConstructedIndependence` | Appended pair in one child at `ORACLE_SEED=11`. The generated unit and each shared construction's unit run the same histories in both properties, and the appended unit runs. Unseeded runs drawing other bases are witnessed by the two seeds of `TestSelfUnits`. |
| `verdict` | `TestSelfVerdict` | Enumerated and generated histories, predicted rank: data error, model panic on a cut trace, first recorded violation, clock spin, driver error, reach agreement, undeclared state, missed state. A stop after a violation stays that violation's cause. Integer histories, so bigint, Map and NaN values have no witness. On an enumerated history with both a violation and an undeclared state, Go reports the violation first. Upstream reports the undeclared state first. |
| `clock` (framework law `bounded clock`) | `TestSelfVerdict` | Clock specs with `MaxTimers` 5, item 7 spins. Law `bounded clock` at checkpoint `clock`, a violation recorded before the spin still decides, a model that panics on the cut trace is a model error. After a spin Go preserves the clock failure as the cause. Upstream preserves the later driver error. |
| `data` | `TestSelfVerdict`, `TestSelfRegistration` | A `func` or `chan` observation fails the history with a data error before every other verdict. A non-data enumerated history fails the load (registration fault `history`). The value-path wording and the JS value domain (-0 apart) have no Go counterpart. |
| `shrink` | `TestSelfShrink` | Each failing unit's counterexample keeps the kind and law of its own first failure, authored `Shrink` predicted by an independent greedy reduction, byte shrinking judged by fingerprint only, original read from the record detail. Units do not change one another. Data and reach failures are not drawn. |
| `shrink budget` | `TestSelfTimeout` | Named case: 600 slow shrink candidates under a 600 ms timeout still report the first failure's kind and law in time. Go reads `Timeout` 0 as the 120 s default, so the unlimited-shrink clause is not witnessed. Path replay shrinking no further is judged through `TestSelfReplay` reproduction. |
| `membership` | `TestSelfMembership` | `Accepts` stands for take-back. A fixed history or construction (prefix 5) outside the language fails the load naming property and history. Go builds constructions lazily, so a panicking build (prefix 9) fails its units, not the load. fast-check `.map` unmappers have no Go counterpart. |
| `reach` | `TestSelfReach` | Unit reach counts per declared state, an enumerated `reach` unit summing judged cases, a required state with none failing, full run against the reach unit run alone. Run alone, the reach unit fails on a case’s reach error that the full run leaves to the case. The model counts both passing and violating histories. The reach fixture offers no shrink candidates. With multiple undeclared states, map order can change the first diagnostic and the reduction path. |
| `calibration` | `TestSelfCalibration` | Bound calibrations run only their case, clean run must pass and enter declared states, wrong answer must break exactly the named law with the required difference text or pattern, unbound ones search candidates in order. Unknown case, pattern with difference and empty-matching pattern fail the load. Upstream warning text, receiving grammar, astral names and migration clauses have no Go counterpart. |
| `determinism` | `TestSelfDeterminism` | Enumerated `calibration: determinism` and per-history generated determinism units, noise of ±0 fails by data encoding, probe records compared. A determinism unit fails on a driver error, which the docs do not state. Map and Set order have no witness. |
| `campaign budget` | `TestSelfCampaignBudget` | Passing constructed units run bases plus drawn bases, generated units run `Runs` times the multiplier, the property total line equals the sum. Children strip parent replay variables. Failing and timed-out units owe no count. |
| `host RNG scope` | `TestSelfSeedLog` (partial) | Go reads `math/rand/v2` directly. There is no replaceable JavaScript host wrapper. A fresh process with no supplied seed logs its actual draw. Another process receives that seed and must repeat every random unit’s ordered histories. A calibration changes the replay result. |
| `agreement` (framework law `reach agreement`) | `TestSelfAgreement` | Probe modes agree, never, false, flip, late. Law `reach agreement` at `states` after a driver error and a violation, `never reached` wording, only agreed entries counted, forced-entry calibrations `saw-0 forced false/true`. Driver claims alone earn no reach for missing or false probes, or when an earlier violation prevents agreement. A late probe from a goroutine crashes the process. Upstream reports one unhandled error per call. |
| `timeout` | `TestSelfTimeout` | Named cases only: each unit on its own budget, a long stream, zero default, negative load. Go `Timeout` 0 is the 120 s default and a negative timeout fails the load, upstream reads 0 or less as no timeout. |
| `replay` | `TestSelfReplay` | Failing campaign and fixed units: the token replay (`ORACLE_REPLAY`, `ORACLE_TARGET_FILE`, anchored pattern) runs exactly that unit once on route `fixed history` with the same kind, law and checkpoint, a random unit's path replay runs one history and reports the same counterexample. `cmd/goracle replay` itself is judged by the guarded replay tests. A fixed unit whose failure is a drawn base names its fixed seed, so it replays by token only. |
| `replay-config` | `TestSelfReplayConfig` | Retired variables, `PATH requires SEED`, `PROPERTY requires PATH`, bad seed, bad path, `PATH requires PROPERTY`, unregistered property, `UNIT requires PROPERTY`, generated `PATH requires UNIT`, unknown or enumerated `UNIT`, custom prefix. Replay errors come after declaration errors. Go reports a non-integer seed before `PATH requires SEED` and documents no order, so Check accepts any applicable error. |
| `names` | `TestSelfNames` | Two child runs from different working and temp directories register identical unit names with no path. Integer histories, so an Error in a history has no witness. |
| `rerun` | `TestSelfReplay` | The printed command is shell-safe and its anchored pattern runs only that test when the name holds shell characters, extends another unit's name, or sits inside a nested suite. |
| `route` | `TestSelfRoute` | Records carry `fixed seed`, `random seed`, `fixed history`, `case` and `calibration` routes under a seeded run. A work ratio is registered only on routes that judge production. Path replay routes are judged by `TestSelfReplay`. Go calibration units also carry the ratio, which is not judged. |
| `seed-log` | `TestSelfSeedLog` | Drawn, replayed, chosen and seedless lanes: every random unit runs the logged seed and replaying it reruns the same histories. Go logs the seed in every random unit, upstream once per property in its first user, and a fixed unit drawing bases logs none. |
| `trace` | all `TestSelf*` via `runChild` | An incomplete child is a driver error of every law: a test without a final status, or a failed exit without a failed test. A child SIGKILL mutant fails every law with `ended without a status`. Gap: upstream auxiliary, teardown and late unhandled-error classes have no separate calibration, Go surfaces them as test failures. |

### Guarded replay

The nine named laws in `oracle-replay-command.test.ts` are ordinary Vitest tests. The Go command runs in a package with a saved token or uses a file and path. It has no npm launcher, Vitest option forwarding, or Vitest config search.

| Law | Exercised by | Go scope |
| --- | --- | --- |
| `address` | `TestSavedCounterexample` | Decode the printed token independently and check its file, seed, unit, path and reduced history. |
| `reproduce` | `TestSavedCounterexample`, `TestShrunkReplay` | Run the printed counterexample against broken and repaired drivers. Go expects the package directory. |
| `witness` | `TestFileReplay` | A successful child writes a complete record. Remove individual fields, report failure or add a second record. Each invalid run must be refused. |
| `rerun` | `TestGuardedPath`, `TestFixedAndCalibrationReplay`, `TestFileReplay` | Check selected tests and missing witnesses. Go uses `go test` for ordinary reruns. |
| `prefix` | `TestFileReplay` | Conflicting environment prefixes require explicit selection. |
| `options` | `TestExitCodes`, `TestFileReplay` | Help, test pattern and prefix. |
| `path` | `TestFileReplay` | A directory beginning with a dash works under `./`. Go refuses a basename starting with a dash. |
| `unique id` | `TestCampaignFailures`, `TestFileReplay` | Repetition in a file fails. The same ID in another file is independently addressable. |
| `cleanup` | `TestReplayCleanup` | The child completes an ordinary replay. On POSIX, SIGTERM must stop the child, fail the command and leave no replay directory. |

## Lint

Each driver renders Go files in a fresh module and invokes `oraclelint.Lint`. The model derives reports from the input templates and file roles. The calibrations drop, move, or invent reports. `TestLintTermination` covers the two-second checks embedded in registration, agreement, and recognition. Go permits recursive helpers but forbids module import cycles. The budget includes fixture setup and all strict rules. `TestReplayVariables` also exercises shared and private Go environment variables.

| File | Registration | Go property | Behavior and limits |
| --- | --- | --- | --- |
| `fixed-seed-oracle.property.test.js` | `lint.fixed-seed.census` | `TestFixedSeedCensus` | Seed and run count spellings, constants, variables, helpers and fixed seeds. Go has no witness exemption or literal run multiplier rule. Negative runs remain outside the model. |
| `fixed-seed-oracle.property.test.js` | `lint.fixed-seed` | `TestFixedSeed` | Generated mixtures of ambient sources and direct or indirect seed reads. Calibrations change report presence and kind. |
| `law-block-oracle.property.test.js` | `lint.law-block.law-block` | `TestLawBlockLaw` | Missing opening comment, directive-only groups, first declaration, and oracle file roles. |
| `law-block-oracle.property.test.js` | `lint.law-block.contract` | `TestLawBlockContract` | Fenced and indented contract blocks, arrows in strings, block comments and an unclosed fence. |
| `law-block-oracle.property.test.js` | `lint.law-block.public-contract` | `TestLawBlockPublic` | Test helpers in code, harmless lookalikes in strings or comments, and adjacent indented blocks. |
| `law-block-oracle.property.test.js` | `lint.law-block.budget` | `TestLawBlockBudget` | The upstream two-second ceiling on a module with 64 repetitions of each part. |
| `no-oracle-disable-oracle.property.test.js` | `lint.no-oracle-disable` | `TestNoOracleDisable` | Blanket and targeted directives across strict, recommended and production configs. Spaced directives remain outside the grammar. |
| `oracle-property-only-oracle.property.test.js` | `lint.oracle-property-only` | `TestOraclePropertyOnly` | Other property runners, direct fuzzing and direct evaluation. Go has no ESLint package settings. A dot-imported campaign escapes detection. |
| `owns-oracle.property.test.js` | `lint.owns` | `TestOwns` | Missing, empty and invalid owners, literals, aliases, variables, append and slice operations. Concatenated entries and inferred literals inside slices escape the reader. |
| `owns-oracle.property.test.js` | `lint.owns.budget` | `TestOwnsBudget` | The upstream two-second ceiling on a module with 50 repetitions of each site. |
| `probe-form-oracle.property.test.js` | `lint.probe-form.census` | `TestProbeFormCensus` | 27 probe forms, import variants, production and test files, and config. Go probes have no global JavaScript receiver or guard. |
| `probe-form-oracle.property.test.js` | `lint.probe-form` | `TestProbeForm` | Generated legal and illegal uses, repeated mentions on one line, dot imports and ignored files. Shadowed builtins remain outside the grammar. |
| `registration-only-oracle.property.test.js` | `lint.registration-only` | `TestRegistrationOnly` | Empty and incomplete registrations, direct assertions, helpers, benchmarks, examples and raw fuzzing. Helpers writing their own subtests draw importedRegistration. The existing Go fixtures also allow a helper that only calls a property’s Run method. Upstream distinguishes helpers that register their own tests. |
| `registration-only-oracle.property.test.js` | `lint.test-function-agreement` | `TestTestFunctionAgreement` | Rules agree on typed test handles, renamed imports and lookalikes. A handle copied to a local variable, a type alias of testing.T and a dot import of testing escape recognition. |
| `replay-observation-oracle.test.js` | `lint.replay-observation` | `TestReplayObservation` | Generated property budgets versus recorded data. An inferred property literal in a slice escapes singleRun. Go has no JS witness writer or stringify flow. |
| `test-source-recognition-oracle.property.test.js` | `lint.test-source-recognition` | `TestTestSourceRecognition` | Go test entry names, four prefixes, eight suffixes and methods. JavaScript module tables, annotations and settings have no Go counterpart. |

## Go process and cache checks

The gap command and the daemon have different lifetimes. Go passes evidence through files and uses a per-package lock. The Node preload hooks, shared worker buffers and PID-named session trees do not run here.

| Go property | Observation | Negative control |
| --- | --- | --- |
| `TestReportLifecycle` | Baseline before mutation progress. One terminal event and exit status for refusal, interrupt, termination and diffs of tracked and untracked sources. | Count an unowned edit as a gap. |
| `TestSessionOwnership` | An abandoned address and socket disappear. An actual serving process keeps its endpoints and sees the current client's environment. | Unlink a live socket, retain a stale address, or leak a client value. |
| `TestStorePublication` | Start reading an entry, replace it, finish the read and look up the new value. The bytes must describe one version. | Torn read and an injected in-place overwrite. |
| `TestCacheBoundary` | Compare path segments against the host's lexical membership predicate, including canceled segments and prefix collisions. | Admit a sibling sharing the same prefix. |
| `TestCacheInputs` | Change file contents with equal size and time, then restore them. Only reachable or declared inputs change the digest. | Reuse a stale import or invalidate on an unrelated sibling. |
| `TestCutOrder` | Check the first matching observation at or after a cut with an independent reverse scan. | Shift the returned position. |

## Gap reporting

Go uses compiled overlays, standard test binaries, a file for each evidence record and a per-package daemon. The table names the checks that run against those mechanisms. A dash means the upstream clause depends on a runtime facility with no Go equivalent or is an open gap.

| File | Registration | Go property | Behavior and limits |
| --- | --- | --- | --- |
| `gap-report-analysis-termination-oracle.property.test.mjs` | `oracle-gaps.analysis-termination` | `TestOverlayOracle`, `TestCallTreeOracle` | Every history runs ownership.Analyze and instrument.Build on a fresh module and must return. Lockfile ancestry is a Node package-manager concern with no Go counterpart. |
| `gap-report-capture-oracle.property.test.mjs` | `oracle-gaps.capture-records` | `TestRecordTransportOracle` | Read back every field. Ignore partial files and unrelated extensions. Concurrent writers cannot publish torn records. Byte chunks, UTF8 splits, delimiter search and descriptor retention read Node streams, N/A. |
| `gap-report-capture-oracle.property.test.mjs` | `oracle-gaps.capture-bound` | - | Go reads each record whole with os.ReadFile, no chunk-size parameter exists. |
| `gap-report-capture-records-oracle.property.test.mjs` | `oracle-gaps.capture-test-records` | `TestSiteTelemetryOracle` | Per-window hits, infections, branch outcomes, first three operand pairs, tick counts and clocked marks through the real site package in a child process. Assertion verdicts, batch copies and user globals are Vitest concepts, N/A. |
| `gap-report-capture-records-oracle.property.test.mjs` | `oracle-gaps.capture-hash-relations` | `TestSelfVerdict`, `TestSelfDeterminism` | Value fidelity through exact observations and repeated histories. Go uses structured data without capture hashes. |
| `gap-report-capture-records-oracle.property.test.mjs` | `oracle-gaps.capture-child-ownership` | `TestSiteTelemetryOracle` | A window owns the hits between its Begin and End, startup hits seed every window, hits between windows count nowhere. Child launches and equal display names do not arise in one Go test process. |
| `gap-report-classify-oracle.property.test.mjs` | `oracle-gaps.report-classify` | `TestClassifyEligibilityOracle`, `TestClassifyKillsOracle`, `TestClassifySurvivorsOracle`, `TestPersistentJudgment`, `TestReportLifecycle` | **classification, report completeness, reach agreement**. Covered through compareRuns, baseline.targets, baseline.classify and result.finish with 23 reached states. Rank among kill kinds follows classify.mjs and the TestUpstreamVerdicts digest, docs/gaps.md names no order. Flagged. **stdout, messages, stream, completion**. Gap keys and classes in the stream, one summary, publication, and stopped or refused runs. Exact prose remains outside the law. |
| `gap-report-declarations-oracle.property.test.mjs` | `oracle-gaps.declarations.oracle-file` | `TestDeclarationsOracle` | Go analog is the Declarations key set: a top-level test is a key exactly when its tree writes a string-slice Owns. Lowercase Testx and int Owns fields drawn. Lint-side file detection lives in internal/oraclelint, see the lint section. |
| `gap-report-declarations-oracle.property.test.mjs` | `oracle-gaps.declarations.entries` | `TestDeclarationsOracle` | Covered for literal, constant concatenation, package var, local, append, slices.Concat, slices.Clone, conversion, index, table field read, variadic wrapper, helper result, assignment and duplicates. Function variables, receivers, named results and external test packages stay with declarations_test.go. |
| `gap-report-declarations-oracle.property.test.mjs` | `oracle-gaps.declarations.problem` | `TestDeclarationsOracle` | Problems names exactly the tests with another package's call. Parse and type errors stay with declarations_test.go. |
| `gap-report-declarations-oracle.property.test.mjs` | `oracle-gaps.declarations.calls` | `TestRegistrationOnly`, `TestOwns` | Incomplete property calls, unreadable and missing owners. No TypeScript call spans. |
| `gap-report-declarations-oracle.property.test.mjs` | `oracle-gaps.declarations.compiler` | - | TypeScript compiler choice. |
| `gap-report-declarations-oracle.property.test.mjs` | `oracle-gaps.declarations.budget` | `TestDeclarationsOracle` | The Go reader checks whole packages with go list. The upstream two-second file-reading budget has no approved Go counterpart and is open. |
| `gap-report-declarations-oracle.property.test.mjs` | `oracle-gaps.declarations.parses` | - | TypeScript reading cache, Go Analyze keeps no cache between calls. |
| `gap-report-mutant-validity-oracle.property.test.mjs` | `oracle-gaps.report-mutant-validity` | `TestOverlayOracle`, `TestClassifySurvivorsOracle` | Go is typed, so the JS no-type-skip decision does not transfer. Go promises every table site except folded constants (folded comparison and folded zero return drawn) and judges dead-code and outside-annotation as survivor classes. |
| `gap-report-mutant-validity-scope-oracle.property.test.mjs` | `oracle-gaps.optional-call-scope` | `TestOverlayOracle` | Inactive overlay returns original results for nine inputs, shadowed site alias drawn. Direct eval and optional calls are JS, N/A. |
| `gap-report-native-preload-oracle.property.test.mjs` | `oracle-gaps.native-preload-context` | - | Node loader initializer. |
| `gap-report-native-preload-oracle.property.test.mjs` | `oracle-gaps.native-preload-work` | - | Node loader registration work. |
| `gap-report-native-telemetry-oracle.property.test.mjs` | `oracle-gaps.native-telemetry` | `TestSiteTelemetryOracle` | Go telemetry is in-process site counters, judged per window. No native addon boundary. |
| `gap-report-native-telemetry-oracle.property.test.mjs` | `oracle-gaps.native-worker-ownership` | - | Node worker threads. |
| `gap-report-native-telemetry-oracle.property.test.mjs` | `oracle-gaps.native-launch-overloads` | - | Node launch argument overloads. |
| `gap-report-native-telemetry-oracle.property.test.mjs` | `oracle-gaps.native-worker-environment` | - | Node worker environment. |
| `gap-report-oracle.property.test.mjs` | `oracle-gaps.report` | `TestOverlayOracle`, `TestSelectionOracle`, `TestCallTreeOracle`, `TestDeclarationsOracle`, `TestClassifyEligibilityOracle`, `TestClassifyKillsOracle`, `TestClassifySurvivorsOracle`, `TestReportLifecycle`, `TestPersistentJudgment`, `TestDaemonIdentity`, `TestCacheInputs` | **enumeration, keys, key stability, probe-only code**. Covered for the int and bool grammar: exact sites, IDs, unique keys stable under lines above and a function below, probe statements without sites, selection by ID and key. Other Go operators only in TestTypedOverlay. **ownership**. call tree, interface dispatch, function tables, file entries, Validate refusals, declarations. **classification, report completeness, reach agreement, baseline lead**. Baseline eligibility, blocked and provisional rows covered. The baseline must appear before the first mutation progress line. The untracked-source CLI fixture must publish two unowned sites even though the exit code is zero. **diff base**. Diff selection with line spans, explicit IDs outside the diff, and an untracked source. Its first and last lines both qualify. **greppable stream, streaming, stopping, output namespace**. CLI output and stream, baseline interruption, SIGTERM, refusal to overwrite existing output and publication. No assertion about delivery latency. **incremental equals cold, one daemon, a tracked change restarts the daemon**. Cold and warm verdicts agree. A test edit invalidates evidence. The Go daemon restarts for changed CLI code and can reuse its process across input changes. |
| `gap-report-path-operations-oracle.property.test.mjs` | `oracle-gaps.path-relations` | `TestCacheBoundary`, `TestSourceSpellingOracle` | Directory membership, lexical prefixes, canceled segments and escaping links on the host platform. |
| `gap-report-path-operations-oracle.property.test.mjs` | `oracle-gaps.path-imports` | - | JS import specifiers. |
| `gap-report-path-operations-oracle.property.test.mjs` | `oracle-gaps.path-publication` | `TestRecordTransportOracle`, `TestStorePublication` | Concurrent readers observe complete records. An open reader interrupted during replacement sees one whole version. |
| `gap-report-path-spelling-oracle.property.test.mjs` | `oracle-gaps.report-path-spelling` | `TestSourceSpellingOracle`, `TestSpellingOracle` | Covered for --package and --source spellings and for declarations.Analyze directories. An unresolved symlink proved unobservable through Graph, so that calibration was dropped. Go keeps host separators. |
| `gap-report-probe-form-oracle.property.test.mjs` | `oracle-gaps.report-probe-form` | `TestOverlayOracle`, `TestProbeForm`, `TestProbeFormCensus` | Probe-only code has no site. Strict lint checks legal and illegal call forms. |
| `gap-report-runtime-source-oracle.property.test.mjs` | `oracle-gaps.runtime-source-copy` | - | JS runtime source copies. |
| `gap-report-runtime-source-oracle.property.test.mjs` | `oracle-gaps.runtime-source-scope` | - | JS runtime source scope. |
| `gap-report-runtime-source-oracle.property.test.mjs` | `oracle-gaps.runtime-source-binding` | - | JS ambient manifest binding. |
| `gap-report-session-oracle.property.test.mjs` | `oracle-gaps.session-liveness` | `TestSessionOwnership` | Go checks a live lock instead of querying a PID. No signal-zero error branches. |
| `gap-report-session-oracle.property.test.mjs` | `oracle-gaps.session-name` | `TestSessionOwnership` | Distinct packages have distinct addresses. Go has no PID-named session tree. |
| `gap-report-session-oracle.property.test.mjs` | `oracle-gaps.session-cleanup` | `TestSessionOwnership` | Preserve a live endpoint and clear a stale one. No recursive directory removal in Go. |
| `gap-report-session-oracle.property.test.mjs` | `oracle-gaps.session-host` | `TestSessionOwnership`, `TestDaemonIdentity` | Real daemon clients, live endpoints, client isolation and replacement across code identities. |
| `gap-report-session-oracle.property.test.mjs` | `oracle-gaps.session-metadata-work` | - | No recursive session removal. |
| `gap-report-static-oracle-dispatch.property.test.mjs` | `oracle-gaps.report-static-dispatch` | `TestCallTreeOracle` | A reader of a package-level function table owns the functions in it. Object spread and dynamic property reads are JS, N/A. |
| `gap-report-static-oracle.property.test.mjs` | `oracle-gaps.report-static` | `TestOverlayOracle`, `TestCallTreeOracle`, `TestSelectionOracle`, `TestPersistentJudgment`, `TestReportLifecycle` | **keys, key stability, enumeration, ownership, probe-only code**. Covered as in the oracle-gaps.report rows above. **report-shaped ending, no-mutant behavior, output namespace**. Report shape, output collision and refusal. Go has no separate static report command. **rune placement, super unconditional**. Svelte runes and JS super calls. |
| `gap-report-static-oracle.property.test.mjs` | `oracle-gaps.report-anchor-scope` | `TestOverlayOracle` | Keys are unique and survive lines above and a function below. Innermost-statement anchoring is not drawn beyond one if and two returns. |
| `gap-report-subprocess-oracle.property.test.mjs` | `oracle-gaps.subprocess-switch` | `TestSiteSwitchOracle`, `TestOverlayOracle` | original value once when inactive, exactly the operator change when active, short circuits kept, float ties, NaN and -0 drawn, compiled overlay results checked. |
| `gap-report-subprocess-oracle.property.test.mjs` | `oracle-gaps.subprocess-loader` | - | ESM loader substitution. |
| `gap-report-subprocess-oracle.property.test.mjs` | `oracle-gaps.native-resolution` | `TestCacheBoundary`, `TestCacheInputs` | Go uses the module cache boundary and local dependency contents. Node module resolution has no direct counterpart. |
| `gap-report-transport-oracle.property.test.mjs` | `oracle-gaps.native-transport-certainty` | `TestClassifyKillsOracle` | Clocked work and unreproducible routes cannot earn a kill (clocked work and random-only-kill states). No process boundary in Go. |
| `gap-report-transport-oracle.property.test.mjs` | `oracle-gaps.native-cache-inputs` | `TestCacheInputs`, `TestPersistentJudgment` | Changes to tracked inputs invalidate evidence, including edits to tests alone. |
| `gap-report-typecheck-oracle.property.test.mjs` | `oracle-gaps.report-typecheck` | `TestOverlayOracle` | Typed Go overlays compile before execution. Ordinary TestPersistentReports checks invalid authored edits. The separate TypeScript typecheck mode and its exit codes have no Go counterpart. |

Go also checks exact subtest selection through a compiled child in `TestPatternOracle` and witness token round trips in `TestRecordTransportOracle`. The fixture strings for native transport and cache values in the upstream transport suite do not register additional properties.

## Bug search

Go builds temporary Git histories, patches, snapshots and trees. Tests that need a judge use a local executable. Network services, private answer keys and external repositories are outside the check. The command tests use a real Go toolchain. Focused tests substitute individual commands to control timing, failure and corrupted output. The three library IDs in upstream fixture strings are inputs to the tests.

| File | Registration | Go property | Behavior and limits |
| --- | --- | --- | --- |
| `bench-fetch.oracle.property.test.ts` | `bug-search.key.fetch` | `TestKeyFetch` | A post-clone fix triggers a fetch. Local and unreachable histories exercise both outcomes. |
| `bench-key.oracle.property.test.ts` | `bug-search.key.bug-lines` | `TestKeyBugLines` | Read the key in order across BOM, CRLF, invalid bytes, truncated UTF-8 and indented lookalikes. |
| `bench-key.oracle.property.test.ts` | `bug-search.key.flags` | `TestKeyFlags`, `TestBenchManifest` | Read flag columns, case variants and optional reasons. The manifest check also verifies both flag lists. Go exposes each source separately. It lacks the upstream merged map. |
| `bench-key.oracle.property.test.ts` | `bug-search.key.repeated-id` | `TestKeyRepeatedID` | Reject duplicate IDs and identify all repeated entries. |
| `bench-key.oracle.property.test.ts` | `bug-search.key.fixes` | `TestKeyFixes` | Resolve full and abbreviated commit IDs, deduplicate and preserve first appearance. |
| `bench-live.oracle.property.test.ts` | `bench-live.chain` | `TestBenchLiveChain` | Apply patches in sequence starting at the base commit. Compare the chain with independently made commits. |
| `bench-live.oracle.property.test.ts` | `bench-live.shas` | `TestBenchLiveShas` | Vary Git configuration, environment, paths and chain length. The same patch prefix must yield the same commits. |
| `bench-live.oracle.property.test.ts` | `bench-live.patch` | `TestBenchLivePatch` | Refuse an inapplicable patch and name it. |
| `bench-live.oracle.property.test.ts` | `bench-live.scratch` | `TestBenchLiveScratch` | Observe the Git index location under a cache and check for leaked scratch space. |
| `bench-manifest.oracle.property.test.ts` | `bug-search.bench.manifest` | `TestBenchManifest` | Check field types, repo order, live patches and flags. A missing base names `base`. A malformed SHA string names `live`. |
| `bench-manifest.oracle.property.test.ts` | `bug-search.bench.unknown-field` | `TestBenchUnknownField` | Reject an extra field by name. |
| `bench-manifest.oracle.property.test.ts` | `bug-search.bench.one-repo-fails-alone` | `TestBenchFailsAlone` | A broken folder cannot hide its valid neighbor. Include an empty live object. |
| `bench-manifest.oracle.property.test.ts` | `bug-search.bench.paths` | `TestBenchPaths` | Check command line, environment and home directory path precedence. |
| `bench-manifest.oracle.property.test.ts` | `bug-search.bench.knobs` | `TestBenchKnobs` | Parse positive ASCII integers. Empty values and the order of simultaneous errors remain open. |
| `bench-seal.oracle.property.test.ts` | `bench-seal.digest` | `TestBenchSealDigest` | Compute the digest independently across ten filesystem edits. |
| `bench-seal.oracle.property.test.ts` | `bench-seal.read-only` | `TestBenchSealReadOnly` | Check writable bits, hard links, empty directories, nested dependency folders and FIFOs. |
| `bench-seal.oracle.property.test.ts` | `bench-seal.intact` | `TestBenchSealIntact` | Report added, changed and removed files on a sealed snapshot. |
| `bench-snapshot-concurrent.oracle.property.test.ts` | `bench-snapshot.concurrent` | `TestBenchSnapshotConcurrent` | Five lock conditions check publication of a complete build. No remote-host lock fixture. |
| `bench-snapshot.oracle.property.test.ts` | `bench-snapshot.clone` | `TestBenchSnapshotClone` | Clone three local upstreams with changes on the main branch or another ref. |
| `bench-snapshot.oracle.property.test.ts` | `bench-snapshot.setup` | `TestBenchSnapshotSetup` | Use a local pnpm substitute to check setup paths, failure and timeout behavior. |
| `bench-snapshot.oracle.property.test.ts` | `bench-snapshot.rebuild` | `TestBenchSnapshotRebuild` | Vary cutoff, URL, setup and force. Both implementations rebuild the live chain on a current snapshot, so unchanged live refs alone cannot prove no work. |
| `bench-snapshot.oracle.property.test.ts` | `bench-snapshot.failure` | `TestBenchSnapshotFailure` | Exercise ten failure modes. Go renders the permission error in words. |
| `bench-snapshot.oracle.property.test.ts` | `bench-snapshot.marker` | `TestBenchSnapshotMarker` | Compare marker freshness against command start. |
| `bench-trees.oracle.property.test.ts` | `bench-trees.content` | `TestBenchTreesContent` | Resolve real paths and compare the selected archive with its published tree. |
| `bench-trees.oracle.property.test.ts` | `bench-trees.deps` | `TestBenchTreesDeps` | Generate dependency layouts and compare links with the snapshot. |
| `bench-trees.oracle.property.test.ts` | `bench-trees.whole` | `TestBenchTreesWhole` | Concurrent builders must expose a complete tree at a common location. |
| `bench-trees.oracle.property.test.ts` | `bench-trees.current` | `TestBenchTreesCurrent` | Force a new snapshot while a tree build is in progress. |
| `bench-trees.oracle.property.test.ts` | `bench-trees.reuse` | `TestBenchTreesReuse` | Require reuse only when the inputs still match. |
| `bench-trees.oracle.property.test.ts` | `bench-trees.setup` | `TestBenchTreesSetup` | Check seven tree setup scenarios with a local pnpm substitute. |
| `bench-trees.oracle.property.test.ts` | `bench-trees.no-commit` | `TestBenchTreesNoCommit` | A missing commit has no tree. Asking whether a tree exists cannot build it. |
| `bench-trees.oracle.property.test.ts` | `bench-trees.current.clone-replaced` | `TestBenchTreesCloneReplaced` | Replace the clone during setup and check which snapshot the published tree came from. |
| `bench-trees.oracle.property.test.ts` | `bench-trees.failure` | `TestBenchTreesFailure` | Five failures include a missing blob and a clone moved while Git archives it. |
| `cli-cache.oracle.property.test.ts` | `bug-search.cli.cache` | `TestCliCache` | Repeat and vary prefix commands. A test substitute counts launches and simulates a timeout. |
| `cli.oracle.property.test.ts` | `bug-search.cli` | `TestCliScenario` | Run snapshot, verify and prefix with real local Go tests and repros, an isolated judge and a local pnpm substitute. |
| `cli.oracle.property.test.ts` | `bug-search.cli.usage` | `TestCliUsage`, `TestCliInstalled` | Check arguments, help and installed command paths. Go accepts 64-bit seeds above the JavaScript safe range. Use `--seed=-3` for a negative value. |
| `judge-concurrent.oracle.property.test.ts` | `bug-search.judge.concurrent` | `TestJudgeConcurrent` | Concurrent judge calls must keep separate request and answer files. |
| `judge-cut.oracle.property.test.ts` | `bug-search.judge.cut` | `TestJudgeCut` | Truncate repros and findings at 1,500 and 400 Unicode code points. |
| `judge.oracle.property.test.ts` | `bug-search.judge.batches-and-retries` | `TestJudgeBatchesAndRetries` | Bound each batch and retry unanswered requests once. |
| `judge.oracle.property.test.ts` | `bug-search.judge.cache` | `TestJudgeCache` | Vary the path, finding, repro prefix and candidates to test cache identity. |
| `judge.oracle.property.test.ts` | `bug-search.judge.cache-only` | `TestJudgeCacheOnly` | Require cache-only mode to leave misses unanswered without invoking the judge. |
| `judge.oracle.property.test.ts` | `bug-search.judge.claude` | `TestJudgeClaude` | Check arguments, input files, answer parsing and termination against a local executable. |
| `judge.oracle.property.test.ts` | `bug-search.judge.malformed-pair` | `TestJudgeMalformedPair` | Ignore damaged pairs and retain valid answers. Go uses UUIDs for pair IDs. |
| `judge.oracle.property.test.ts` | `bug-search.judge.newer-pair` | `TestJudgeNewerPair` | Prefer the newest answer when two pairs disagree. |
| `judge.oracle.property.test.ts` | `bug-search.judge.batch-size` | `TestJudgeBatchSize` | Reject nonpositive batch sizes. |
| `prefix-judge.oracle.property.test.ts` | `bug-search.prefix.judge-inputs` | `TestPrefixJudgeInputs` | Hold a batch open while a competing run writes its own evidence. |
| `prefix-plan.oracle.property.test.ts` | `bug-search.prefix.what-runs` | `TestPrefixWhatRuns` | Explore each usable parent and replay on the snapshot and fix. |
| `prefix-plan.oracle.property.test.ts` | `bug-search.prefix.placebo` | `TestPrefixPlacebo` | Exclude confounded placebo pairs and those without a grandparent. |
| `prefix-plan.oracle.property.test.ts` | `bug-search.prefix.placebo-trees` | `TestPrefixPlaceboTrees` | Record tree requests on a six-commit history. Build only the required placebo trees. |
| `prefix-plan.oracle.property.test.ts` | `bug-search.prefix.judge-text` | `TestPrefixJudgeText` | Check the law, reduced history, expected and observed values shown to a judge. |
| `prefix-plan.oracle.property.test.ts` | `bug-search.prefix.verdicts` | `TestPrefixVerdicts` | Only a matching bug ID confirms the candidate. |
| `prefix-run.oracle.property.test.ts` | `bug-search.prefix.layout` | `TestPrefixLayout` | Compare the planned package layout. The separate runner check executes it. |
| `prefix-run.oracle.property.test.ts` | `bug-search.prefix.failures` | `TestPrefixFailures` | Translate Go test events and evidence into failures. Retain the reason for a missing token. |
| `prefix-run.oracle.property.test.ts` | `bug-search.prefix.couldnt-run` | `TestPrefixCouldntRun` | Distinguish an unusable run from a passing one. A failed subtest can surface its parent’s reason in Go. |
| `prefix-run.oracle.property.test.ts` | `bug-search.prefix.replay` | `TestPrefixReplay` | Require a replay to select and judge the right failure. |
| `prefix-run.oracle.property.test.ts` | `bug-search.prefix.records` | `TestPrefixRecords` | Feed a truncated final JSON event through the package runner. |
| `prefix-run.oracle.property.test.ts` | `bug-search.prefix.budget` | `TestPrefixBudget` | Check the actual exploration seed and multiplier, isolated replay environment, test pattern and token. |
| `prefix-run.oracle.property.test.ts` | `bug-search.prefix.cache` | `TestPrefixCache` | Vary one input at a time. Interrupted, unreported or damaged runs cannot be reused. |
| `prefix-run.oracle.property.test.ts` | `bug-search.prefix.framework` | `TestPrefixFramework` | Check the resolved module and packages imported by the root. A framework subpackage imported only by an oracle falls outside this identity. |
| `prefix-runner.oracle.property.test.ts` | `bug-search.prefix.runner` | `TestPrefixRunner` | Run the real Go toolchain in a workspace. The 60-second stall margin is untested. The missing-report case uses a substitute in the cache check. |
| `prefix-score.oracle.property.test.ts` | `bug-search.prefix.stable-flip` | `TestPrefixStableFlip` | Require a failure that persists on the snapshot and disappears on the fix. |
| `prefix-score.oracle.property.test.ts` | `bug-search.prefix.caught` | `TestPrefixCaught` | Check which confirmed flips count for a bug. |
| `prefix-score.oracle.property.test.ts` | `bug-search.prefix.spread` | `TestPrefixSpread` | Spread the five candidate slots across distinct laws. |
| `prefix-score.oracle.property.test.ts` | `bug-search.prefix.noise` | `TestPrefixNoise` | Track failures that fail to flip, including failures still present after the fix. |
| `prefix-score.oracle.property.test.ts` | `bug-search.prefix.quiet-report` | `TestPrefixQuietReport` | Keep private answer text out of quiet reports. Reject quiet mode on held-out repos. |
| `prefix-score.oracle.property.test.ts` | `bug-search.prefix.order` | `TestPrefixOrder` | Permute bugs, fixes, failures and replays without changing the score. |
| `prefix-score.oracle.property.test.ts` | `bug-search.prefix.no-throw` | `TestPrefixNoThrow` | Score and render even when every run failed to start. |
| `proc.oracle.property.test.ts` | `bug-search.proc.capture` | `TestProcCapture` | Compare captured bytes, newlines, exit status and process-group termination with a separate UTF-8 decoder. No stdin option in Go. |
| `proc.oracle.property.test.ts` | `bug-search.proc.long-limit` | `TestProcLongLimit` | Check short limits and a duration above 2³¹ milliseconds without waiting for the long deadline. |
| `proc.oracle.property.test.ts` | `bug-search.proc.idle` | `TestProcIdle` | Distinguish activity from ignored output and stop idle commands. |
| `proc.oracle.property.test.ts` | `bug-search.proc.bad-limit` | `TestProcBadLimit` | Check zero and negative wall and idle durations. A file created by the child reveals whether a rejected command ran. Go durations cannot represent NaN. |
| `proc.oracle.property.test.ts` | `bug-search.proc.after-end` | `TestProcAfterEnd` | A completed command must receive no late timeout signal. |
| `proc.oracle.property.test.ts` | `bug-search.proc.exit` | `TestProcExit` | Interrupt a real test process with SIGINT or SIGTERM and check child cleanup. Go has no normal-exit hook. |
| `repro.oracle.property.test.ts` | `bug-search.repro.outcome` | `TestReproOutcome` | Run Go repros and a Node substitute. Distinguish a reported bug from a build failure, crash or timeout. |
| `repro.oracle.property.test.ts` | `bug-search.repro.invocation` | `TestReproInvocation` | Check directory, arguments, loader and environment. Go also removes inherited oracle variables. |
| `verify.oracle.property.test.ts` | `bug-search.verify.verdict` | `TestVerifyVerdict` | Require failure on the snapshot and at least one failing parent followed by a passing fix. |
| `verify.oracle.property.test.ts` | `bug-search.verify.unusable` | `TestVerifyUnusable` | Missing repros, absent fixes, root commits and indented lookalikes must be distinguished. |
| `verify.oracle.property.test.ts` | `bug-search.verify.concurrency` | `TestVerifyConcurrency` | Bound simultaneous repros and retain key order. |
| `verify.oracle.property.test.ts` | `bug-search.verify.sealed` | `TestVerifySealed` | Reject scoring when the sealed snapshot has changed. |
| `verify.oracle.property.test.ts` | `bug-search.verify.wiring` | `TestVerifyWiring` | Run Node repros against actual local trees and compare verdict rows. |

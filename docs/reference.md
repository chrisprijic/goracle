# Go oracle reference

Read when writing a property, replaying a failure or adapting a test runner.

## What gets judged

A history is an input or sequence of operations. A trace is an ordered list of checkpoints and values. `Property[H,V].Run(t)` registers the named property and one Go subtest per case, stream and self-check. `RunOne(h)` checks one supplied history without running a campaign or calibrations. `Law` records the name, statement, authority and limits of the promise. `Owns` lists the [production declarations](ownership.md) it covers.

The driver and model receive separate copies of the history. Each `Observe` snapshots its value immediately. Use `ModelWithTrace` when the expected result depends on what the driver saw. The model gets a copy of the trace. Alternatively, `Resolve` creates a fresh `Plan` for each run. Its driver and model closures can refer to the same resolved inputs. Keep those inputs immutable.

The default `Exact` checks each checkpoint and value in order and detects missing or unexpected observations. A custom `Check` returns nil for a pass or a `Violation` with a checkpoint and difference. Omitting the law name selects `Law.Name`. `Differs` compares two data values. `ForwardCut` finds the next allowed observation in an ordered set of possible states. See [the data domain](data.md) for special floats, errors and interface values.

A driver error cuts the expected trace to the recorded length. A violation at a recorded checkpoint takes precedence and retains that error as its cause. Otherwise a driver error fails the test as a driver error. Model, check, generator and data errors have their own failure kinds. A `FailureReport` keeps the original witness, the reduced witness and reductions rejected for changing the failure. `AtCheckpoint` gives custom comparisons a stable name.

## Metamorphic relations

Use `Property.Relation` with `Driver` to check how a change to one history
should affect the result.
It replaces `Model`, `ModelWithTrace`, `Resolve` and `Check`. The runner
does not compare unrelated draws. Generate one replayable input containing
the choices for both histories. Build both before the first call, reset
state between runs, then record the original and transformed results in
order. For multiple checkpoints, make each result a trace.

The relation receives a copy of the input and both observations. Return
nil if the relation holds or a `Violation` at the differing checkpoint.
A completed driver must record exactly two observations. Any other count
is a check error. With an incomplete pair a driver failure stays a driver
failure. A completed pair can still expose a violation before a later
driver error. The expected trace passed to `Reached` is nil for relations.

The [query IDs example](../examples/queryids/queryids_oracle_test.go)
checks reversal on the runner in `next/`, where the driver records both
responses and the check compares them. A calibration corrupts one side. Its separate contract check distinguishes `[]` from `null`.
Two matching results alone cannot establish that either is correct.

## Histories and reach

Set `Property.Histories` to one source. Go checks that its history type matches the property. The [query IDs example](../examples/queryids/queryids_oracle_test.go) uses separate properties for enumeration and generation.

| Source | Inputs | What runs |
| --- | --- | --- |
| `EnumeratedHistories[H]` | `Enumerated: []H{...}` | Every input in order. The list covers the stated domain. |
| `GeneratedHistories[H]` | `Arbitrary: func(*goracle.Tape) H` and positive `Runs` | Named `Fixed` regressions once, then a campaign per seed in `FixedSeeds` and one fresh campaign. |
| [`DiscoveryHistories[H]`](#pbt-discovery) | `Fixed` regressions, a `pbt.Gen[H]` with positive `Runs`, or both | Only the fixed regressions count toward mutation evidence. |

Put `States` and `Measured` on the source. Keep `Label`, `Reached`, `Predict` and `ProbeHistories` on the property. `RunOne(h)` checks a single input without requiring a campaign.

### Migrating existing properties

- Without a generator, move the history values from `Cases` into `EnumeratedHistories.Enumerated`. Use `Property.Label` to preserve names used by calibrations or replay. The default is the displayed input. Enumerated inputs have no per-input `Enters` field. Use `States` for reach requirements across the list.
- For Tape campaigns, move `Generate` to `GeneratedHistories.Arbitrary`, `Seeds` to `FixedSeeds` and named cases to `Fixed` as `FixedHistory[H]` values. Each keeps its `Name`, `History` and optional `Enters`. Move `Runs`, `Constructed`, `Bases`, `DrawnBases`, `Probes`, `Shrink` and `Accepts` into the same source.
- For pbt discovery, replace the old `Histories[H]` struct with `DiscoveryHistories[H]`.
- Rename `Evaluate` to `RunOne`, `Construction` to `ConstructedHistory`, `ProbeCases` to `ProbeHistories` and `Calibration.Case` to `Calibration.History`.

### Reach and controls

- A `ConstructedHistory` transforms `Bases` generated histories per seed, five by default. Streams depend on the seed and construction name. `DrawnBases` adds draws from the fresh seed, with an optional per-construction override. The constructed histories must enter every state in `Enters`.
- `Recorder.Reach` counts a state once per history. The default also reads observations named `reach` with string values. Use `Reached` to derive entries from the history, trace and expected trace. `States` are required. An enumerated suite must enter each, and a generated suite needs a construction for each. `Measured` states can have zero entries. Undeclared states fail.
- `Probes` maps state names to production calls such as `goracle.Probe(ctx, "search#found", present)`. Pass `r.Context()` to production, and join every goroutine before returning. A call after the driver returns panics. A call outside an oracle context does nothing. `Predict` states independently whether each probe should enter. A disagreement fails the law `reach agreement`. Only an agreed entry earns reach.
- `Calibration.History` selects an enumerated input by label or a fixed or constructed history by name. If empty, the runner searches the supplied histories, constructions and up to 100 generated candidates. The clean history must pass. Change its trace with `Corrupt` or substitute a faulty `Driver`. The violation must match `Law` and any `Difference` substring or `Pattern`. For each probe the framework forces entry and non-entry on clean histories. `ProbeHistories` binds those controls to specific histories.
- The determinism checks repeat a sample of up to eight enumerated histories or each fixed and constructed history plus three generated histories. They compare the recorded trace, probe outcomes and reached states. Calibrations and determinism checks have their own route and add nothing to the campaign count.

## pbt discovery

[`DiscoveryHistories[H]`](../histories_example_test.go) accepts a native `pbt.Gen[H]` in `DiscoveryHistories.Arbitrary`. Set a positive `DiscoveryHistories.Runs` per seed. After the `Fixed` cases, `Run(t)` checks each `DiscoveryHistories.FixedSeeds` entry and then a fresh seed. To repeat the fresh campaign, set `GORACLE_SEED` to the logged seed. `GORACLE_RUNS_MULTIPLIER` scales the check count for every seed. Goracle overrides `-pbt.seed` and `-pbt.checks`.

pbt generates and shrinks histories. Goracle identifies a violation by its law and checkpoint. To keep a regression, copy the history from the `Fixed case` line into `DiscoveryHistories.Fixed` as a named `FixedHistory`. That line preserves the value before generator cleanup, even if cleanup changes the slice in pbt's report. You can also supply `DiscoveryHistories.Fixed` alone. `RunOne(h)` checks one history from any source.

For `DiscoveryHistories`, Goracle requires fixed histories for replay, mutation evidence, reach counts and calibrations. Even a fixed pbt seed earns no mutation credit. pbt manages its own saved failures. Use `GeneratedHistories` with a `Tape` for shrink path replay, custom reduction and Go fuzzing.

## Logical time

`ScheduleFrom` orders callbacks by the choices in a history. `Step` picks a pending queue modulo the queue count and releases that queue's oldest task. An empty queue name defaults to the first word of the label. After the choices run out, the oldest pending task wins. `Drain(limit)` bounds the number of releases. `Released()` returns a copy of the release order.

Use `r.Clock()` in drivers or inject a `NewClock` into production. Each history starts at the Unix epoch. `AfterFunc` and `Every` schedule callbacks. `Advance` moves forward by a duration and `Drain` runs until idle. Equal deadlines fire in insertion order. Exceeding `MaxTimers` (default 1,000) fails the bounded clock law even if the driver discards the error. `WithinTurns` checks a completion channel before and after each Go scheduler yield. A yield cannot guarantee that another goroutine ran.

## Replay and fuzzing

Run tests with `-count=1` to avoid Go's test result cache. `Configure` sets an environment prefix, optional registry and retired variables. Call it before any oracle reads its settings. `Config.Parse` validates an environment without installing it. `ReadRunConfig` returns a copy of the active settings.

| Default variable | Meaning |
| --- | --- |
| `GORACLE_SEED` | Integer seed for the fresh campaign. A seed alone runs every test. |
| `GORACLE_RUNS_MULTIPLIER` | Positive multiplier on generated draws. |
| `GORACLE_PROPERTY`, `GORACLE_PATH` | Property and zero-based draw or case index. Requires a seed. Successive colon-separated numbers replay accepted shrink steps. |
| `GORACLE_UNIT` | Generated path replays take a random unit such as `random seed: exhaust`, or a declared fixed unit with a matching seed. Omit for enumerated histories. |
| `GORACLE_CALIBRATION` | Select a named calibration during a path replay. |
| `GORACLE_REPLAY_WITNESS` | Append matched execution records as JSON lines. |
| `GORACLE_MANIFEST` | Append declarations as JSON lines without starting any drivers. |

A Tape failure triggers up to 512 shrink attempts. The runner deletes or lowers bytes, keeping the same failure fingerprint. Supply `Shrink` to give smaller histories directly and `Accepts` to declare a domain. Shrinking stops accepting changes at half the unit's `Timeout` (default two minutes). The runner checks elapsed time between draws and after callbacks. Use the Go test timeout to interrupt a blocked callback.

Run a printed `Rerun:`, `Replay:` or `Saved:` line from the directory the failing run started in. Each runs `goracle replay -run PATTERN FILE`, which runs `go test -json` on the file's package. A Replay line sets the seed, path, property and unit. A Saved line sets `GORACLE_REPLAY` to a token that holds the failing history. Either passes only when the replayed unit appended a witness for that property, seed and path in that file, and no matching witness failed. A Rerun line sets no replay variable. It passes only when at least one test of that file at the pattern's depth ran, and every one passed. Parents and skipped tests never count. A missing test, a moved `Run` call or a stale path reports `never ran` and exits 1.

`Property.Fuzz(f)` requires a Tape generator and uses the same evaluator. Go handles the fuzz corpus, minimization and replay. The tape reads zeros past the supplied bytes. Bound generator loops explicitly. A draw can consume at most 65,536 bytes. `Intn` uses modulo reduction, so draws can be biased.

## Custom runners

`RunCampaign` wraps one Go test. Register its actual route and seed on the supplied `Campaign`, then call `Record` once for each completed history. Return a `*Failure` of kind `LawViolation` for a behavioral failure. Use `RunConfig.Parameters`, `FixedSeed`, `Parameters.Route`, `WithFixedHistories`, `Skips` and `SkipsCalibration` to share the selection rules. The last registration wins. Assigning a different seed loses fixed status.

## Gap reports

See [goracle gaps](gaps.md) for source selection, authored mutations, work limits, caching, daemon operation and exit codes.

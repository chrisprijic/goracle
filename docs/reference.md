# Go oracle reference

Read when writing a property, replaying a failure or adapting a test runner. `go doc github.com/chrisprijic/goracle` documents every field.

## What gets judged

A history is an input or sequence of operations. `Resolve` turns it into a plan, and is the identity when both have the same type. The `Driver` runs the plan through production and records each public fact with `observe(checkpoint, value)`. The `Model` gives the expected answer from the plan and the inputs the driver recorded. `Check` compares the trace with the answer and returns nil or a `*Violation`. `Exact[P]` is the complete check for a model that returns a `Trace`. `Differs` compares two data values, `Observed` reads the values at one checkpoint, and `ForwardCut` finds the next allowed state in an ordered set. See [the data domain](data.md) for special floats, errors and interface values.

`Run(t, p...)` registers properties, with one subtest per unit. `Config.Run` does the same under a project's prefix, registry and retired variables. `RunOne(t, h)` judges one history from an external generator, without campaigns, calibrations or evidence. `Law` holds the statement, authority and limits of the promise. `Owns` lists the [production declarations](ownership.md) the oracle answers for.

Each `observe` copies its value, and a data history reaches the driver as a copy. A driver error decides only when no recorded checkpoint already violates the law. Failures are typed: `*ViolationError` for a broken law, and `*ModelError`, `*DataError`, `*PanicError` or `*ReachError` for the rest.

## Relations between runs

To check how a change to one history changes the result, generate one history that holds both inputs. The driver builds both before the first call, runs each against fresh state, and records each outcome at its own checkpoint. The model returns `struct{}` and the check compares the two recorded values.

The [query IDs example](../examples/queryids/queryids_oracle_test.go) checks reversal this way, and a calibration corrupts one side. Its separate contract check tells `[]` from `null`, since two matching results alone cannot show that either is correct.

## Histories and reach

Set `Histories` to one source.

| Source | Inputs | What runs |
| --- | --- | --- |
| `Enumerated[H]` | `Cases: []H{...}` | Every case in order. The list covers the stated domain. |
| `Generated[H]` | a `gen.Arbitrary[H]` and `Runs` | A campaign per seed in `FixedSeeds` and one at a fresh seed, each running the constructed histories and `Runs` draws, then the `Fixed` regressions once. |

- A `ConstructedHistory` builds a history from each of `Bases` drawn bases, five by default, plus `DrawnBases` more from the fresh seed. Each built history must enter every state in its `Enters`.
- `States` are required. An enumerated suite must enter each, and a generated suite needs a construction for each. `Measured` states are only counted. Reach reads checkpoint `reach` by default, and `Reached` derives it from the plan, trace and answer instead.
- A `State` with a `Probe` is bound to a production call such as `probe.Report(ctx, "search#found", present)`. Pass the driver's context to production, and join every goroutine before the driver returns. `Predict` says from the plan whether each probe should enter. A disagreement fails the law `reach agreement`. Two calibration units force each probe both ways, on the histories in `State.Histories` when set.
- A `Calibration` pairs a fault, built by `Corrupt` or `Mutant`, with the `Law` the check must report. `History` selects its premise with `Fixed`, `Constructed`, `At` or `Labeled`, and without one the unit searches candidates. `Difference` is a regular expression, and `Contains` matches text literally.
- The determinism units run a sample of histories twice and compare the recordings and the probes each run reached and entered. No model, check, `Predict` or `Reached` runs.

## Controlled time

`UseClock(ctx, opts, f)` runs `f` on a controlled clock inside a driver. `f` runs in a `testing/synctest` bubble, so `time.Now`, `time.Sleep`, timers and tickers that `f` and its goroutines use are virtual, and production keeps calling package `time`. Virtual time moves only when every goroutine in the bubble is durably blocked. `ClockOptions.MaxTime` is the virtual time one scope may pass, one hour by default, and work at exactly `MaxTime` is in budget. At the budget a watchdog marks the trace and cancels `f`'s context. The history is then judged on the trace up to the mark. A violation at a checkpoint recorded there decides, and otherwise the history fails law `bounded clock` at checkpoint `clock`, with the reach of that shorter trace. When something was recorded after the mark, or the driver returned an error, a model that panics on the shorter trace fails with a `*ModelError`, and a check that panics leaves the clock to decide. A driver error never decides and becomes the violation's `Cause`.

`UseClock` returns a `*ClockError` only when its own scope overran. Its `Later` holds what `f` returned after the overrun, unless that was only the scope's own cancellation. A driver that returns the `*ClockError` unchanged has returned `Later`. One scope runs per history at a time, and the history keeps its first overrun. `f` must join its goroutines. A panic in `f` returns a `*PanicError`, and a bubble whose goroutines all block with no timer left returns a `*ClockDeadlockError`. `t.Fatal` or a `require` helper called in `f` ends the driver as if the driver had called it. A plain test calls `ClockTest(t, opts, f)`, which returns its overrun for the test to report.

A goroutine is durably blocked while it sleeps or waits on a timer, a `sync.Cond`, a `sync.WaitGroup` whose `Add` ran in the bubble, or a channel made in the bubble. A wait on a channel made outside the bubble, a mutex or I/O is not durable, and virtual time stands still until it ends. So make every channel, timer and deadline that the clock should drive inside `f`, and derive contexts from the one `f` receives. Only goroutines in the bubble may call `Settled`, or `WaitOne` and `WaitIdle` on a scheduler made from `f`'s context. The Go runtime ends the test binary when a goroutine outside the bubble calls one of them. Any goroutine may call `Schedule`, `observe` and `probe.Report`.

```go
return goracle.UseClock(ctx, goracle.ClockOptions{}, func(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute) // a virtual deadline
	defer cancel()
	done := make(chan error) // made inside, so waiting on it is durable
	go func() { done <- cache.Refresh(ctx) }()
	observe("refreshed", <-done == nil)
	return nil
})
```

`Settled(ctx, done)` waits until everything in the bubble that needs no time has run, then reports whether `done` is closed. `ScheduleFrom(ctx, choices)` holds callbacks and releases them in an order the history stores. Each release takes the next choice modulo the number of queues pending at that moment, counted in the order their tasks were scheduled, and runs that queue's oldest task. An empty queue name is the label's first word, and an empty label is `task N`. After the choices run out, the oldest pending task goes first. Inside a scope each release waits for the bubble to settle, so the work it woke has run when `WaitOne` returns. `Released()` returns the release order. To hold a result that is already computed, schedule its delivery.

## Replay

Run tests with `-count=1` to avoid Go's test result cache. `Config.Read` validates the environment and returns a snapshot, and `Config.Parse` does the same for a given map.

| Default variable | Meaning |
| --- | --- |
| `GORACLE_SEED` | Integer seed for the fresh campaign. A seed alone runs every test. |
| `GORACLE_RUNS_MULTIPLIER` | Positive multiplier on generated draws. |
| `GORACLE_PROPERTY`, `GORACLE_PATH` | Property and zero-based draw index for a generated or constructed unit. Supply the seed and random unit. Colon-separated suffixes select shrink steps. For enumerated cases use the printed Rerun or Saved command. |
| `GORACLE_UNIT` | The random unit a generated path replays, such as `random seed: generated`. |
| `GORACLE_REPLAY` | A saved token that holds one failing history. |
| `GORACLE_REPLAY_WITNESS` | Append matched execution records as JSON lines. |
| `GORACLE_MANIFEST` | Append declarations as JSON lines without starting any drivers. |

A failing generated history shrinks through its arbitrary's tree, keeping the first failure's kind. Shrinking stops at half the unit's `Timeout`, two minutes by default. Use the Go test timeout to interrupt a blocked callback.

Run a printed `Rerun:`, `Replay:` or `Saved:` line from the directory the failing run started in. Each runs `goracle replay -run PATTERN FILE`, which runs `go test -json` on the file's package. A Replay line sets the seed, path, property and unit. A Saved line sets `GORACLE_REPLAY` to a token that holds the failing history. Either passes only when the replayed unit appended a witness for that property, seed and path in that file, and no matching witness failed. A Rerun line sets no replay variable. It passes only when at least one test of that file at the pattern's depth ran, and every one passed. Parents and skipped tests never count, and a test that started but never finished, as when `go test -timeout` ends it, failed. A missing test, a moved `Run` call or a stale path reports `never ran` and exits 1.

## Custom runners

A `Custom` declaration hands its campaigns to a runner of its own, such as a loop that draws and shrinks histories its own way. Each `CustomUnit` runs as one subtest, and its `Run` receives a `*Campaign`. `Campaign.Run(history, describe, body)` runs one history's body and keeps the campaign's first failure while the runner shrinks it. A later failure with the same fingerprint becomes the reduced failure, and `Campaign.Run` returns a `*FailureReport` for it. A failure with another fingerprint is kept as a non-reproducing reduction, and `Campaign.Run` returns nil, so the shrinker moves on. `AtCheckpoint(law, checkpoint, compare)` marks a comparison, and its failures share the fingerprint of law and checkpoint whatever their text. Keep production outside `compare`, so a production panic stays an unmarked failure.

When a unit's `Run` returns, a kept failure fails the unit even when `Run` returned nil. Its final report prints after `Run`'s error, then the law, when the failure was marked, and a Rerun line for the declaration's subtest. A unit with a `Fault` is a calibration witness. It runs in ordinary runs, and during a path replay of its ID only when `<prefix>_CALIBRATION` names its fault.

`Campaign.Parameters(base)` returns the plan for the ID: `base` histories times `GORACLE_RUNS_MULTIPLIER`, at the seed `GORACLE_SEED` chose or at a fresh one, and it prints the seed. During a path replay of the ID the plan holds the path and one history, and the runner decides what the path means. `RandomParameters(runs, replay)` builds a plan from a selection the runner holds, and `WithFixedHistories(p, examples)` adds a history per example, so examples never displace a random history. `RegisterRoute(p.Route())` names the route of the histories that follow. After a path replay judges its history, `RecordReplay(p, completed, failed)` writes the witness the guard counts. A fault unit writes none, and its route stays the calibration route. The [legacy quota example](../examples/quota/legacy_test.go) draws and shrinks its own histories. Declare a `Custom` outside an oracle file, since lint lets an oracle file register only properties.

Production code that a foreign test runner drives imports only [`route`](../route/route.go). The runner hands it `c.RegisterRoute` as a `route.Register` to report the route of each run, and `Parameters.DeclareFixedSeed` marks a seed as fixed.

## Fuzzing

`p.Fuzz(f)` makes a property a native Go fuzz target, as [FuzzSpend](../examples/quota/quota_test.go) does with `func FuzzSpend(f *testing.F) { spending.Fuzz(f) }`. `go test -fuzz=FuzzSpend` searches for a failing input, and plain `go test` judges each entry of the corpus under `testdata/fuzz`. For a generated source the input's bytes feed the arbitrary's draws, eight bytes to a random value, and a fixed stream continues after them, so an entry always draws the same history and fails the same way. For an enumerated source the bytes pick a case. A failure prints the history, which belongs in `Generated.Fixed` once understood.

Go's minimizer keeps any smaller input that still fails, whatever the failure (`minimizeInput` in Go's `internal/fuzz/worker.go`), so a minimized input can fail another way than the input found. Pass `-fuzzminimizetime=0` to keep the input as found. Fuzz writes no evidence and earns no mutation credit. It skips itself while the goracle command collects or checks gaps, and during a saved replay or a path replay under the default prefix or the prefix the goracle command set. Under a project prefix, skip when `run.SkipsReplay(p.ID)` reports true before calling `Fuzz`.

## Gap reports

See [goracle gaps](gaps.md) for source selection, authored mutations, work limits, caching, daemon operation and exit codes.

## Deliberate differences from upstream

`TestUpstream` compares the runner with a recording of upstream's own scenarios, described in [the recording's README](../testdata/upstream/README.md). The runner differs from upstream on purpose in these places.

- `Observe` never panics for bad data. The first value that is not data fails the history after the driver returns, even when the driver recovered. Later calls record nothing. Upstream throws into the driver instead.
- Default reach takes a value of string kind at checkpoint `reach` as the state's name. Any other value names the state by its data encoding, so no `String` or `Error` method runs. Upstream calls `String(value)`.
- An observation is a deep copy, except that error values inside it are shared, so `errors.Is` still matches sentinels.
- `Exact` marks an owed observation that was never recorded. That violation never outranks a driver error, even when an earlier observation has the owed checkpoint. Upstream compares checkpoint names only.
- Determinism compares two recordings by data equality, so map order never counts. When the two sides print alike, as `1` and `1.0` do, or differ only past the 2,000 bytes shown, the failure says so.
- Determinism records where a controlled clock cut a recording as a value of its own type at checkpoint `clock`, so a driver's own observation there never equals it. Upstream records the cut as a plain number, so a run that observes the same number at `clock` hides another run's cut.
- `RunOne` runs under the property's `Timeout`, as a campaign unit does.
- `Run` rejects a `Generated` source whose `Runs` is 0, and says to set it, or to use `Enumerated` to run only named histories. Upstream's `runs` is a required field, so TypeScript rejects a source without it, but Go cannot tell 0 from a field left out. `RunOne` does not read `Runs`.
- Upstream fails a test at its timeout. Go cannot stop a goroutine, so a unit waits for its driver to return and then fails, and its failure names the history whose driver ran at the deadline. A driver still running at the deadline gets one notice on standard error at once, and `go test -timeout` ends one that never returns. A driver that returns as soon as its context is cancelled may get no notice, since nothing waits for it.
- A unit whose Timeout passes while it shrinks still fails as a timeout, and its text holds the failure the shrink had found, with that failure's command lines. The notice at the deadline holds the same report and names the running history as a shrink attempt. An attempt that ends past the deadline is discarded, whatever it returned. Upstream's timeout message holds no counterexample.
- A unit with a Timeout keeps a timer pending, and the Go runtime reports no deadlock while one is pending. So `goracle gaps` sees a deadlocked mutant under the no progress law only in a property with `Timeout: NoTimeout`. Otherwise the unit times out.
- `Run` checks every declaration and reports the first problem of each, then registers nothing if any failed. Upstream throws at the first problem of the first failing call.
- An ID or unit name may hold any character. Its subtest name escapes `%`, `/` and `#`, and an empty name runs as `%empty`. Go rejects a blank ID, which a replay could never select, and two names that Go's subtest rewriting makes equal. A property or unit whose subtest name another subtest of the same test took first fails with that reason, since its printed commands would select the other subtest.
- A printed command, a witness and a token name a test file relative to the nearest directory above it that holds `.git`, as upstream's do, or else the nearest that holds `go.mod`. Go runs a test binary in its package directory, so a name relative to that alone could name a file of another package. `goracle replay` looks a relative name up from that same root first, then from the working directory.
- A Rerun line selects exactly one unit: each element of the test's name is anchored and quoted, and characters a shell reads are hex escapes. Upstream turns those characters into `.`, which can match a sibling.
- A campaign draws history `i` from its own generator, seeded with the campaign seed and `i`, so it draws other numbers than fast-check does. A Replay line replays Go's own stream.
- A history that misses a state it must enter names the states it did enter, for a constructed history as for a fixed one.
- A shrink keeps the first failure's kind, and a history that enters an undeclared state fails with a kind of its own. Upstream checks undeclared states outside its kind filter, so there a smaller history that enters one replaces a law failure (recorded scenario STRAY).
- A failed campaign unit also prints the first three smaller histories that failed another way, in the order the shrink tried them, and how many more there were. Upstream drops them. When the shrink tree panics, the last failure the shrink reached still decides, and the panic prints after it.
- A failed case, fixed history or campaign unit also prints a Saved line. It sets `GORACLE_REPLAY` to a token that holds the failing history as data and names the unit by test, file, property and name, so a replay judges that one history once and skips every other unit. A token names no prefix, so under a prefix other than `GORACLE` the line passes it to `goracle replay` with `--env-prefix`. A history whose data encoding does not decode back to the same bytes, such as one that holds a func, prints `no saved token` and the reason instead. So does a token that does not read back exactly as written, such as one that owes a state whose name is not valid UTF-8, and a token longer than 120 KiB, which a command line on Linux cannot carry. Upstream has no tokens.
- A calibration's `Difference` is a Go regular expression, and `Contains` builds one that matches text literally. A failure names a literal pattern as text the difference must contain, as upstream names a string.
- A calibration's corruption returns a trace whose every value must be data, or the unit fails. An unbound calibration checks this only for the candidate it judges, so a corruption of a candidate its search skips may return anything. Upstream judges whatever the corruption returns.
- A bound calibration whose clean run breaks the law prints that violation in full. Upstream names only its law.
- A calibration without a history searches candidates, as upstream's does, and its corruption receives a copy of the clean trace, as a bound one's does. Upstream's search hands the corruption the recorded trace itself. When a candidate fails to build, resolve, record or judge, the failure names the calibration and the candidate. Upstream throws the bare error.
- A collect-only run, with `GORACLE_MANIFEST` set, appends one line per declaration as upstream's does, and adds the test's name and `Owns`. It names the file as a printed command does, where upstream writes the path Vitest gives. With `GORACLE_TARGET_FILE` set, a `Run` called from another test file registers nothing, whether or not the run collects, so the goracle command can run one file of a package. Each unit that runs then carries the test attribute `GORACLE_TARGET_FILE`, which `go test -json` reports, so `goracle replay` can tell the file's units from other tests of the same name. Upstream has no such variable.
- With `GORACLE_EVIDENCE_DIR` set, each unit writes the evidence records the goracle command reads. A unit names itself by its test file, test name and unit name, and numbers itself by the order it started in its process. When it starts it replaces `active.json` with a record that names it, so a process that dies inside the unit still names it, and when it ends it adds its final record. When it first accepts a broken law of its own property it adds a verdict record at once, before any shrink, so a later cut, hang or exit cannot erase the failure. It adds none after a cut, as upstream adds no early verdict after a spin row (oracle-gaps/check.mjs lines 170 to 190), and only the first, where upstream records each one (oracle-gaps/capture-setup.mjs lines 1004 to 1018), because the first is enough to count the kill and the final record holds the shrunk one. A custom unit adds one for each route it keeps a marked failure on, since it can change route as it runs. `startup.json` holds the sites reached outside every unit, such as by a package's initializers, and the command counts them as reached by every unit of the package. Upstream appends the same facts as rows of a capture file (oracle-gaps/capture-setup.mjs lines 1196 to 1215 and 1428). Each unit of a property has one route. A custom unit's active record names the route it registered last, and its final record names the route its marked failure was found on, or else the route it registered last. A determinism, reach or calibration unit, and a custom fault unit, runs on the calibration route. A fixed seed unit stays on the fixed seed route for its drawn bases, as upstream's does. A random unit runs on the fixed seed route when `GORACLE_SEED` chose its seed and `GORACLE_DRAWN_SEED` is not `true`. A path replay runs on the fixed history route, and so does a token replay, except that the token of a case replays on the case route. The digest covers every observation of the unit, calibration and determinism recordings included, as upstream's does. A unit records the kind `violation`, with the law, checkpoint, history and difference, only when the failure it accepted is a broken law of its own property, as upstream reports a verdict only from a case, a fixed history or a campaign. A failure that holds a `*ClockDeadlockError`, also behind the driver's own error, records the kind `violation` with the law `no progress`. A driver error that wraps another property's violation, a calibration, determinism or reach failure, and any other failure that is no timeout or cut at `GORACLE_WORK_LIMIT` records the kind `crash`. A cut after the unit's deadline records its timeout. A goroutine that outlives its unit may count work in any later one, so it turns off the work bound and the bounded work kill for every later unit of the process. A campaign failure's record also holds what its Replay line selects, which bug-search replays. The record holds no Saved token.
- A path or token replay with `GORACLE_REPLAY_WITNESS` set appends one witness line once its unit has judged the history in time, with the test and unit beside upstream's fields. A replay that judged nothing, such as one whose path has no such shrink child, writes none. The seed and path are `null` when a token has none, where upstream leaves out a missing path. A failed write prints to standard error, where upstream drops it.
- A custom unit fails with the failure its campaign kept even when its `Run` returns nil. Upstream's `assert` reports only an error that escapes the campaign (oracle-failure-fidelity.ts lines 117 to 135).
- `Campaign.Run` returns a report that does not change after it returns. Upstream's report message is computed when read, so an earlier report's text gains the reductions rejected after it. The final report holds them all in both. When the unit's error has the final report's own text it prints once, where upstream prints both.
- An unmarked failure's fingerprint is its Go type and its message, with the stack of a recovered panic left out, so one panic reached by two paths reproduces. Upstream's holds JavaScript's `typeof`, the error's name and its message.
- A custom unit stands aside under a saved replay token, which names a unit of a property. A unit with a `Fault` records its evidence on the calibration route, so its failure is never a kill. A failed custom unit prints a Rerun line that selects its declaration's subtest. Upstream prints fast-check's own seed and path.
- The clock's budget is virtual time, `ClockOptions.MaxTime`, where upstream counts 1,000 timer firings. The Go runtime measures elapsed virtual time, not firings. So a long legal sleep can pass the budget, and a loop of zero-delay timers never lets the watchdog run. A law about how many timers fire needs a counter in the driver.
- `Settled` stands for `withinTurns`. Go has no queue of turns, so it reports whether the bubble has gone quiet, not whether a promise settled within a number of turns, and it works only inside a scope.
- The bubble keeps the driver's context values but not its cancellation, because a cancellation from outside a bubble cannot close a channel inside it. At its Timeout the unit still waits for the driver to return.
- After an overrun only the scope's own cancellation is taken out of what `f` returned. A real error joined with it stays as `ClockError.Later` and becomes the cause of the history's failure. Upstream has a single rejection.
- `ClockTest` returns its overrun to the test. Upstream's `release` outside a history throws and also reports a verdict to the gap harness.
- The scheduler holds callbacks, not promises. Two goroutines that schedule in the same quiet moment are not ordered. `WaitOne` reports whether it released a task. An empty label or queue means the default, where upstream keeps an empty string it was given, and the choices are copied.
- A probe control's clean histories are set in `State.Histories`, beside the `Probe` they force. Upstream keys them by state name in an option of their own. A repeated state takes them from its last declaration with a `Probe`, and a declaration with `Histories` but no `Probe` fails registration.

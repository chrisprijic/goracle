# Testing an oracle against production changes

Read when running mutation checks or investigating a result.

```sh
go build -o /tmp/goracle ./cmd/goracle
/tmp/goracle gaps --package ./examples/quota --source quota.go --fail-on-gaps
```

Pass `--out DIR`, or read the path on the final `goracle gaps: done` line. Without `--out`, each check makes a new directory under the package's [state directory](reuse.md#state-directory) in the OS temporary directory. The directory may exist. A run claims it with `run.pid`, which holds its process id, and removes the file when it ends. A `run.pid` that is there refuses the run, whether its process runs or not, and nothing is taken over. The directory holds `summary.md`, `results.json`, `results.jsonl`, `stream.log` and `test-output.log`. `results.jsonl` gets one line per mutant as its result finishes, so a stopped check keeps the results it reached. A check empties it when mutants start. A complete report covers the selected source files, operators and tests. It cannot prove correctness.

## Separate implementation findings from mutation results

Read **Unchanged code** first. The `findings` array in `results.json` lists
behavioral violations from the plain run. Each property record identifies
its `Comparison` (`contract` or `history-relation`), the law, checkpoint,
and supplied authority and limits. Hand-written campaigns use `custom`.
The baseline prints a `baseline fail` line for the file of each such record,
with its law, counterexample and replay command. Several units
may witness the same discrepancy. Inspect the replay, including the
driver and expected result, before attributing a defect to production.
Self-check failures, unstable runs and setup errors require separate
attention under **Baseline**. A provisional report can have zero findings.

**Mutation testing** describes injected changes only. For example, if
unchanged code returns the required `[]` and a mutation returns `null`,
a kill shows protection against that regression. A surviving change calls
for checking the contract and the test. If the unchanged API itself returns
`null`, reproduce that discrepancy without the mutation. Confirm the
intended behavior with the developer when adopting or revising the law.

## Scope

`--package` names one Go package directory. `--source` accepts comma-separated active production Go files relative to that directory. Without it, and without `sources` in `--config`, the check judges every file an `Owns` entry names, in name order, and refuses a package where no test declares an entry. Use `--config file.json` for shared settings. Paths in this file resolve from the package.

The baseline runs the tests that declare `Owns` in the test files of the owners of what the run judges, as upstream's `plan.mjs` `firstPassOwners` chooses them: with `--only` or `--gaps-of` the owners of the selected mutants, and otherwise the owners of the judged files' code, which is every test that declares an entry when no `--source` names the files. A test that owns none of that code does not run, so its failure makes no report provisional. The ordinary tests run only with `--ordinary`.

```json
{"sources":["quota.go"],"envPrefix":"GORACLE","inputs":["fixtures"]}
```

Declare an owner on a property with `Owns: []string{"quota.go#Quota.Spend"}`. An entry lists the code the property is obliged to judge: a unit's own text, closures included, or a whole file. A unit entry also owns the unit's static dependency tree within the package, so a kill there counts, and a mutant there that no entry lists and no owner kills is `uncovered`, a warning and not a gap. A whole-file entry covers just that file. A call of `probe.Report` gets no mutants, under any import name, since it only reports the path production took. A function of your own named `Probe` or `Report` gets them as any other does. A check refuses an entry that names nothing, an `Owns` value the analysis cannot read, and a run in which no test owns a declaration of a `--source` file, before it selects any mutant. A test that changes its entries before it registers them is refused after the baseline when a changed entry names nothing. See [ownership](ownership.md) and [instrumentation](instrument.md).

- `--only ID,ID` selects mutations by report ID. A stable key containing `#` is taken as one argument. Repeat the flag to add more. A name that is no mutant of this run prints a `note` and is not judged.
- `--gaps-of DIR` adds the gaps of a completed report for this package to the `--only` names, by stable key, and prints a `note` with their count. A run that names its mutants this way, or with `--only`, runs only the oracle tests of their owners' files in the baseline, and the ordinary tests only with `--ordinary`. When no test owns them, no test runs, and they are uncovered. Either is a partial run.
- `--diff-base REV` keeps the selected mutants on lines added or changed since a Git commit, every mutant of a file Git does not track, and every authored mutant that does not apply. A `note` in the stream and in `summary.md` says how many of the selected mutants it keeps.
- `--sample N` keeps N operator mutants of each source, the first N of a shuffle with a fixed seed, so a survey samples the same mutants every run. It keeps every authored mutant. `--seed N` declares the campaign seed fixed and does not change the sample. Without that flag the checker supplies a consistent draw across copies and treats the random route as random.
- `--no-mutants` runs the oracles once, in the plain run and one instrumented run, and judges no mutant. It prints `note --no-mutants: the oracles run once, and no mutant tests their coverage`, `summary.md` repeats it, and `results.json` records `noMutants`. `--only`, `--gaps-of`, `--sample`, `--diff-base` and `--mutants` select nothing with it, and the baseline is the one a run without them runs. The findings and the baseline lines are those of any run, so with `--fail-on-gaps` a failing oracle still exits 1. `--gaps-of` refuses the report of such a check.
- `--ordinary` runs the ordinary Go tests once against each surviving or unreached fault, listed or uncovered, and never against an uncovered timeout or crash. The tests that fail appear alongside the gap. They earn no oracle credit.
- `--contexts N` limits concurrent checks. Go runs each mutated copy in its own test process. The Go runner accepts both upstream pool names. Both use process isolation. On Unix each test process runs in a process group of its own, and the group is killed when the run ends, so no process a test started outlives it. On Windows a cancelled run kills its process tree with `taskkill`, and a process that a test leaves running after it ends keeps running.
- `--test-timeout N` is the per-test limit in milliseconds, 65000 by default. The clock starts when the first test starts and restarts each time a test starts or ends. It reads only the lines the test binary marks under `-test.v=test2json`, so a test's own output cannot extend it. A mutant run past it is a `timeout` gap, never a kill. A baseline test past it refuses the check, because the process ends and the tests after it never run.
- `--hang-limit N` is the base of each mutant run's backstop in milliseconds, 60000 by default. The backstop adds 300 times the time of the slower instrumented baseline pass. Until a run's first test starts, the hang limit also bounds the launch, and it bounds the listing of the ordinary tests, so a package initializer that never returns still ends. A freshly linked test binary can take most of a second to start, more than a short per-test limit. The baseline has no backstop. A run past it is a `timeout` gap with detail `backstop`, as a run past the per-test limit is.
- The tests of an operator mutant's runs have 10 seconds in all. Each run's clock starts when its first test starts and stops when the run ends. An authored mutant's run has 10 seconds, or five times the slower instrumented baseline pass when that is longer. A run past its limit is a `timeout` gap with detail `out of time`, unless a law had already rejected the change. A mutant with no time left before its next run is such a gap too, and that run does not start. No flag sets these limits. The runs that confirm a kill, and the ordinary tests of `--ordinary`, do not have them. For each time limit, `summary.md` names the test that was running, or the first test of the run that did not start, and prints the `goracle replay` command that times it with no mutant. An operator mutant out of time records `cut` in `results.json`: `of` counts the tests that reached it and that its runs would run, and `ran` those that ran to their end. `summary.md` adds `after <ran> of <of> reaching tests` to the line that names the test.
- `--first-limit` and `--mutant-limit` are retired.

## Authored faults

Put one object or an array of objects in each JSON file under `--mutants DIR`. Each ID must be unique. The checker replaces exactly one match of the literal text in a temporary build overlay. The edit belongs to the function, variable or constant where `find` and `replace` first differ, and the tests that own it judge it. Use the report ID `authored:accept-zero` to select this change alone. The patched file is instrumented like the others with no site active, so the copy counts work and a spin past the work limit fails `bounded work`. A survivor is `not-judged` when an observation changed and `not-observed` otherwise.

```json
{
  "id":"accept-zero",
  "source":"quota.go",
  "find":"amount <= 0",
  "replace":"amount < 0",
  "intent":"Allow a zero request",
  "author":"reviewer"
}
```

## How a result is decided

The checker compares original tests with two runs of the instrumented package. When the plain run and the instrumented runs disagree on a test, each runs up to three more times. A test that varies within either side is nondeterministic, and the report names it. One that failed in the plain run, which comes first, is failing instead, even when every later run passed. A difference that stays the same on every run comes from instrumentation, and the checker refuses it. A failing or unstable test cannot decide a mutation. A test that fails outside its units, as with a `t.Error` beside `goracle.Run`, fails its units with it. A failed subtest that holds no unit, such as a setup step under `t.Run`, fails on its own: the report names it, and the units beside it still judge. The report is provisional while a failing test exists. `excluded` in `results.json` gives the reason for each test that cannot judge. Only `nondeterministic` is a fixed word. Any other reason counts as a failure, and its wording may change. A nondeterministic test is named there and on the `progress unmutated` line's count, and neither makes the report provisional nor keeps results from the store. An operator mutant runs only the tests that reached it, in chunks, as [the order of a mutant's runs](#the-order-of-a-mutants-runs) says. It runs whole when a chunk's kill does not stand. A mutant's whole run runs the top-level tests of its owners' test files that declare `Owns` or registered a unit. Each such selection first runs once with no mutant active, and when a test it keeps then has other observations, another result, other work, or another reach or infection of a site than in the baseline, as when a test left out set state that it reads, the mutant's whole run runs every test the baseline ran instead. State that the code or a test reads only once the mutant changed something shows in no run without it. When a test of another file sets such state, the selection can kill a mutant that the whole package would miss, or miss one that it would kill. Keep the tests of one file independent of those of another. The same holds for an ordinary test in an oracle file, which no mutant's run includes, since a panic or an endless loop in it would end the process before the owners judge. `goracle lint` reports such a test. A mutant whose site a package initializer reached, and an authored mutant, run whole, and every test of the baseline runs. Every owner that judges and runs judges the mutant by its failures, whether or not it reached the mutant, since it can read what a reaching test saved. Only the owners that reached the mutant are compared for changed observations, work and infection. A mutant that only failing owners reached is `blocked` unless another owner kills it. So is one that no owner reached, when every test of one of its owner files fails. An uncovered mutant that they hold stays `uncovered`, and names them under `failedBy`. A mutant that only nondeterministic owners reached is `indeterminate`. The runner records the active route when a test runs. A test name cannot turn a random seed into a fixed one. A property's failure on another route than its baseline comes from another unit of the same name, and counts as an unregistered kill. A custom unit registers routes as it runs, so its failure counts on the route it was found on.

Work is the number of function entries, loop passes and site evaluations in instrumented code during a unit. A unit counts its work when it judges, both baseline runs agree on it, and neither read a clock. Each unit of a mutant's run stops at 100 times the most work any unit of the package did in the baseline, and at least 100000. The mutant's units also share a budget: 10 times the most work of a unit of each test file where an owner reached the mutant, and at least 100000. Each counted unit's work is charged in the order the units ran, unless the mutant's run read a clock in it. The unit whose charge passes the budget fails bounded work, and neither its own records nor any later unit's count. A unit stopped by its own limit fails bounded work only when it counts its work and read no clock in the mutant's run. Any other such stop is a gap, and the mutant is `indeterminate` unless a law kills it, or `blocked` by the stopped test alone when that test fails with no mutant active. A test past its own `Timeout` makes the mutant a `timeout` unless a law kills it, even when the test is nondeterministic or failing.

| Outcome or class | What to do |
| --- | --- |
| `killed` | A behavioral law rejected the fault on a case, fixed seed or fixed history. One run decides, since the two baseline runs already set aside unstable tests. Read the law and test name. |
| `survived` | No failure decides the mutant. Its `class` says why. Follow the row of that class. |
| `uncovered` | No property lists this code, and no property that reaches it through its static call tree kills the mutant. This is uncovered design, not an enforcement gap. Decide whether to design its guarantees now; never narrow an `Owns` list to remove a gap. The report counts it as a warning. |
| `unreached`, `branch-never-taken` | Add a history reaching the site or missing outcome. |
| `not-infected` | Try values where the expressions differ. Inspect the recorded operands. A string past 40 characters shows its first 37 and a digest of the whole, such as `"abc..."#1a2b3c4d`. |
| `not-observed` | The fault changed a value, or an authored edit changed the code, and no observation changed. Record a public consequence. |
| `not-distinguished` | The operator changes a value only on some inputs, and no site measures which: `loop-false`, `value-zero`, `field-drop`, `delete-call`, `return-zero`, and a `&&` or `\|\|` swap. Check whether a public consequence can be observed. |
| `not-judged` | An observation changed without a violation. Strengthen the check or explain why the difference is allowed. |
| `extra-work` | Operations rose with the same observation. Review the suggested `Work.Ratio`. |
| `outside-annotation`, `dead-code` | Review the type or reachability evidence before adding cases. No input can show a `dead-code` mutant: a `&&` or `\|\|` of one name with itself, or a forced outcome of an `if` with no initializer whose branches return the same thing, or a site of such an `if`'s condition when the condition only compares names and constants. |
| `random-only-kill` | Save the witness as a fixed history. |
| `agreement-only-kill` | Only probe agreement failed. Look for an observable behavior. |
| `unregistered-kill`, `framework-error` | Register a route, or separate the behavioral judgment from the self-check. |
| `blocked`, `indeterminate` | Repair the baseline or investigate an unstable verdict. |
| `does-not-apply`, `setup-error` | Check the authored replacement, build or missing record. |
| `crashed`, `timeout` | Check driver errors, panics on any goroutine, tests that failed outside their units, such as on a late probe call, and stalled work. A wall timeout cannot prove a violation. |

`results.json` holds `run`, with an `id` that the same inputs and the same goracle executable give again and the `inputs` it read, and `options`, the parsed options under upstream's names such as `pkg`, `seed` and `only`. `drawnSeed` is true when no `--seed` set the seed, and the inputs then say `seed 1 (drawn)`. `diffBase` holds the `rev` that `--diff-base` named and the `commit` it named when the check ran. A run that differs in either has another `id`. Each result records `original` and `replacement`, its `outcome`, and a finer `class` for survivors. An uncovered result keeps its class, records what its reaching owners judged as `detectedOutcome`, absent when no owner reaches its code, and names the failing owners that held it as `failedBy`, where a listed one is `blocked`. `summary.md` prints them as `Reached outcome (not a kill)` and `Reached by failing laws (not kills)`. `owners` lists the owning tests by name, where upstream's `oracleFiles` lists owner files. `findings` and `omitted` are Go's own: the law violations of the unchanged code, and test files that did not compile. A `Work.Ratio` of at least one limits measured work to that multiple of a stable baseline. The check compares integer hundredths. The bounded work and no progress laws cover count cuts, a Go runtime deadlock and a controlled clock that deadlocks. A count cut or a panic on a goroutine other than the test's own ends the test process. The check then names the test that was running. The cut fails bounded work, and the panic is `crashed`. So is a mutant with which a test fails outside its units, unless it failed in any run of the baseline. A law the test broke before it hung, was cut or ended the process still kills the mutant. When the unchanged code ends the process, the check refuses the baseline. Work judgments require a repeatable route. Code that depends on wall time can make counts unreliable. A goroutine that outlives its unit, such as the idle connection of an HTTP client that a whole test shares, may run in any later unit. So work limits are off for the later units of that test process, and the check neither reuses nor stores results. The summary names the first such unit.

On Linux, a test binary that imports `net` can link cgo. A blocked test may then time out before Go reports a deadlock. Outside a controlled clock, only a runtime deadlock report counts toward the no progress law. For a pure Go package, run `CGO_ENABLED=0 goracle gaps` to check for deadlocks.

### The order of a mutant's runs

An operator mutant whose site no package initializer reached runs only the owner tests that reached it, in chunks. Each chunk is one test process, which selects its tests by name. The chunks run in order until one kills the mutant, one runs out of time, or a test that fails with no mutant active is cut or deadlocks, which blocks the mutant. A chunk that crashes does not stop them. The records of all the chunks decide the mutant together, as those of one run would. A calibration runs in no chunk, since it judges the oracle and not the code. A determinism unit does run. A mutant that only calibrations reached gets no run and is `indeterminate`, unless the baseline shows that it changes nothing, as the last paragraph says.

Named histories run first: cases, fixed histories and named seeds. Then come generated histories, the units named `fixed seed N: generated` and `random seed: generated`, and then determinism units. For `if-true` and `if-false`, a test that changed a value at the site in either instrumented baseline pass, and is not nondeterministic, runs before the other tests of its kind, in chunks of their own. Forcing a condition changes nothing where it already took that outcome, so a test that saw it change is the likeliest to kill. Within each group the tests run by their time in the first instrumented pass, rounded down to a step: 0 under 100 ms, and otherwise the largest of 100 ms, 200 ms, 400 ms and so on that the time reaches. Equal steps keep the order that pass ran them in. A chunk closes once its steps add up to 1 second or to the steps of all chunks before it, whichever is more, so the number of processes grows with the logarithm of the suite's time. Inside one process Go runs a chunk's tests in file order.

A chunk's kill stands only when that chunk, run once with no mutant active, ends normally and fails no test that passed in the baseline, in its units or outside them. A nondeterministic test that fails there counts too, since it passed. When that run read a file or variable that the store key does not cover, the result is not stored. Otherwise the mutant runs whole, and that run alone decides it. One such run serves every mutant with the same chunk. A mutant whose chunk would need a `-test.run` pattern over 30000 bytes runs whole from the start.

Tests that share state can hide a gap or lose a kill. A chunk leaves out every test that did not reach the mutant, so a kill by a test that only reads what a reaching test saved is lost. It also leaves out the tests of other chunks, so a test can fail in its chunk because a test that set its state did not run. The run with no mutant active catches that failure. Keep tests independent of each other.

An operator mutant gets no run when the baseline shows that its run would change nothing: no test changed a value at its site in either instrumented pass, no nondeterministic test reached it, and its site measures what the operator changes, which rules out the `not-distinguished` operators. The first instrumented pass then decides it, as `unreached`, `branch-never-taken`, `not-infected` or, for an arithmetic swap such as `n + 0`, `not-observed`. `evidence.unchanged` in `results.json` counts these mutants, apart from `computed` and `reused`. They are never stored, and `--audit-reuse` does not judge them again.

## Repeating a check

`--no-store` runs fresh. `--audit-reuse F` judges a fraction F of the mutants that stored runs judged again from fresh runs, and `--audit-reuse 1` judges all of them. The hash of a mutant's store key picks it, so one key is audited in every run or in none, where upstream draws at random. The report gives the fresh results. `evidence.differed` lists each audited mutant whose stored class or outcome differs, as `{id, stored, computed}`, and a `note` line says what the audit found. `--daemon` starts or reuses the package daemon. Stop it with `--stop-daemon --package DIR`. The worktrees and clones of a repository share stored results, and so do sessions. See [reuse](reuse.md) for the cache key, what is shared, and the daemon's lifetime. Add file inputs that live outside the package to `inputs`. Use `--no-store` when inputs cannot be enumerated. A test process that ends early leaves no log of the files it read. The check stores nothing for that mutant and judges it fresh each time. It still stores the other mutants. An authored mutant whose edit imports a package that the package does not import is never stored either, since the fingerprint does not cover that package's files. The key holds the most work of each test file, a nondeterministic test's too, since it sets each unit's work limit and each mutant's budget. It holds the tests of each of the mutant's chunks, since the baseline's times decide them.

## The stream

Every line a check prints starts with `goracle gaps: ` and its kind, so `grep '^goracle gaps: '` finds them on either stream. The stream goes to stderr and to `stream.log` as the check runs. The summary of a completed check goes to stdout. The `note log` line and the `done` line go to both.

| Kind | Line |
| --- | --- |
| `config` | The `--config` file, or `none`. |
| `baseline` | `pass <file>: <n> tests`, or `fail <file>: <k> of <n> tests failed` with indented `failing:`, `law:`, `counterexample:` and `replay:` lines, which on Windows are a `replay (PowerShell):` line and a `replay (cmd):` line, as upstream prints them. Then `all <n> oracle files pass`, or `<k> of <n> oracle files failed (provisional)`. A test file that did not compile is `fail <file>: did not load`. |
| `blocked` | A test that fails with no mutant active, so it judges nothing. |
| `progress` | The two instrumented baseline passes with their times, one with `--no-mutants`, and the count of nondeterministic tests, then `judged <n> of <m> mutants` every 25 mutants, and `mutant phase: <n> mutants in <s>s` once every mutant is judged. |
| `gap` | `<kind> L<line> <id> <original> → <replacement>`, or the intent of an authored mutant, with `(cause: <detail>)` after a timeout. Pass the id to `--only` to check it again. |
| `busy` | `<id> in test <name> for <s>s` every 30 seconds of a test run, with the mutant's id, or `unmutated` for a run with none, and the test that started last. |
| `note` | Anything else worth reading: the log paths, selections, reuse, `uncovered <function>: <n> mutants`, the results path. |
| `summary` | `<run id>: <n> mutants, <k> killed, <g> gaps, <u> uncovered (warnings). <inputs>.` |
| `legend` | What each gap kind present means and what to do. |
| `function` | The function whose gaps follow, with its owning tests. |
| `error`, `done` | The ending. |

The summary repeats the baseline lines, then prints the `summary` line, a `legend` line for each gap kind, each function's gaps under a `function` line, and the notes, and ends with `done`.

## Running in the background

```sh
goracle gaps start --package ./examples/quota --source quota.go
goracle gaps watch --log <log>
goracle gaps stop --log <log>
```

- `start` takes any option of a check but `--stop-daemon`, runs the check apart from the terminal, and prints `goracle gaps: started pid=<n> log=<log>`. The log holds the check's stderr. It is in a new folder of the OS temporary directory, so two runs never share one.
- `watch` waits until the log holds lines to act on, and prints each as `<line number>: <line>`. Those are a `baseline fail` line, the baseline's failing verdict, `blocked`, `gap` and `done`. It never returns for `progress` or `busy`. The next `watch` goes on after the last line returned, and `--from-line N` starts at line N instead.
- `stop` ends the run and the tests it runs, and prints `goracle gaps: stopped pid=<n>` once it has ended, or when it had ended before. A process that a `go` or `git` command of the run left behind ends too. On Linux and macOS the run's last line is `done stopped (SIGTERM)`. Windows has no such signal, so the run is killed. It writes no `done` line, and leaves its `run.pid` and temporary files.

`--pid N` makes `watch` and `stop` refuse a log of another run.

| Exit | `watch` | `stop` |
| --- | --- | --- |
| 0 | It printed lines. | The run has ended. |
| 1 | The run ended, and no line is left: `watch exited without done` when the run was killed, `watch found nothing after done` otherwise. | The run still runs after 10 seconds. |
| 2 | The options are refused, or the log is no background run's. | The same. |

Three files beside the log belong to the run. `<log>.pid` holds its process ID, and `<log>.cursor` the line where the next `watch` starts. The run locks `<log>.lock` until its process ends, however it ends. `stop` signals the process only while the lock is held, so it does not reach another program that got the same process ID after the run ended. On macOS and the BSDs that leaves the moment between the check of the lock and the signal. Linux and Windows have no such moment. Platforms without file locks, such as Solaris and Plan 9, refuse `start`.

`go run` deletes the binary of a new build when `start` ends. The run goes on without it, but may then be unable to start a daemon. With `--daemon` it prints a note and runs the check cold. Start such a run from a built binary.

## Endings and exit codes

The last line of every check is `goracle gaps: done <status>`.

| Exit | Last line | Meaning |
| --- | --- | --- |
| 0 | `done completed, <n> gaps, report <path>` | The check ran to its end, whatever its gaps. |
| 1 | `done completed, ...` | Only with `--fail-on-gaps`: the check found a gap or is provisional. |
| 2 | `done refused, report <path>` | A problem the author can fix. A `refused: <cause>` line and a `fix: <step>` line come first, on stderr. |
| 3 | `done error, log <path>` | A bug in goracle gaps. An `error` line on stderr names it, and `error.log` keeps the details. |
| 130, 143 | `done stopped (SIGINT)`, `done stopped (SIGTERM)` | A signal stopped the check after every process it started ended. A child of a `go` or `git` command that holds the command's output open delays the stop by at most 2 seconds, and is left running. A signal after the check began its ending changes nothing, so a check prints one `done` line. |

A refusal or an error writes `results.json` and `summary.md` into the run's directory when it has one, with `status` `refused` or `internal-error`. A refusal of the arguments claims the `--out` they name to write there. A refusal for a `run.pid` that is there writes nothing into its directory, nor does one for arguments that name no `--out`. A run that claims its directory removes the `error.log` of an earlier run. `go run` maps every nonzero status to 1, so use a built binary when the code matters.

## Deliberate differences

Where goracle gaps does what upstream `oracle-gaps` does differently, this list says how and why.

- A mutant ID is `file.go:line:column`, with `:operator` when two edits start at one position, where upstream numbers each file's mutants as `x.ts:M3`. Go has no single site order that survives an edit, and a position reads as a place in the file. Keys, which `--gaps-of` uses, have upstream's form.
- `--config` names a JSON file of goracle settings (`sources`, `envPrefix`, `inputs`), where upstream's names a Vitest config. `go test` has no config file to pass.
- Go runs each package's tests in one process, with `-test.parallel=1`. So `owners` in a result lists the owning tests by name, where upstream's `oracleFiles` lists files. The backstop adds 300 times one baseline pass of the package, where upstream's adds 300 times one test file's time. A unit's work limit is 100 times the most work of any unit of the package, where upstream's is per test file (check.mjs line 2833). A baseline test past the per-test limit refuses the check, since it ends the process and the tests after it never run. The store fingerprints the whole package, since one test binary holds every file. A site that runs outside every unit, such as in a package initializer, counts as reached by every unit of the package, where upstream's file background counts for the tests of one file (capture-setup.mjs lines 647 to 650).
- The baseline runs the tests that declare `Owns` in the owners' test files, where upstream runs each owner file whole (plan.mjs `firstPassFiles`). Go selects tests by name, and a test that declares no `Owns` judges nothing, so an ordinary test in an oracle file runs only with `--ordinary`. `--no-mutants` keeps the plain run, which reports the findings, and one instrumented run, which the baseline lines read, where upstream makes one run.
- The chunks order the tests of all the owners' files together, so a named history of a later file runs before a generated one of an earlier file. Upstream finishes the chunks of one file before the next file's. Go builds every test file of a package into one binary, and a chunk is one process of it. Tests with equal steps keep the order of the first instrumented pass, as upstream's keep their order in the file.
- After a kill that does not stand, the whole run holds every oracle test of the owners' files, where upstream's starts each file at its first test that reached the mutant. A test before that one can set state that a later test reads.
- `of` in `cut` leaves out the calibrations that reached the mutant, which no chunk runs, where upstream's counts them.
- The ordinary tests of `--ordinary` have no 10 seconds of their own, where upstream's do. The other limits still end them.
- A chunk runs to its end after a kill, where upstream's skips its remaining tests. The check reads a chunk's verdicts once its process ends.
- A kill that the work budget decides in a chunk must stand in the chunk's run with no mutant active, like any other kill, where upstream's stands as it is. One rule for every kill is simpler.
- An authored mutant's run has 10 seconds, or five times the slower instrumented baseline pass when that is longer, where upstream's has none and ends only at its other limits. A mutant that hangs then ends in seconds, and the longer limit leaves a slow suite its whole run.
- A mutant whose chunk needs a `-test.run` pattern over 30000 bytes runs whole, where upstream's always runs in chunks. Windows limits a command line to 32767 characters.
- A mutant that no owner judges, since every owner fails or is nondeterministic, gets no run. It is `blocked` by the failing owners that reached it, or else `indeterminate`. Upstream runs it, so a test that times out there makes it a `timeout`. Upstream also calls such an authored mutant `not-observed` when an owner's file has a passing test, though no test judged it.
- A `timeout` or `indeterminate` result names the tests that ran past a limit, and every result keeps the changed observations, operands and first infection its run showed. Upstream leaves the tests out, and keeps each of the others only for the class it explains. A test that broke a law and was then cut appears once under `by`, with its laws in the order it broke them. Upstream names it once per law, the cut first.
- With `--diff-base` and `--only`, the baseline runs the owners of the named mutants on changed lines, where upstream runs the owners of every named mutant (check.mjs lines 3024 to 3046). A mutant off the changed lines is not judged, so its owners would decide nothing.
- Go has no `undefined`. `value-undefined` and `return-undefined` are `value-zero` and `return-zero`. `optional-chain` has no Go form. `arithmetic-swap` covers every `+` and `-` on a numeric type, and on a type parameter such as `T ~int` whose every type is numeric, where upstream needs a numeric literal operand (schemata.mjs line 19), since JavaScript's `+` also joins strings. Go's types say which operands are numbers. A type parameter that also allows a string, such as `T ~int | ~string`, gets no swap, since `-` does not apply to it.
- `findings` and `omitted` in `results.json` are Go's own: the law violations of the unchanged code, and test files that did not compile.
- State directories are named `goracle-gaps-<12 hex>`, where upstream's are `oracle-gaps-<12 hex>`, since one folder can hold a package of each. The store's folder has upstream's name.
- A stored result depends on the environment variables that the tests can read, or on all of them when the tests' code can copy the environment or start programs. Upstream watches each read as it happens, which Go cannot do for every read. See [reuse](reuse.md#environment-variables).
- `--audit-reuse F` picks the audited mutants by the hash of their store keys, where upstream draws at random. The same mutants are audited in every run, so an audit that finds a difference finds it again.
- A client whose daemon sends nothing for 60 seconds kills it before it runs the check cold, where upstream leaves it. See [reuse](reuse.md).
- `goracle replay FILE` with no `-run` runs every test of the package and fails when a test of another file fails, where upstream runs the file alone (oracle-replay/index.mjs lines 318 to 362). Go builds every test file of a package into one binary, and a unit that a `Run` call in this file starts can belong to a test declared in another. Every replay line the check prints carries `-run`.
- `goracle replay` also runs a Saved line, which sets `GORACLE_REPLAY` to a token, and judges it by its witness as it judges a Replay line. `go test -json` names no test file, so a rerun counts a test at the pattern's depth when the file declares its top-level test, or when the test is a declaration or a unit of a `Run` call in the file, which the runner marks with the test attribute `GORACLE_TARGET_FILE`. Upstream reads Vitest's report for the file (oracle-replay/index.mjs lines 318 to 363).
- The baseline's `replay:` line for a campaign failure sets the seed, path, property and unit under the check's prefix, so it replays the failing history. For any other failure it sets the check's seed under the one prefix the test's `Config` reads outside the check, its `EnvPrefix` or else `GORACLE`, which the evidence record keeps. A rerun then draws what the check drew, and sets no variable that the `Config` lists in `RetiredVariables`. Upstream's line sets none.
- `stop` and `watch` know whether a run still runs by a lock that it holds, where upstream looks for a process with its ID, which another program can get later. So `stop` needs `--log`, where upstream's also takes `--pid` alone. `watch` always notices that the run ended, where upstream's needs `--pid` for that. A `watch` after `done` says that nothing is left, where upstream's says that the run ended without `done`. With `--daemon` the lines arrive as the daemon writes them, where upstream's arrive together at the end. `stop` waits 10 seconds, upstream's 3.
- A go command that cannot start, or a build directory that cannot be written, refuses the check with its cause, where upstream's would end in an internal error. Either way the line names the cause.
- A panic ends the check with Go's exit 2 and its stack, also in the daemon, which then closes. Upstream ends an uncaught error as an internal error with exit 3.
- A run's `id` hashes the goracle executable but not the goracle module that the package's tests build with, where upstream's also hashes the framework files it reads. A run with the same executable and another version of the module keeps its `id`.
- `evidence` counts mutants, where upstream's counts units. With `--audit-reuse` it always holds `audited` and `differed`, as upstream's does. Authored mutants share the one queue, so their gaps and the `judged` counts stream with the others, where upstream streams authored gaps after the operator mutants.
- The baseline lines and `baseline` in `results.json` cover the tests that declare `Owns`, by the files their records name. A test that declares none is known to the check by name only, since `go test` events name no file, so a failing ordinary test gets no line, and a test that declares `Owns` but fails before it writes a record, such as one that cannot read its fixture, is listed under the file that declares it, with the first line it printed and no `replay:` line. One that writes no record and does not fail is listed under its test name. `--ordinary` names the ordinary tests that failed under a survivor, not those that timed out or crashed. Upstream lists every test file, marks an ordinary one `(ordinary)`, and counts passed, failed and skipped tests per file.
- `summary.md` leads with the unchanged code's findings, then the mutation counts, the baseline and each mutant, under its own headings. The run id, the inputs and each gap's owners are in the stream's `summary` and `function` lines and in `results.json`. Upstream's report holds them in its Markdown too.
- `results.json` has no `mutantSeconds`, the time of the mutant phase that upstream's holds. The `progress mutant phase` line prints it, and the `progress unmutated` line prints the time of each instrumented baseline pass.
- The `note test output in <path>` line comes before the baseline, so a reader can follow the tests' output as the check runs. Upstream prints it at the end, when the file holds output.
- On Windows a process that a test leaves running after its test process exits keeps running, since Windows no longer links it to the test process. Upstream has no supervisor on Windows either (index.mjs lines 899 to 901). On Unix the check kills the test process's group.
- A mutant that makes a late probe call is `crashed`, with the test that failed. Upstream reports `setup-error`, since an unhandled rejection names no test.
- On some Windows machines with Intel processors, a nil pointer read that the code or goracle recovers from ends the test process with `fatal error: exception dispatched below goroutine stack bottom`. This is an open Go bug, [golang/go#81238](https://github.com/golang/go/issues/81238), and plain `go test` has it too. A mutant whose driver makes such a read is `crashed` there too, but a later test that would have killed it does not run.

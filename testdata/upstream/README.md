# Upstream recording of the comparison scenarios

Read when: writing or checking the Go half of a scenario, changing a scenario, or moving the pinned upstream commit.

Each scenario here is an `oracleProperty` that runs on upstream TanStack Oracles. `record.ts` runs all of them under Vitest and writes what upstream decided to `recorded.json`. [`upstream_test.go`](../../upstream_test.go) ports scenarios to Go and compares each Go result with that record field by field.

## Versions

| Part                      | Version                                              |
| ------------------------- | ---------------------------------------------------- |
| upstream TanStack Oracles | `ef99779`                                            |
| fast-check                | 4.10.2 (the lockfile's, recorded in `recorded.json`) |
| Vitest                    | 4.1.12 (recorded in `recorded.json`)                 |
| pnpm                      | 11.1.0 (upstream's `packageManager`)                 |
| Node                      | 26.7.0, which runs `.ts` files without a build step  |

## Files

| Path | In the repository |
| --- | --- |
| `scenarios/*.test.ts` | yes, one file per scenario, and `fidelity.test.ts` for custom campaigns |
| `scenarios/catalog.ts` | yes, the scenario list: id, file, what it shows, history source, chance fields |
| `scenarios/common.ts` | yes, the law, owned files and check shared by scenarios |
| `setup.ts` | yes, the Vitest setup that captures what upstream reports besides its error |
| `record.ts` | yes, the runner |
| `record.sh` | yes, the command that installs upstream, runs `record.ts` and compares |
| `recorded.json` | yes, the recording |
| `vitest.config.ts`, `tsconfig.json`, `.prettierrc.json` | yes |

## Record

From the module root:

```sh
testdata/upstream/record.sh ef99779 [CHECKOUT]
```

It takes upstream at the commit from `CHECKOUT`, a clone of upstream, or clones https://github.com/TanStack/oracles when none is given. In a temporary folder it extracts the commit with `git archive`, installs it with `npx -y pnpm@11.1.0 install --frozen-lockfile --ignore-scripts`, type-checks the scenarios with upstream's `tsc`, and runs `record.ts`. Then it compares the recording with `recorded.json`. It prints `no difference from recorded.json at ef99779` and exits 0, or prints the difference as a unified diff, replaces `recorded.json` with the new recording and exits 1. It removes the temporary folder, so it adds no file to the checkout. With a local clone and a warm pnpm store it takes about 10 seconds for 2,185 tests.

Run `go test -count=1 -run TestUpstream .` after a recording changes. To move the pinned commit, run the command with the new commit, then update the versions above. A second run that reports no difference shows that the recording is deterministic.

`record.ts` clears every `ORACLE_*` variable before it runs, so a shell that sets `ORACLE_SEED` or `ORACLE_RUNS_MULTIPLIER` records the same file.

## Run seed

Upstream draws the run seed from `Math.random` when `ORACLE_SEED` is unset (`packages/oracles/src/oracle-config.ts:167`). Random units and drawn bases use it. `record.ts` pins it to `20261214`, recorded as `runSeed`, so the file is the same on every run. A Go port draws its own run seed, so every field that a random unit derives from it is marked as chance (see below).

## Format

```text
{ upstream: { commit, fastCheck, vitest }, runSeed, scenarios: [Scenario], fidelity: [Fidelity] }
Scenario = { id, shows, source, units: [Unit], share?, replays? }
Fidelity = { steps, outcomes, reports, final }
```

`source` holds the history domain, `runs` and fixed `seeds` where they apply, and a `note` where the source differs from the Go scenario. `units` lists every test upstream registered, in upstream's order, except the campaigns that `share` counts. The file holds one unit per line, so a diff names the units that changed. A field that does not apply is absent.

| Unit field          | Meaning                                                                                                                                          | Where it comes from                                                   |
| ------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------- |
| `property`, `unit`  | property id and upstream's test name                                                                                                             | Vitest task (structured)                                              |
| `result`            | `pass`, `fail` or `skip`                                                                                                                         | Vitest task state (structured)                                        |
| `kind`              | which failure decided the unit, from the table below                                                                                             | error class name (structured), else the message text (parsed)         |
| `law`, `checkpoint` | the verdict of a `law` failure                                                                                                                   | upstream's `__oracleVerdict` hook (structured), last call in the test |
| `history`           | the counterexample of a failed campaign unit, after shrinking, as JSON                                                                           | fast-check `RunDetails.counterexample[0]` (structured)                |
| `shrinks`           | shrink steps fast-check accepted                                                                                                                 | `RunDetails.numShrinks` (structured)                                  |
| `seed`, `path`      | `ORACLE_SEED` and `ORACLE_PATH` of the printed Replay line                                                                                       | Replay line (parsed)                                                  |
| `drawnBase`         | the base index the "Drawn base" note names                                                                                                       | message (parsed)                                                      |
| `cause`             | first line of the decisive error's `cause`                                                                                                       | Vitest's serialized error (structured)                                |
| `reach`             | the reach counts a campaign unit printed                                                                                                         | reach line JSON on stdout (parsed line, structured JSON)              |
| `message`           | up to 3 leading lines of the decisive error, before History, Authority, Known limits, Rerun, Replay or Hint, with this directory replaced by `.` | error message (parsed)                                                |
| `chance`            | the fields of this unit that depend on the random stream or the shrinker                                                                         | `record.ts` and `catalog.ts`                                          |

The decisive error is the error's `cause` for a campaign unit, where upstream wraps the failure, and the error itself otherwise. Upstream raises the verdict hook for every law violation, shrink candidates included, so `law` and `checkpoint` are recorded only when `kind` is `law`.

### Kinds

Upstream's shrink keeps the first failure's kind (`oracle-property.ts:2594`): `model`, `data`, `setup`, `constructed-reach` or `law:<law>`. The recording splits `setup` by message where upstream's text names the cause.

| `kind`              | Upstream source                                                       | Read from |
| ------------------- | --------------------------------------------------------------------- | --------- |
| `law`               | `OracleViolation` (`oracle-property.ts:559`)                          | class     |
| `model`             | `OracleModelError`, a model that threw on a cut trace (`:1774`)       | class     |
| `data`              | `OracleDataError` (`:1289`)                                           | class     |
| `timeout`           | Vitest, `Test timed out in <n>ms`                                     | text      |
| `determinism`       | `:1583`                                                               | text      |
| `undeclared`        | `assertDeclared` (`:1004`)                                            | text      |
| `constructed-reach` | `:2624`                                                               | text      |
| `fixed-reach`       | `:2859`                                                               | text      |
| `enumerated-reach`  | `:1083`                                                               | text      |
| `calibration`       | `:2098`, `:2240`                                                      | text      |
| `setup`             | any other error, such as a driver, resolve or whole-trace model error | default   |

### Chance

A field listed in `chance` holds what fast-check's random stream or shrink order produced. A Go port with its own generator cannot be held to it exactly. It can be held to the property the scenario states in `shows`.

- Every campaign unit: `path`, `shrinks`, `reach`.
- Every random unit: `seed`, the pinned run seed.
- Every `determinism: generated <n>` unit: `message`, since it quotes the sampled history.
- Per scenario, in `catalog.ts`: for example `result` of C0's campaigns, `history` of A's random unit, `law` of LAWS's generated units.

A field not listed in `chance` is expected to match. Nothing in the file depends on time: no scenario reaches the shrink budget of half the test timeout (`oracle-property.ts:2735`), and the timeout message carries the configured limit, not a measured one.

### Shares

C0 and C have `share`: how many of 1,000 fixed-seed campaigns (seeds 1 to 1,000, 100 runs each) found the bug. fast-check biases draw `runId` with probability `1 / (2 + floor(log10(runId + 1)))`. A biased draw from `0..1000000` falls in `[0, 19]` two times in three and in `[999981, 1000000]` otherwise (`fast-check/lib/fast-check.js:1122`, `:2932`, `:3017`). That predicts 68.8% for C0 and 44.1% for C. Upstream measured 67.1% and 45.9%, each within 1.2 standard errors of the prediction.

A Go port with the same bias, measured over its own 1,000 campaigns, should differ from the recorded share by less than 7 points. The difference of two such shares has a standard error of about 2.2 points, and 7 points is more than three of them.

### Replays

`dr` has `replays`. `record.ts` runs the first failing campaign unit's Replay line as printed, then the same line with the unit's own fixed seed in place of the run seed. Each replay records the units that ran.

### Fidelity

`fidelity` holds what upstream's `createOracleFailureFidelity` did with each sequence of calls that `scenarios/fidelity.test.ts` runs. A step `""` passes, a law's name fails a comparison that `atOracleCheckpoint` marks with that law at checkpoint `x`, `!text` throws an unmarked error, and `a+!b` throws an `AggregateError` of the parts in order, here a failure under law `a`, then the unmarked error `b`. History `i` is the step's number from 1. `outcomes` says per call whether it passed, threw a report or returned after a failure, `reports` holds the message of each report when it was thrown, and `final` the report that `assert` builds when the campaign throws at its end. The catalog lists no scenario for it.

`TestUpstreamFidelity` runs the same steps through a `Campaign` and compares all three. Both sides read an unmarked failure's fingerprint as one placeholder, since upstream's holds JavaScript's `typeof` and the error's name and Go's the error's type.

## The Go side

[`../ports`](../ports) holds the Go half of each ported scenario, one test per scenario named `Test_<id>`, registered with `Run`. `TestUpstream` runs that package in a child `go test -json` with `GORACLE_SEED` pinned to the recorded run seed, so random units draw the same histories on every run. It compares `result`, `kind`, `law`, `checkpoint` and `history` of each unit with the recording, in upstream's order, and skips the fields a unit lists in `chance`. A unit that did not run has result `none`. A scenario that `go test -timeout` ends runs in a child of its own. Every other `Test_` function runs in the first child, so a port whose scenario is not in the recording fails the test.

In `B`, `B2` and `REJ` a driver error competes with another failure, and the kind alone cannot tell which won. For their units the test also takes the error's text from the recorded `message` or `cause`, such as `REAL DRIVER ERROR: db closed`, and requires the Go failure to show the same text. For each recorded replay, the test runs the Go unit's printed Replay line with the recorded seed in another child and compares the units that ran.

The kind comes from the unit's failure text, as the recording reads upstream's: the first decisive error before `Original failure:`, any rejected reduction and the command lines. A `violated at checkpoint` line is `law`, with its law and checkpoint, and the texts of the table above give the other kinds. `Counterexample:` gives `history`.

`accepted` in the test holds each difference the Go runner keeps on purpose, with its reason. A listed difference that no longer occurs fails the test, so the list never outlives its reason.

## Scenarios

`P` is `packages/oracles/src/oracle-property.ts` at `ef99779`; `fc` is `fast-check/lib/fast-check.js` 4.10.2. "Same" in the Go column means every field not marked as chance.

| ID    | Upstream result                                                                                                                                                                                                                                                                                                 | Why, in upstream                                                                                                                                                     | Go expectation                                                                                                                                |
| ----- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------- |
| C0    | Fixed seeds 1 to 4, 6, 7 and 9 fail at `0`, law `l`, 0 shrinks; seeds 5, 8, 10 and the random unit pass. 671 of 1,000 campaigns find it.                                                                                                                                                                        | fc:1122, fc:2932, fc:3017 (bias toward the minimum)                                                                                                                  | Share within 7 points of 67.1%. Per-seed results are chance.                                                                                  |
| C     | Fixed seeds 3 and 6 fail at `1000000`; the rest pass. 459 of 1,000 campaigns find it.                                                                                                                                                                                                                           | Same bias, one third toward the maximum                                                                                                                              | Share within 7 points of 45.9%.                                                                                                               |
| M     | Every campaign unit fails at `300`, law `l`, checkpoint `a`.                                                                                                                                                                                                                                                    | fc:2982 (`shrinkInteger`)                                                                                                                                            | Same: `300`, law and checkpoint.                                                                                                              |
| A     | Random unit fails with the driver error, kind `setup`, at `[0,0,0,0,10]` after 13 shrinks. All three `determinism: generated` units fail with the driver error.                                                                                                                                                 | A driver error is kind `setup` (P:2607). Determinism samples three histories at `fixedSeeds[0] ?? 0` (P:2667, P:2880), and every sample holds a value of 10 or more. | Kind `setup`; five elements, one `10`, the rest `0`; its position is chance. Generated determinism units fail.                                |
| K     | Every campaign unit fails under law `l` at checkpoint `step 0`, history `[100]` (seeds 1 to 4) or `[100,0]` (seeds 5, 6 and random).                                                                                                                                                                            | The shrink keeps the first law (P:2627); the check names the first step that differs.                                                                                | Law `l`, checkpoint `step 0`, first element `100`, one or two elements.                                                                       |
| B     | Case `1` and its determinism unit fail with `REAL DRIVER ERROR: db closed`, kind `setup`.                                                                                                                                                                                                                       | A check that throws on a cut trace rethrows the driver error (P:1786).                                                                                               | Same.                                                                                                                                         |
| B2    | Case `1` fails with kind `model`: "the model threw on a trace that a driver error cut short after 1 observations", quoting the driver error, with the `TypeError` as cause. Its determinism unit fails with the driver error.                                                                                   | P:1767 to P:1780. Determinism runs the driver twice and no model (P:1570).                                                                                           | Same.                                                                                                                                         |
| D     | Case `0` and its determinism unit fail with `Test timed out in 1000ms.`                                                                                                                                                                                                                                         | The property's `timeout` becomes the Vitest test timeout (P:946, P:951).                                                                                             | Differs, forced: Go cannot abandon a running goroutine, so the unit cannot end at 1 second. It ends when `go test -timeout` stops the binary. |
| E     | Cases pass. The determinism unit fails at observation 1 (`"id"`), showing `id 4` and `id 5`.                                                                                                                                                                                                                    | P:1583                                                                                                                                                               | Same unit and observation. The two values count earlier runs, so they follow the Go unit order.                                               |
| I     | Case `0` fails under law `l` (the driver observes 9). Cases `1`, `2`, the unbound calibration `plus one` and determinism pass.                                                                                                                                                                                  | An unbound calibration passes when the check rejects the corrupted trace of every candidate (P:2203 to P:2240).                                                      | Same.                                                                                                                                         |
| dr    | `fixed seed 1: c` fails on drawn base 5 under law `l` and shrinks to `200`. Its Replay line names the run seed, not seed 1, and a "Drawn base: example 5" note explains why. That line reproduces `200`; the same path under seed 1 gives `201`. `random seed: c` fails the same way; the generated units pass. | P:2709 (bases drawn from the run seed), P:2791, P:2795                                                                                                               | Same seed in the Replay line, the same note and `200`. Under seed 1 the path walks bases from another stream and reaches `209`, where upstream reaches `201`. The comparison accepts `209` as a kept difference. |
| H     | Case `1` fails as `undeclared` ("typo"), although it also breaks the law. The reach unit passes with `{"ok":1}`.                                                                                                                                                                                                | `assertDeclared` runs before the violation throws (P:1049). The reach unit reuses the case's entries and asserts only histories it runs itself (P:1060 to P:1077).   | Same.                                                                                                                                         |
| H2    | Passes: with no declared states, any state is allowed.                                                                                                                                                                                                                                                          | P:1002                                                                                                                                                               | Same.                                                                                                                                         |
| R     | Construction `c` fails as `constructed-reach` at its base, 0 shrinks. Fixed history `f` fails as `fixed-reach`. The enumerated property's reach unit fails with `{"s":0}`.                                                                                                                                      | P:2624, P:2859, P:1083                                                                                                                                               | Same kinds; the constructed base value is chance.                                                                                             |
| PRIM  | Seed 1's construction fails at `0` with 0 shrinks. Seeds 2, 3 and the random unit fail at a base of `40` and shrink to `0` in 1 step, still as `constructed-reach`. With every base built as `40`, none shrinks.                                                                                                | Construction lookup is a `Map` keyed by the history (P:2713, P:2619), so a shrink child equal to another base of numbers counts as constructed.                      | Differs: a Go port applies `Enters` at depth zero only, so the unit stays at its first failing base with 0 shrinks.                           |
| BUILT | The construction fails and shrinks to `[424242]` in 1 step, a history its `build` never returns (every built history ends in `1`).                                                                                                                                                                              | Constructed histories enter fast-check as examples (P:2714), and fast-check shrinks them with the arbitrary's shrinker.                                              | Same: the shrink may leave the construction's image.                                                                                          |
| FIX   | Fixed history `regression` fails under law `l`; both campaigns pass. The fixed history runs after the campaign units.                                                                                                                                                                                           | Unit order (P:2903 to P:2909).                                                                                                                                       | Same result and unit order.                                                                                                                   |
| CAL   | `catch` passes. `miss` fails ("but the check passed it"), `wrong law` fails (reported `value`, owed `order`), `wrong difference` fails (owed "too large").                                                                                                                                                      | P:2098                                                                                                                                                               | Same results and the same owed law or difference in each message.                                                                             |
| LAWS  | `big first` shrinks from `[950,3,1]` to `[900]` under law `small`. Fixed seed 1's generated unit fails under `small` at `[900]`; the random one under `sorted` at `[1,0]`.                                                                                                                                      | The first failure's law is kept through the shrink (P:2627).                                                                                                         | `big first` same. The law of a generated unit follows its first failure, which is chance.                                                     |
| MODEL | Generated campaigns fail with `driver cannot take 10`, kind `setup`. `determinism: generated 2` fails with `driver cannot take 264`. `MODEL resolve` fails its case and determinism with `resolve cannot take 1`.                                                                                               | A model error on a whole trace passes through as is (P:1767), so it shares kind `setup` with driver errors.                                                          | Kind `setup` and history `10`. Which determinism samples fail is chance.                                                                      |
| REJ   | Case `1` and `3` fail with the rejection, kind `setup`. Case `2` fails under law `l` with the rejection as cause. Determinism fails with the rejection.                                                                                                                                                         | A violation at a checkpoint the driver recorded outranks the driver error and carries it as cause (P:1788 to P:1797).                                                | Same.                                                                                                                                         |
| STRAY | `fixed seed 1: c` fails under law `l` at `777`, then shrinks to `0`, which enters the undeclared `stray`; it ends as `undeclared`.                                                                                                                                                                              | The undeclared check runs outside the kind filter (P:2614), so it replaces the first failure.                                                                        | Differs: a Go port keeps `undeclared` as its own kind, so the unit stays at `777` under law `l`.                                              |
| DATA  | Both cases and determinism fail with kind `data`: `observation 0 ("handle"): a function is not observation data` and `Date is not observation data`, although the driver catches the error.                                                                                                                     | P:1289                                                                                                                                                               | Same kind and message.                                                                                                                        |
| PROBE | Generated campaigns fail under law `reach agreement` at checkpoint `states` with `50`: the probe was reached with a false condition. The construction, fixed history `low` and both forced probe calibrations pass.                                                                                             | P:843, P:1815                                                                                                                                                        | Same law, checkpoint and `50`.                                                                                                                |
| CLOCK | Cases `1`, `3` and `4` fail under law `bounded clock` at checkpoint `clock`, `4` with the driver's error as cause. Case `2` fails under law `l` at `a`. Determinism fails with the driver error of `4`. In `CLOCK schedule` case `0` passes and `1` and `2` fail under law `l` at `a`, with the release orders the model owes. | The trace is judged up to the spin, which ranks as a driver error does (P:1621 to P:1661). `scheduleFrom` (P:511).                                                   | Same. Go's clock stops at one second of virtual time instead of 100 timer firings.                                                            |

Every unit of the `PRIM` port fails at a base of `0`, so the port never shows its difference. [`TestShrink`](../../shrink_oracle_test.go) shows it in the situation "a built example misses its state", where the smaller history is a base too.

## Not covered

- Registration errors: options upstream rejects before any test runs.
- Shrink budgets that time out: the recording avoids them because they depend on machine speed.
- Message forms on Windows, and the Windows forms of the printed commands.

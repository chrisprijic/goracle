# How goracle tests itself

Read when changing a law, the scheduler, the gap checker, or a test that protects them.

Run `make check` for ordinary tests and behavioral properties under the race detector. CI runs this on Go 1.26 and 1.27. Run `make selftest BASE=origin/main` for the separate Go 1.27 mutation protection job. It needs Git, Bash, and the base commit locally. The candidate includes uncommitted changes. Each run prints a fresh evidence directory. On failure CI saves completed JSON reports for seven days. Read the summary in the job, then the per-package `results.json` and `summary.md` files there when running locally.

## What the comparison requires

The [inventory](self-oracles.md) maps the upstream registrations to Go properties. For the initial run the [property list](../internal/selfcheck/testdata/properties.txt) requires 145 Go properties, 15,264 histories and 241 calibrations. The upstream and Go counts happen to match. Several properties cover more than one registration.

The [runner](../internal/selfcheck/run.sh) builds a separate CLI in each tree. Each binary tests its own module with workspace overrides off. A pull request compares the GitHub merge checkout to its base SHA. A push to main compares against the preceding SHA. Test-only changes run the same checks.

- The [property list](../internal/selfcheck/testdata/properties.txt) selects the self-tests. Each row pins a test and property, a minimum history count and a minimum calibration count. The job counts only completed behavioral histories and calibrations beyond the determinism check. A missing test, a failed unit, or a reduction below either minimum fails the comparison. Lowering a minimum from the base fails too.
- The full generated mutation sets cover `schedule.go` and the three example packages. The checker uses seed 42, multiplier 1, three contexts, and no store. Declared seeds run too. The scheduler model has nine fixed histories and 100 draws each at seeds 17 and 42.
- The [comparator](../internal/selfcheck/check.go) checks stable keys, edit contents, owners, routes, seeds, and history counts. Every credited witness for a base kill must still catch the same edit. A lost kill fails even at a previously documented gap. Missing or changed keys need review. A new key must be killed. Partial, provisional, omitted, excluded, empty, unowned, or duplicate evidence fails. The CLI alone can exit successfully for an unowned site.
- Each tree also runs the threshold fixture against explicit expected results. At zero, changing `>` to `>=` must fail the strict law. A deliberately weak check must report `not-judged`. A failing sibling must make the baseline provisional with one finding, while the passing case still kills the edit. Two sites in a separate function stay unowned. These controls exercise the judge itself.
- The [overlay checks](../internal/selfcheck/regressions.go) require the named tests to pass clean and fail for the intended reason with the edit. The [fault list](../internal/selfcheck/testdata/regressions.json) must retain every entry from the base. The 17 checks cover replay cancellation and cleanup, daemon startup and storage, seed handling, turn limits, lint, gap selection and verdicts, probe registration and credit, historical flips, malformed text and negative process limits. A build failure or a missing test earns no credit.

The scheduler campaign runs the root package. `TestProbeControls` owns the actual `Probe` function. `TestReplayWithInterfaceHistory` checks that even a deliberately failing child leaves the parent's evidence directory untouched. The ordinary tests still run in `make check`. Mutation selection is limited to the four sources above.

## Failures on the unchanged base

These regressions reproduced at `a435653` before injecting faults. The [inventory](self-oracles.md) describes the independent predictions and the limits of each check.

- `TestProcBadLimit` observed a child writing its marker for a negative timeout and for a negative idle limit. Both now fail before launch. The zero controls still write the file.
- `TestProcCapture`, `TestKeyBugLines` and `TestJudgeCut` saw two replacement characters for `EF BB` where Python and upstream emit one. The shared decoder now consumes the incomplete prefix once.
- `TestSelfAgreement` recorded one entry when the driver claimed a state whose probe was missing or false, or whose agreement check an earlier violation prevented. Only a matching positive probe earns credit now. An earlier violation still decides the verdict.
- `TestSelectionOracle` requested the first and last line of an untracked file with `--diff-base HEAD`. Neither was selected. The CLI test also saw a successful empty report. Git omits these files from a plain diff. Every line of an untracked source now qualifies. The CLI fixture requires two unowned sites and a successful exit.
- `TestFirstWord` failed on tab, newline and nonbreaking space. The scheduler comparison below accounts for the resulting key changes.

### Replaying a termination

With the unchanged `a435653` CLI, a SIGTERM sent after a child announced it had started left an `oracle-replay-*` directory. `TestReplayCleanup` failed with `Clean=false`. Replay now supervises the test process group so cleanup runs. An uninterrupted replay must pass. A loopback connection from the test process detects an orphan that finishes after its parent exits. The regression check passes the build overlay to the child that compiles the CLI too.

## Initial comparison and open gaps

The first base, `a435653`, has no scheduler properties. Only that exact revision borrows the candidate FIFO, Step, and cut properties and the six shared faults. Its baseline omits the new whitespace law. An unchanged run of that law on the base selected callback 1 for tab, newline, and nonbreaking space where the explicit queue selected callback 0. The tab and newline counterexamples also failed through `goracle replay`. A space passed.

The fix takes the prefix before the first Unicode whitespace. A leading separator leaves the prefix empty, as in the upstream leading-space case. The same cases pass. The new `space-only` fault restores the old split and must fail tab, newline and nonbreaking space. The enclosing condition's hash changed for `if-true`, `if-false`, and `binary-swap`. Only this base maps those three old keys to their new keys and still requires the same edits and protection.

| Source | Base killed / selected | Candidate killed / selected |
| --- | ---: | ---: |
| Scheduler and ForwardCut | 58 / 60 | 63 / 65 |
| Quota | 9 / 9 | 9 / 9 |
| Search | 17 / 17 | 17 / 17 |
| Query IDs | 2 / 2 | 2 / 2 |

All seven authored scheduler edits were killed. The ten ForwardCut edits have an independent earliest-match model. No selected edit was unowned. The two remaining sites are open in both runs.

| Stable key | Observed difference | Limit |
| --- | --- | --- |
| `schedule.go#Scheduler.Drain:if-false:91ab1f05d6246ca78bea:1` | `extra-work` after exhaustion | No exact work budget. |
| `schedule.go#Scheduler.Drain:value-zero:8d8d0bdbe1c701e23bd9:1` | `not-distinguished` when the diagnostic reports zero pending | The law checks error presence and the public pending count. It leaves diagnostic wording open. |

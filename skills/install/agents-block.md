<!-- BEGIN goracle (template 3) -->

## Oracle tests

This repository tests its design with `[[.Module]]`. An oracle captures the
code's design as laws and enforces them against an independent model. Work
oracle first, production second.

**Confirm intended behavior with the developer.** Before adopting a new
or changed law, show the smallest input, the unchanged result, the expected
result and its source. Ask which outcome callers should receive. Reuse an
existing decision that covers this case. Production output and passing tests
alone leave the question open. For conflicting evidence, related histories
or mutation findings, follow `skills/references/behavior.md` in the installed
module.

**How the work goes.**

- **Probe first.** Before you propose anything, call the real code with
  small Go programs and show what they print. Every law and every finding
  comes with a probe that can be rerun.
- **Check the contract.** Predict the result from the approved promise and
  test unchanged code. For a metamorphic relation, run both sides from equivalent
  fresh state and compare only what the promise constrains.
- **Reproduce before repairing.** Verify the law, driver and model. For a
  requested fix, show the unchanged failure and the repaired pass. For an
  audit, report the discrepancy and leave production unchanged.
- **Never weaken or quarantine an oracle:** no `t.Skip`, no build tag, no
  loosened expectation, no switch that turns a check off.
- **Build the strongest model the laws need.** Compare every observable
  result they speak about. The model states the rule a caller relies on,
  never the code's algorithm, even when the docs describe that algorithm.
  Give each law a calibration: a wrong answer the check must reject.
- **Run the oracles through the gap check, not `go test` alone.** Every line
  it prints starts with `goracle gaps:`, and a completed run ends with one
  `goracle gaps: done` line on each output stream. A run can take minutes:
  run it in the background with `goracle gaps start` (it prints the path of
  the run's own log) and wait with `goracle gaps watch --log <log>`, which
  blocks until a line to act on arrives (a failing oracle of the baseline,
  the baseline's failing verdict, `blocked`, a `gap`, or `done`) or the run
  ends. Act on a failure first. Never poll the log on a timer, and do not wake for
  `progress` or `busy` lines. Stop a run only with
  `goracle gaps stop --log <log>`, never by name.
- **Separate the results.** Report failures on unchanged code, injected
  changes the oracle caught or missed, and unresolved decisions separately.
  Strengthen checks within the approved scope. A survival shows a gap to
  investigate. A kill shows detection of that edit.

**Skills.** Find the installed module with
`go list -mod=readonly -m -f '{{.Dir}}' [[.Module]]`, then read the skill at
`<that directory>/skills/<name>/SKILL.md` in full and follow it:

- `goracle-explore`: to explore an area of the code (or the whole
  repository), find where an oracle would help, or propose a new one.
- `goracle-design`: before you create or change an oracle, or change
  production code that an oracle owns.
- `goracle-review`: before you review oracle work.
- `goracle-evaluate-review`: before you act on review findings.

Lint each package with an oracle file or changed owned code after you edit
it: `[[.Lint]]`. Fix every report. Never silence a rule.

Oracle files: `[[.OracleFiles]]`. Gap check: `[[.GapCheck]]`.

<!-- END goracle -->

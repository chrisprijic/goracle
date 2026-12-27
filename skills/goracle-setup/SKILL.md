---
name: goracle-setup
description: Finish setting up a repository for oracles with github.com/chrisprijic/goracle. Install the latest release, add the lint command, write the agent instructions, make the oracle skills findable by coding agents, and run the oracle through the gap check. Use when the developer wants to keep the work of a first session (a commit, or a pull request), when a repository adopts github.com/chrisprijic/goracle, or when it upgrades the installed release. Its install and file-placement sections also cover the minimal setup that a first session needs.
---

# Finish setting up a repository for oracles

You are setting up oracle testing in this repository. Do the steps in order.
Ask the developer before each step that writes outside the repository. When no
developer is available, choose the default this skill gives, record each choice in
your report, and continue. That default covers setup questions only.
Potential laws have no default: propose them, report them, and stop.

This skill has two uses. A first session (`goracle-explore`) uses only its
install section and its "where oracle files go" section, for the minimal
setup that an oracle needs to run, and step 7's command, when its oracle
passes and it runs the gap check. Finishing the setup uses all of it. That
usually starts after a first session, when the developer wants to keep the
work: to commit it, or to open a pull request. If there is
no oracle yet, load `goracle-explore` first.

Setup ends when one oracle passes on production and the gap check leaves no
gap open in that oracle's own contract, unless the developer decides otherwise. A
stated limit does not close a gap. It does not end when the module is installed.

## 1. Read the repository

Find out, and tell the developer:

- The module layout: one module, several, or a `go.work` workspace, and whether
  it vendors its dependencies. For several modules, ask which one to start in.
- How the repository runs its tests: the flags (`-race`, `-short`), the build
  tags, and the script or `make` target. Do not change the existing suite.
- Where production source lives (for example `internal/`).
- The lint setup: `go vet` alone, `golangci-lint`, or `staticcheck`, and the
  formatter (`gofmt`, `gofumpt`).
- The Go version that CI and the `go` line use. The module needs at least the
  `go` line of its own `go.mod`. If CI runs an older Go, tell the developer, and
  offer a separate job for the oracles. Do not change the existing jobs. With
  no developer present, do not change CI: report the mismatch.
- Which coding agents the developer works with. Look for `.claude/`, `.agents/`,
  `.codex/`, `AGENTS.md`, and `CLAUDE.md`, and ask.

## 2. Install the latest release

Install the latest release of the module. Tell the developer the exact version
installed (`go list -m github.com/chrisprijic/goracle`).

`go get` raises the repository's `go` line when the release needs a newer one.
Compare the two first:

```sh
go list -mod=readonly -m -f '{{.GoVersion}}' github.com/chrisprijic/goracle@latest
go list -m -f '{{.Path}} {{.GoVersion}}'
```

The second prints each module of a workspace. If the repository's is older,
raising it is the developer's decision: ask, and with no developer present, do not install. Report it as a blocker. Otherwise:

```sh
go get github.com/chrisprijic/goracle@latest
```

It brings the framework, its generators, and the `goracle` command, which
`go run github.com/chrisprijic/goracle/cmd/goracle` runs in the version that
`go.mod` names. Run `go mod tidy` after the first oracle file imports it. If
the repository vendors, run `go mod vendor` too (`go work vendor` in a
workspace), and run every goracle command
with `GOFLAGS=-mod=readonly`: `vendor/` holds only the packages the code
imports.

For a development install from a local checkout (a `replace` in `go.mod`), say
which checkout you used, and note that `go.mod` now points at a local path that
must be replaced before anything is committed.

To upgrade, run `go get` with `@latest` again. Then do step 4 and
step 5 again (the installer copies each pointer's `name` and `description`
again, since they can change), run the lint, and rerun the gap check (step 7).
An upgrade can add a lint rule or a required field: fix each report and each
refusal in the oracle files, as `goracle-design` says, before the gap check.
For example, `Owns` became required on `goracle.Property`, and
`oracle/law-block` requires a contract in each law block.

## 3. Configure

**Framework.** The defaults use the `GORACLE` environment-variable prefix and
accept every property ID. Use a package-level `goracle.Config` and its `Run`
only to change that.

A `goracle.Property` ID names one law in its test. Two laws in one `Run` can't
share an ID, and two tests can. Don't keep a list of IDs: a failing unit
prints a `Replay:` line, and `goracle replay` runs it and fails unless that law
ran. A list that every oracle file imports also makes every new law change an
input of every gap-report result, so a later run computes them all again.

**Where oracle files go.** Put each oracle in the package it tests, named
`<subject>_oracle_test.go`, for example `parse_oracle_test.go`. The
repository's own `go test ./...` then runs it with every other test. If the
gate uses `-short` or build tags, check that the oracle files still run under
them, and do not hide them behind a tag.

The gap check finds oracle files by their `Owns` lists, so the name only has to
match the lint.

If the repository's own lint or formatter covers the oracle files, match its
style, or keep the oracle files out of its paths. Say which in your report.

**Lint.** Add `goracle lint` to the repository's gate, as a script or `make`
target beside the existing lint:

```sh
go run github.com/chrisprijic/goracle/cmd/goracle lint -config recommended ./... &&
  go run github.com/chrisprijic/goracle/cmd/goracle lint -config production ./...
```

- `recommended` applies to oracle files.
- `production` checks the probe form in every file that is not a test.
- If the project's `goracle.Config` sets another prefix, pass it with
  `-env-prefix`.
- Do not add an exemption. There is none: the rules report a directive that
  would silence them.

Run the linter once and confirm that it loads the rules (`-rules` prints them).
Then check that the rules are live: a deliberately wrong line in an oracle file
must produce an error. Add a plain `TestXxx` that asserts on its own, see
`oracle/no-unit-test` report it, and remove it again.

**Vet.** `go test` runs only some of `go vet`'s checks, so a passing oracle run
does not prove that the oracle files pass the rest. Check that the repository's
gate runs `go vet` over them.

## 4. Write the agent instructions

Add this block to whichever instruction file the repository uses:
`AGENTS.md` or `CLAUDE.md`. If neither exists, create `AGENTS.md`.
On an upgrade, replace everything between the markers and keep the rest
of the file. The installer does this, and step 5's pointers with it. Show the
developer what it would write first:

```sh
go run github.com/chrisprijic/goracle/cmd/goracle init -dry-run
```

```md
<!-- BEGIN goracle (template 9) -->

## Oracle tests

This repository tests its design with `github.com/chrisprijic/goracle`. An oracle
captures the code's design as laws and enforces them against an independent
model. Work oracle first, production second.

**Who owns what.** The laws belong to the people who maintain this
repository: what the code promises, the authority for each promise, and its
limits. Propose a law, but do not adopt or change one without their
approval. The production code that the oracles own is yours. Whenever you
change it, do a good job, not a minimal or lazy one: the fast, small,
elegant version, as an optimizing compiler for the oracle would write it.
Anything that keeps every oracle passing is allowed, so a big refactor is
fine when it makes the code better; the oracle is the review. Keep it in
proportion to the task: improve the code the work touches, and when you see
a larger win elsewhere, offer it instead of turning the task into a long
optimization project.

**How the work goes.**

- **Probe first.** Before you propose anything, call the real code with
  small scripts and show what they print. Every law and every finding comes
  with a probe that can be rerun.
- **Propose the laws, then build only the approved ones.** Each law is a
  "For every …" sentence with where its promise is written: the docs, a
  test, or a maintainer's decision. A question nobody has decided is fine:
  state it as a limit.
- **Red first, like TDD, but the oracle goes red.** A bug becomes a law and
  a history that fail on the unchanged code. Then fix production at once,
  and show the run going green.
- **Never weaken or quarantine an oracle:** no skip, no build tag, no
  loosened expectation, no switch that turns a check off.
- **Build the strongest model the laws need.** Compare every observable
  result they speak about. The model states the rule a user relies on,
  never the code's algorithm, even when the docs describe that algorithm.
  Give each law a calibration: a wrong answer the check must reject.
- **Run the oracles only through the gap check, never `go test` alone.** It
  prints each owner file's result first, then each gap as it is judged, and
  ends with one `goracle gaps: done` line. A run
  can take minutes: run it in the background with `goracle gaps start` (it
  prints the run's pid and its own log's path) and wait with `goracle gaps
watch --log <path>`, which blocks until a line to act on
  arrives (a failing oracle of the baseline, the baseline's decisive line,
  `blocked`, a `gap`, or `done`) or the run ends, acting on a failure
  first. Never poll the log on a tight timer or a scheduled-wakeup loop,
  and do not wake on `progress` or `busy` lines. Stop a run only with
  `goracle gaps stop --log <path>`, the log `start` printed, never by name.
- **Green is not done.** A gap is a change to code a property lists that no
  law notices. Code no property lists is uncovered design: report it and ask
  whether to design it now. Never narrow an `Owns` list to remove a gap.
  There are no equivalent mutants: never call one equivalent.
  Widen the histories or the check until the oracle sees it, and keep going
  until a bug or a design question turns up.
- **Report classes of bugs:** the rule broken, and the measured share of
  generated inputs that break it. Never call one minor.

**Skills.** `<goracle module>` is the directory that
`go list -mod=readonly -m -f '{{.Dir}}' github.com/chrisprijic/goracle` prints.

- To explore an area of the code (or the whole repository), find where an
  oracle would help, or propose a new one, read
  `<goracle module>/skills/goracle-explore/SKILL.md` in full
  and follow it.
- Before you create or change an oracle, or change production code that an
  oracle owns, read `<goracle module>/skills/goracle-design/SKILL.md`
  in full and follow it.
- Before you review oracle work, read
  `<goracle module>/skills/goracle-review/SKILL.md` in full.
- Before you act on review findings, read
  `<goracle module>/skills/goracle-evaluate-review/SKILL.md` in
  full.
- When the developer keeps asking about a promise, is surprised by a
  result, or types `/goracle-explain`, read
  `<goracle module>/skills/goracle-explain/SKILL.md` in full
  and follow it.
- When the developer asks for a picture, a visualization, or a diagram of
  an oracle history, a bug, a set of runs, or a law question, or types
  `/goracle-visualize`, read
  `<goracle module>/skills/goracle-visualize/SKILL.md` in full
  and follow it.
- Lint each oracle file and each changed production file after you edit it:
  `<lint command>`. Fix every report. Do not disable a rule.
- Oracle files: `<oracle file glob>`. Gap check: `<gap check command>`.

<!-- END goracle -->
```

If lint cannot run here, replace the lint line with "Lint:
not available here (<the reason>)." Fill in the three placeholders
in step 7, once their values exist. A run that stops before step 7 leaves
them in place, and its report says so.

In a repository with several modules, put the block in the instruction file of
the module that requires goracle, where its `go list` resolves.

## 5. Make the skills findable

The skills ship inside the module, so agents normally find them through a
pointer. A pointer must read the copy that the chosen module requires, which
`go list -mod=readonly -m -f '{{.Dir}}' github.com/chrisprijic/goracle` finds
from any directory of that module.

Offer the developer these
choices. They can pick more than one.

| Choice                  | Writes                                                                                                                                | Use when                                                                            |
| ----------------------- | ------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------- |
| **Instructions only**   | Step 4's block                                                                                                                        | The developer's agents read the repository's instruction file. This is always done. |
| **Repository pointers** | A pointer skill per skill in `.agents/skills/` and `.claude/skills/`                                                                  | Everyone who clones the repository gets the skills. Commit them.                    |
| **Global pointers**     | A pointer skill per skill in `~/.agents/skills/` and `~/.claude/skills/` (and any other skills directory the developer's agents read) | The developer wants the skills in every repository that uses `github.com/chrisprijic/goracle`.   |

The installer writes a pointer skill as `<directory>/<name>/SKILL.md` for each of
`goracle-explore`, `goracle-design`, `goracle-review`,
`goracle-evaluate-review`, `goracle-explain`, `goracle-visualize`, and
`goracle-setup`.

It writes repository pointers by default. `-into` takes other directories, and
`-into ~/.agents/skills,~/.claude/skills -instructions none` writes global
pointers. It warns when git ignores a pointer directory. If one is
ignored, tell the developer: they can commit the pointers in the other
directory, or add an exception to `.gitignore`.

Each pointer copies `name` and `description` exactly from the module's
`SKILL.md`, so the agent selects it for the same requests. The body says only
how to find the real skill, so one pointer loads the right version in every
module that requires goracle.

Use pointers, not copies or symbolic links: a pointer always reads the
installed version, and never breaks before install.

Before writing a global pointer:

- Show the developer the exact paths.
- If a skill with the same name exists, the installer refuses and changes
  nothing. Show it and ask. Never overwrite it silently.

## 6. Build the first oracle

Usually the oracle already exists from the first session. Keep it, and
continue with its gap check. If there is none, build it from the potential
laws that the developer approved: load `goracle-design`, and follow it from
its first step.

A first session fixes each bug the developer confirms right away, oracle
first, and runs the gap check only when its oracle passes (`goracle-explore`
step 5). When finishing the setup:

If the first oracle fails on unchanged production under an adopted law, it
found a defect. The RED is the finding: report it with its replay line, and
tell the developer. Never weaken the oracle to make it pass. While that
oracle fails, the gap check blocks the mutants it owns and judges the rest,
in a provisional report. Follow `goracle-design` step 7's defect path for
the fix, then run the gap check again for a full report.

Put the oracle's `Owns` list on its `goracle.Property`: it is required, and
registration fails without it. An entry is a file
(`parse.go`) or one function in it (`parse.go#Parse`, or
`x.go#Type.Method`). A function entry lists that function and every
function literal in its text, and reaches its static call tree for kill credit,
including the package-level data it reads. For a first oracle, own only the function it covers.
If the gap check refuses with "no test declares an Owns entry", the oracle is not
declared: that is a setup failure.

In an oracle file, only `goracle.Run` registers tests, directly or
through a project helper that forwards a literal `Owns` list to it. A plain test
there is not a kill, and the gap check reports it. Lint also reports an empty test
there: it checks nothing and looks like coverage. Remove it. The driver records
production errors as observations: a mutant that crashes production is not a
kill until the check rejects the recorded error.

## 7. Run the gap check

The gap check is also how you run the oracles. Every line it prints
starts with `goracle gaps: <kind>`. It first runs the oracle files that own
the `--source` code (ordinary tests only with `--ordinary`) and prints one
line for each (`goracle gaps: baseline pass <file>: …`, or `baseline
fail <file>`, followed by indented lines with the failing law, its
counterexample, and a replay command), then one decisive line: `baseline all
<n> oracle files pass`, or `baseline <k> of <n> oracle files failed
(provisional)`. A failing law (a test that fails with no mutant active)
judges nothing, and its file's passing tests still judge; only a mutant
that no passing owner test reached is blocked (one `blocked` line names each
failing law), and the report is marked provisional. Then each gap prints as one line as soon as it is judged
(`goracle gaps: gap <class> L<line> <id> <change>`), with `progress` lines,
and a `busy` line while a slow test runs. One line ends the run:
`goracle gaps: done completed, <n> gaps, report <path>/summary.md` (exit 0),
`done refused` (exit 2), `done error, …` (exit 3; an error of the check itself,
with its log), or `done stopped`. A check that panics or is killed ends
without it, and so does one that `stop` ends on Windows. `go run` turns every
nonzero exit into 1. Use it instead of
running `go test` on its own, so that every run gives you the test results
and the gaps together.

**Act on results as they arrive — without polling loops.** A run can take
minutes, and your shell may hand you its output only when it ends. The CLI's
own background subcommands work the same on macOS, Linux, and Windows
(PowerShell, cmd, and Git Bash alike) and never wake you on a timer, a
repeating `sleep` loop, or `progress` / `busy` heartbeat lines:

- Start the check detached, with its stdout and stderr in a log of its own.
  The arguments are the check's own, and are validated before anything
  starts, so a bad argument refuses here the same way a foreground run's
  does. It prints one line with the run's process id and the log's path:

```sh
go run github.com/chrisprijic/goracle/cmd/goracle gaps start --package <package dir> --source <file.go> --seed <n>
# goracle gaps: started pid=<pid> log=<log>
```

- In a background call, block until a line to act on arrives — a `baseline
fail`, the decisive `baseline <k> of <n> oracle files failed`, `blocked`,
  `gap `, or `done` — or the run ends without one. If your harness has a
  streaming `Monitor` tool, you can filter it to those lines (and watch for
  process exit so a crash before `done` still wakes you) instead; otherwise:

```sh
go run github.com/chrisprijic/goracle/cmd/goracle gaps watch --log "$LOG"
```

`watch` exits 0 and prints each new actionable line as `<line>: <text>`.
A cursor file beside the log (`<log>.cursor`) keeps the next line between
calls, so calling `watch` again continues where it left off; `--from-line
  <n>` starts that call at n instead (the cursor still moves past what the
call returns). When the run dies before writing `done`, it exits 1 with
`goracle gaps: watch exited without done` on stderr.

- Stop the run — the whole process tree, on every platform — by the log
  `start` printed (the lock file `start` recorded
  beside it names the run, so a reused pid cannot end a stranger's
  process). Never stop it by name (`pkill -f goracle gaps`, `killall`): that
  kills every matching process on the machine, including other people's and
  other agents' runs:

```sh
go run github.com/chrisprijic/goracle/cmd/goracle gaps stop --log "$LOG"
```

When `watch` exits, read the new lines from the log (starting where `watch`
said), act on a `baseline fail` or `blocked` line first — the mutants that
oracle owns cannot be judged until it passes — then start on the first gaps
while the run goes on. If `done` has not appeared, call `watch` again; if the
run exited without it, inspect the log, handle the failure, and do not
re-arm the watch. Use `busy` and `progress` lines only when diagnosing a
stuck run, never as wakeup triggers. The run is over when the `done` line
appears. Stop it early only when it is clearly wrong, for example a gap
count far beyond what the oracle owns.

Each run's log is a file of its own under the OS temp directory, so two
runs — including two agents' — never share one, and nothing is left in the
repository. If your shell does not keep variables between commands, write
the log path to a file in the probe's scratch directory (its
`mktemp -d` directory), never to a shared fixed path.

Run the gap check on affected owned code and every changed source file,
including files no oracle lists. Pass an unlisted file with at least one owned
file, because a run that selects only unlisted files is refused:

```sh
go run github.com/chrisprijic/goracle/cmd/goracle gaps --package <package dir> \
  --source <file.go> --seed <n>
```

Add `--env-prefix <PREFIX>` when the project's `goracle.Config` sets another
prefix.

- With no `--source`, the run runs every oracle file and tests their
  coverage of every file an `Owns` entry names: that is the full check.
  Code that only a call tree reaches, in a file no `Owns` entry names, gets
  no mutants then; name that file with `--source`. With `--source`, only the oracle files that own those files run,
  and only those files get mutants. Pass `--no-mutants` to run the oracles
  once without testing their coverage; an option that selects mutants then
  selects nothing.
- `--source` selects files. `Owns` can list a single function in a file. Its
  call tree still earns kills, but survivors outside listed functions appear
  as uncovered warnings rather than gaps.
- Pass `--seed`, so the baseline and every mutant run the same histories.
  The report goes to a directory in the OS temp directory, and its path is
  printed at the end. Nothing is written into the repository.
- Pass `--daemon` when iterating on gaps in the same package: it keeps a
  per-package daemon running, which queues the package's checks. Every check
  reuses unchanged unit evidence from a disk store. The goal is that
  repeated checks match a cold run, which needs every input that a test reads
  to be known: declare the others under `inputs` in a `--config` file, or pass
  `--no-store`. If the daemon stops
  answering, the CLI runs the check cold. Stop it when done with
  `goracle gaps --stop-daemon --package <dir>` (it also exits after 30 idle
  minutes).
- Pass `--only <id,id>` (using the `<id>` from a `gap` line or the report's
  `rerun: --only <id>`, or one `Key` per `--only`) to verify a targeted mutant
  fix quickly: it runs only those mutants and runs the baseline only for
  their owning oracle files. Each `--only` adds its values. Pass
  `--gaps-of <dir>`, the output directory of an earlier check, to rerun
  every gap of that check by its key. Both make a partial run, so run the
  full check without them before calling gaps closed.
- Read the exit code, or the `done` line: `go run` turns every nonzero code
  into 1. **0:** the run completed; work from its report.
  **2:** refused. It prints `refused: <cause>` and one `fix: <directive>`.
  Do what the `fix:` line says, then run again. **3:** an internal error, "a
  bug in goracle gaps", with the stack in `<out>/error.log`. Report it as a CLI
  bug with that file, and do not change the oracle to get around it.
- A gap can also be a gap-check bug: the check reports a change as unnoticed,
  but the same change applied by hand to a copy makes the oracle fail, or
  the report shows it never ran. Show the developer the
  evidence. If they agree, record it with that evidence in
  `oracles-feedback.md` while the module is in preview (or report it to the
  maintainers), and go on. Do not rewrite production or the oracle to make it
  go away.

Run it after the oracle passes on production. Each gap in the report comes
with one instruction. Follow
that instruction, and follow `goracle-design` for what a gap means. There
are no equivalent mutants and no exits. A surviving mutant shows only that
the current histories did not expose that code. If you believe the code is
dead, first follow `goracle-design` step 8 to rule out a missing history,
observation, or law. Removing it is a production change, so tell the developer,
and rerun the oracle and the gap check. If a gap can be neither killed
nor removed, stop work on that gap and report its key and evidence to the
developer.

Now fill in the three placeholders in the instruction block: run the installer
again with `-oracle-files`, `-gap-check` (the command you ran), and `-lint`.

## 8. Report

Tell the developer:

- what was installed (the module's version) and where configuration changed
- which pointers were written, and where
- the first oracle's law and its result
- the gap check's totals, and every gap left, grouped as:
  - open because the inputs that expose it lie outside the law's stated
    limits: name those inputs, and recommend widening the grammar and the
    law. The developer decides. Do not count these as closed.
  - allowed alternatives (`goracle-design` step 8), apart from the kills
  - framework or CLI limitations (for example a timeout from a synchronous
    infinite loop in code the check does not instrument)
  - other contracts that a whole-file entry pulled in, listed as outside
    this oracle's scope
  - every other gap, with its instruction
- any defect the oracle found, with its witness

Do not call setup done while a gap is open in the oracle's own contract,
unless the developer decides otherwise.

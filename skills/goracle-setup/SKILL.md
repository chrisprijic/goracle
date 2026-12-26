---
name: goracle-setup
description: Finish setting up a Go repository for oracles with github.com/chrisprijic/goracle. Add the module, decide where oracle files go, wire up vet and goracle lint, write the agent instructions, make the oracle skills findable by coding agents, and run the oracle through the gap check. Use when the developer wants to keep the work of a first session (a commit, or a pull request), when a repository adopts goracle, or when it upgrades the module. Its module and file-placement steps also cover the minimal setup a first session needs.
---

# Finish setting up a Go repository for oracles

You are setting up oracle testing in this repository. Do the steps in order.
Ask the developer before each step that writes outside the repository. With
no developer present, choose the default this skill gives, record each
choice in your report, and continue. That default covers setup questions
only. Potential laws have no default: propose them, report them, and stop.

A first session (`goracle-explore`) uses only step 2, step 3's "Where
oracle files go", and step 7's commands. Finishing the setup uses all of it,
usually when the developer wants to keep the work. With no oracle yet, load
`goracle-explore` first.

Setup ends when one oracle passes on production and the gap check leaves no
gap open in that oracle's own contract, unless the developer decides
otherwise. A stated limit does not close a gap.

## 1. Read the repository

Find out, and tell the developer:

- The module layout: one module, several, or a `go.work` workspace; whether
  it vendors. For several, ask which module to start in.
- The `go` line in `go.mod`, and the Go version CI uses (look in
  `.github/workflows`, `Makefile`, or other CI config). The goracle module
  needs at least the `go` line in its own `go.mod`. If CI runs older, tell the
  developer and offer a separate job for the oracles; with no developer
  present, change no CI and report the mismatch.
- How the repository runs its gate (`make check`, a script, CI steps): test
  flags (`-race`, `-short`, build tags), lint (`go vet`, `golangci-lint`,
  `staticcheck`), and formatting (`gofmt`, `gofumpt`).
- Where the production code lives, and its exported API.
- Which coding agents the developer uses. Look for `.claude/`, `.agents/`,
  `.codex/`, `AGENTS.md`, and `CLAUDE.md`, and ask.

## 2. Add the module

Add `github.com/chrisprijic/goracle` to the module as the README's
[add a property to another module](../../README.md#add-a-property-to-another-module)
section says. Tell the developer the exact version or local path
(`go list -m github.com/chrisprijic/goracle`). A `replace` to a local checkout must
change before the work is shared: say so. Run `go mod tidy` after the first
oracle file imports the module, and `go mod vendor` when the repository
vendors. `vendor/` then holds only the packages the code imports, so run
every goracle command below with `GOFLAGS=-mod=readonly` there, so that it
and the tests `goracle gaps` builds read the module cache.

Never change the repository's `go` line, toolchain line, or other
dependencies for oracles without the developer's approval. With no
developer present, report the conflict as a blocker.

To upgrade, update the requirement (or the local checkout), then repeat step
4 and step 5 (descriptions can change), run vet and lint, and rerun the gap
check. An upgrade can add a field or a validation rule: fix each refusal and
each lint report in the oracle files as `goracle-design` says.

## 3. Configure

**Where oracle files go.** Put each oracle in `<subject>_oracle_test.go` in
the package it tests (or its `_test` package), so the repository's own
`go test ./...` runs it with every other test and the gap check finds it by
package. An oracle file holds only properties (`goracle-design` step 1).
If the repository's gate uses `-short` or build tags, check that the oracle
files still run under them. Do not hide them behind a tag.

**Framework.** The defaults use the `GORACLE` environment prefix and accept
every property ID. Use a package-level `goracle.Config` and its `Run` only
to change that (`go doc github.com/chrisprijic/goracle Config`). A property's `ID`
names one law in its package. Keep no central list of IDs: a failure prints
a `goracle replay` command, and replay fails unless that property ran.

**Vet and lint.** Oracle files go through the repository's own `go vet`,
formatter, and linters like any test file; keep them covered. Add
`goracle lint` for the oracle files and for production that calls
`probe.Report`:

```sh
go run github.com/chrisprijic/goracle/cmd/goracle lint -h
```

Its help gives the arguments and rule sets; `-rules` prints the rules a set
loads. Run it once on the package and confirm it loads. Then check that it
is live: add a plain `TestXxx` that asserts on its own to an oracle file,
see `oracle/no-unit-test` report it, and remove the test. Add it to the repository's gate as a script or `make`
target beside the existing lint. There is no exemption: never add a
directive or config entry that silences it for an oracle file.

If `goracle lint` cannot run here, record lint as an environment limit with
the reason, and use "Lint: not available here (<reason>)" in step 4.

**Race and timeouts.** Keep the repository's `-race` setting for oracle
files. A driver that starts goroutines needs it.

## 4. Write the agent instructions

Add the oracle instruction block to `AGENTS.md`, or to `CLAUDE.md` when only
that exists. The [template](../install/agents-block.md) is the block's single
source. Write it with the installer, which also handles step 5:

```sh
go run github.com/chrisprijic/goracle/cmd/goracle init -dry-run
```

`-oracle-files`, `-gap-check`, and `-lint` fill the block's placeholders;
the installer names each placeholder it leaves, and a rerun keeps the
block's value for each of these flags it leaves out. Fill them in step 7, once the
values exist; a run that stops earlier leaves them, and the report says so.
On an upgrade, rerunning replaces everything between the markers and keeps
the rest of the file. `-instructions none` skips the block. Run with `-h` for
the full flag list.

In a multi-module repository, put the block in the instruction file of the
module that requires goracle: its `go list -m` resolves there.

## 5. Make the skills findable

Agents find the skills through pointer skills. A pointer copies the skill's
`name` and `description` exactly, so the agent selects it for the same
requests, and its body runs `go list -mod=readonly -m -f '{{.Dir}}' github.com/chrisprijic/goracle`
to read the installed copy. It always follows the version the module
requires, and never goes stale. Offer the developer these choices; they can
pick more than one:

| Choice | Writes | Use when |
| --- | --- | --- |
| **Instructions only** | Step 4's block | Their agents read the instruction file. Always done. |
| **Repository pointers** | One pointer per skill in `.claude/skills/` and `.agents/skills/` | Everyone who clones gets the skills. Commit them. |
| **Global pointers** | One pointer per skill in `~/.claude/skills/` and `~/.agents/skills/` (and any other skills directory their agents read) | The developer wants the skills in every Go module that requires goracle. |

The installer writes repository pointers by default (`-into` changes the
directories). For global pointers, show the developer the exact paths from
a `-dry-run` first, then pass them, such as
`-into ~/.claude/skills,~/.agents/skills -instructions none`. The installer
refuses to overwrite a skill it did not write and changes nothing when it
refuses: show the developer the existing skill and ask. It warns when git
ignores a pointer directory: the developer can commit the pointers in the
other directory or add a `.gitignore` exception.

## 6. Build the first oracle

Usually the oracle exists from the first session. Keep it and continue with
its gap check. With none, build it from the potential laws the developer
approved: load `goracle-design` and follow it from its first step.

Run the first oracle against unchanged production. For a mismatch, follow
[confirm intended behavior](../references/behavior.md). Verify the expected
answer and the observation before attributing a defect. Preserve the replay.

Every property needs `Owns`. For a first oracle, own only the functions it
covers (`file.go#Func`, `file.go#Type.Method`). Only properties kill
mutants: a plain test failure is a crash, not a kill.

## 7. Run the gap check

Read the unchanged-code findings before the mutation totals. The gap check
runs the package's tests as a baseline, then judges each injected change.

```sh
go run github.com/chrisprijic/goracle/cmd/goracle gaps --package <dir> --source <file.go,other.go>
```

`--source` takes comma-separated, non-test Go files in that package, and
runs only the oracles that own their code. Without it the check judges every
file an `Owns` entry names. `--no-mutants` runs the oracles once and judges
no mutant. The
report goes to a new temporary directory, and the `goracle gaps: done` line
prints its path; nothing is written into the repository. `go run` reports
every nonzero status as 1; to read the exact code, build the command into a
scratch directory first (`go build -o "$SCRATCH/goracle"
github.com/chrisprijic/goracle/cmd/goracle`) and run `"$SCRATCH/goracle" gaps`. Exit 0 is a
completed run. Exit 1, with `--fail-on-gaps`, means a gap or a provisional
result. Exit 2 is a refusal, whose message says what to fix. Exit 3 is an
internal error: report it as a CLI bug with the report directory's logs.
`goracle gaps -h` lists every flag, and [goracle gaps](../../docs/gaps.md)
explains selection, authored mutants, reuse, and each result class.

**Act on results as they arrive.** A run can take minutes, and your shell may
hand you output only when it ends. Start it in the background with output to
a log of its own, record its process ID, and every few seconds read the
lines that are new since you last looked:

```sh
LOG=$(mktemp "${TMPDIR:-/tmp}/oracle-gaps-$(basename "$PWD").XXXXXX")
go run github.com/chrisprijic/goracle/cmd/goracle gaps --package ./ring --source ring.go > "$LOG" 2>&1 &
PID=$!
grep -n '^goracle gaps: ' "$LOG" | grep -v ': progress'
```

The run is over when the `goracle gaps: done` line appears, or the process
exits with a refusal in the log. Act on a failing baseline first: a failing
or unstable test decides nothing and makes the report provisional, so fix
that oracle before trusting the gaps it owns. Then start on the first
gaps while the run goes on. Stop a run early only when it is clearly wrong,
and only with `kill "$PID"`; never by name (`pkill`, `killall`), which stops
other people's and other agents' runs. Other agents may run gap checks on
the same machine, so never use a fixed log path under `/tmp`. If your shell
keeps no variables between commands, write the log path and PID to a file in
your own `mktemp -d` directory.

- `--only <id,id>` (IDs from the report) reruns chosen mutants.
  `--gaps-of <dir>` reruns every gap of an earlier report. Both are
  partial: run the full check before calling gaps closed.
- `--mutants <dir>` adds authored mutants, in the form
  [authored faults](../../docs/gaps.md#authored-faults) shows.
- `--daemon` keeps a package daemon with warm evidence for repeated checks;
  stop it with `--stop-daemon --package <dir>` when done. `--no-store` runs
  fresh when the check reads inputs the store cannot see. See
  [reuse](../../docs/reuse.md).
- A gap can be a gap-check bug: the check reports a change as unnoticed, but
  the same change applied by hand to a copy makes the oracle fail, or the
  report shows it never ran. Show the developer the evidence; if they agree,
  record it in `oracles-feedback.md` (or report it to the maintainers) and go
  on. Leave production and the oracle as they are.

Each gap follows `goracle-design` step 8. There are no equivalent mutants
and no exits. If you believe code is dead, first rule out a missing history,
observation, or law; removing it is a production change, so tell the
developer, and rerun the oracle and the gap check. If a gap can be neither
killed nor removed, stop work on it and report its ID and evidence.

Then fill the block's placeholders: rerun the installer with
`-oracle-files`, `-gap-check` (the command you ran), and `-lint`.

## 8. Report

Tell the developer:

- what was added (the module version or path) and where configuration
  changed
- which pointers were written, and where
- the first oracle's law and its result
- the gap check's totals, and every gap left, grouped as:
  - open because the inputs that expose it lie outside the law's stated
    limits: name those inputs and recommend widening the grammar and the
    law. The developer decides. These are not closed.
  - allowed alternatives (`goracle-design` step 8), apart from the kills
  - framework or CLI limitations (a timeout from an infinite loop, a mutant
    that does not build)
  - other contracts that a whole-file `Owns` entry pulled in, outside this
    oracle's scope
  - every other gap, with its directive
- any defect the oracle found, with its witness and replay command
- every environment limit and placeholder left

Do not call setup done while a gap is open in the oracle's own contract,
unless the developer decides otherwise.

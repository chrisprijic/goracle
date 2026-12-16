# Work with a coding agent

Read this when you start oracle work with a coding agent, or when you install
the oracle skills in a Go module.

The agent workflow lives in five skills under [`skills/`](../skills). Each is
a `SKILL.md` an agent reads in full and follows.

| Skill | The agent reads it to |
| --- | --- |
| [`goracle-explore`](../skills/goracle-explore/SKILL.md) | explore an area or a whole repository, probe the real API, propose laws, and build a first oracle with the developer |
| [`goracle-design`](../skills/goracle-design/SKILL.md) | write or change an oracle, or change production code a property owns |
| [`goracle-review`](../skills/goracle-review/SKILL.md) | review oracle work |
| [`goracle-evaluate-review`](../skills/goracle-evaluate-review/SKILL.md) | act on review findings and close each bug class |
| [`goracle-setup`](../skills/goracle-setup/SKILL.md) | finish setting up a repository: module, lint, instructions, pointers, gap check |

They share a [glossary](../skills/references/glossary.md), a
[checklist](../skills/references/checklist.md) of requirements cited as
ORC-001 to ORC-016, and [instrument cards](../skills/references/instruments/index.md)
for hard design questions. The design skill carries
[model styles](../skills/goracle-design/references/model-styles.md),
[techniques](../skills/goracle-design/references/techniques.md), and
[a worked oracle file](../skills/goracle-design/references/oracle-file.md).

## Start a session

Without installing anything, tell the agent which package to look at and
point it at the explore skill:

> Read `skills/goracle-explore/SKILL.md` in the goracle checkout in
> full and follow it. Explore the `retry` package.

The agent distinguishes contract checks, history comparisons and mutation
testing. Ask for an audit to get findings without a production change.
Before adopting a new or changed law the agent shows the predicted and
observed results and asks which behavior you intend. An already approved
promise can get stronger tests directly. See the
[decision steps](../skills/references/behavior.md#confirm-with-the-developer).
Nothing is committed unless you ask.

## Install the skills in a module

Run the installer from the module that requires `github.com/chrisprijic/goracle`
(see [add a property to another module](../README.md#add-a-property-to-another-module)):

```sh
go run github.com/chrisprijic/goracle/cmd/goracle init -dry-run
go run github.com/chrisprijic/goracle/cmd/goracle init
```

It writes a pointer skill for each skill into `.claude/skills/` and
`.agents/skills/`, and adds an instruction block to `AGENTS.md` (or
`CLAUDE.md` when only that exists). A pointer finds the installed copy with
`go list -mod=readonly -m -f '{{.Dir}}' github.com/chrisprijic/goracle`, so it follows whatever
version the module requires. Rerunning replaces earlier pointers and the
block, and keeps the rest of the instruction file. The installer refuses to
overwrite a skill it did not write.

- `-oracle-files`, `-gap-check`, and `-lint` fill the block's placeholders. A
  rerun keeps the block's value for each of these flags it leaves out.
- `-into ~/.claude/skills,~/.agents/skills -instructions none` writes global
  pointers instead.
- `-h` lists every flag.

The [setup skill](../skills/goracle-setup/SKILL.md) walks an agent
through the same choices with the developer.

## Changes from TanStack Oracles

The skills port the upstream workflows and keep their decisions: laws need
an authority and the developer's approval, a bug goes red in the oracle
before production changes, and there are no equivalent mutants and no exits.
The differences follow from Go:

- Skill names carry a `goracle-` prefix, so global pointers never collide
  with the TypeScript skills.
- An oracle is a `goracle.Property` in a `*_oracle_test.go` file, run by
  `go test` and judged by `goracle gaps`. Vitest, ESLint, and TypeScript
  steps are replaced by `go vet`, `goracle lint`, and the compiler.
- Pointers resolve through `go list -m`, not `node_modules`.
- Histories and observations must be [data](data.md). The explore skill's
  [problems](../skills/goracle-explore/references/problems.md#data) lists
  the values that catch people.
- The skills name stable fields and flags only. They send the agent to
  `go doc -all github.com/chrisprijic/goracle` and each command's `-h` for the rest,
  and to [goracle gaps](gaps.md) for gap classes.

## Verify the skills

`go test ./skills/...` checks the skills against this checkout: frontmatter,
relative links and anchors, that every command and `goracle gaps` flag they
name exists, that every Go block type-checks, and that the worked oracle
file passes and leaves no gaps under `goracle gaps --fail-on-gaps`. The
installer's tests install into throwaway modules and follow each pointer to
its skill.

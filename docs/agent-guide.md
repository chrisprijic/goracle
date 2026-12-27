# Work with a coding agent

Read this when you start oracle work with a coding agent, or when you install
the oracle skills in a Go module.

The agent workflow lives in seven skills under [`skills/`](../skills). Each is
a `SKILL.md` an agent reads in full and follows. They are upstream's skills,
word for word but for names and what is different in Go.

| Skill | The agent reads it to |
| --- | --- |
| [`goracle-explore`](../skills/goracle-explore/SKILL.md) | explore an area or a whole repository, probe the real API, propose laws, and build a first oracle with the developer |
| [`goracle-design`](../skills/goracle-design/SKILL.md) | write or change an oracle, or change production code a property owns |
| [`goracle-review`](../skills/goracle-review/SKILL.md) | review oracle work |
| [`goracle-evaluate-review`](../skills/goracle-evaluate-review/SKILL.md) | act on review findings and close each bug class |
| [`goracle-explain`](../skills/goracle-explain/SKILL.md) | explain a law question so the developer can decide it |
| [`goracle-visualize`](../skills/goracle-visualize/SKILL.md) | draw a history, a bug, or a law question |
| [`goracle-setup`](../skills/goracle-setup/SKILL.md) | finish setting up a repository: module, lint, instructions, pointers, gap check |

They share a [glossary](glossary.md), a [checklist](oracle-checklist.md) of
requirements cited as ORC-001 to ORC-016, a [guide](guide.md) to techniques,
[model styles](model-styles.md), a page on [what an oracle is](intro.md), and
[instrument cards](instruments/index.md) for hard design questions.

## Start a session

Without installing anything, tell the agent which package to look at and
point it at the explore skill:

> Read `skills/goracle-explore/SKILL.md` in the goracle checkout in
> full and follow it. Explore the `retry` package.

The agent shows what your code does today, explains each promise on an
example, and asks for your approval only after you reply. Nothing is committed
unless you ask.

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

## How the skills follow TanStack Oracles

Agents should work the same way in both languages, so the skills and the docs
they link to are compiled from upstream's. Do not edit them by hand.

1. `upstream.Commit` in [`internal/upstream`](../internal/upstream/upstream.go)
   names the upstream commit.
2. `names` in [`skills.go`](../internal/upstream/skills.go) gives each upstream
   name in Go, such as `` `fixedSeeds` `` as `` `FixedSeeds` ``.
3. [`skills/passages.txt`](../skills/passages.txt) holds each passage that says
   something else in Go, such as how to install the module. An empty one drops
   upstream's, when Go has no such thing.

To change a skill, change one of these and compile:

```sh
go generate ./skills
```

`TestSkillsAreCompiled` compiles them again and fails when a file differs, when
upstream has a file that is missing here, and when upstream no longer has the
text that a passage replaces. A daily job runs it against upstream's `main`.
Run the same comparison with:

```sh
GORACLE_UPSTREAM=main go test -count=1 -run TestSkillsAreCompiled ./skills
```

## Verify the skills

`go test ./skills/...` also checks the skills against this checkout: their
frontmatter, relative links and anchors, that every command and
`goracle gaps` flag they name exists, and that their Go declarations
type-check. The installer's tests install into throwaway modules and follow
each pointer to its skill.

# Evals

Read when: changing a skill, the agent instructions, or a case here, or asking whether a new wording works better than the old one.

Tests show that goracle's code is right. They say nothing about what an agent does after it reads a skill. The evals give an agent a small Go project and a request, and look at what it does.

```sh
go run ./evals <command>
```

| Command | What it does | Needs |
| --- | --- | --- |
| `conformance` | Compares goracle with upstream's own code and recordings. | Node and Git |
| `check` | Loads the cases, compiles their fixtures and tests this command. | Go |
| `calibrate` | Gives each judge replies that it must pass and fail. | A model |
| `run` | Runs the cases on one version of the skills. | A model |
| `compare` | Runs the cases on two versions and shows both side by side. | A model |
| `list` | Lists the cases. | Go |

CI runs the first two on every pull request, as part of `go test ./...`. The ones with a model run on your machine only, through [`claude plugin eval`](https://code.claude.com/docs/en/plugin-evals) and your own Claude Code account. They never upload a report.

## Compare a change

Change a skill, then run its cases on `main` and on your working tree:

```sh
go run ./evals compare -skill explore
```

`-old` and `-new` take any Git revision. Pick cases with `-skill`, `-tag` or `-case 'explore-*'`. `-model haiku` shows whether a smaller model follows the wording too. The table gives the runs that passed each grader:

```text
case          grader               main  working tree
explore-htmx  waits-before-asking  0/3   3/3
```

The command prints where each version's report is. It has every reply and verdict, so read a few replies before you trust a number. Both stay in the temp folder until you delete them.

Three runs of a case are few. Agents vary, so 1/3 against 2/3 says nothing. Raise `-runs`, and look for the same direction in several cases. [Results](results.md) has the runs that decided something.

## Cost

A run of a case is a whole agent session. With Sonnet it is about 20 cents at list price, or 40 when it writes an oracle. `-max-cost` is 5 dollars for each version unless you set it. The runner starts no session above it, but those that already run finish, so a version can cost up to `-j` sessions more. The cases tagged `writes` compile Go, so lower `-j` on a small machine.

## Add a case

| Folder | What it holds |
| --- | --- |
| `cases/<name>` | `prompt.md`, the request, and `case.json`: the skill, tags, fixture, graders, and the tools the agent may use besides reading. |
| `fixtures/<name>` | The Go module that the agent starts with. Its `go.mod` requires goracle, and the command points that at the version under test. |
| `graders/<name>` | One property to look for. |

A grader is one of two kinds:

- **A judge** has a `rubric.md` with what passes and what fails. It also needs `pass.md` and `fail.md`, replies that a model must judge that way, and may have more, such as `fail-options.md`. Run `calibrate` after you change one. By default the judge reads the agent's last message. `grader.json` can point it at a file.
- **A check** has only a `grader.json`, in the [form of the runner](https://code.claude.com/docs/en/plugin-evals#grader-types), such as a line that a command must have printed, or a file that must keep its text. Look for what the work leaves behind, not for the command: `goracle gaps -h` names it too. A check costs nothing and never varies, so prefer it where it fits.

Vary the kind of project as well as the request: a library, a command, a JSON API, templates, a frontend in another language. A skill that only works on a library is not done. The agent cannot read this folder, so a fixture may not explain what the case looks for.

# bug-search

Read this when you run the bug-search benchmark, add a benchmark repo or an answer key, write a repro, or change `cmd/goracle` or `internal/bugsearch`.

`bug-search` measures an oracle against known bugs. A benchmark repo is a library frozen at a cutoff commit. Its private answer key lists bugs in that snapshot and the upstream commits that fixed them. The command runs the oracle on the commit before each fix and counts a bug as caught when a failure it finds is a stable flip: the failure replays on the snapshot and does not replay on the fix.

The Go port follows upstream `packages/bug-search` command for command. The manifests, key format, cache layout, sealing, scoring, judge files and exit codes are the same. Oracles are Go `*_oracle_test.go` files run with `go test`, and repros may be Go programs. See [Deliberate differences](#deliberate-differences).

## Commands

```sh
go run ./cmd/goracle bug-search snapshot NAME... [--force]
go run ./cmd/goracle bug-search verify NAME...
go run ./cmd/goracle bug-search prefix NAME --oracle DIR [--seed N] [--judge claude|cache-only|none] [--placebo] [--quiet] [--timeout-s S]
```

| Command | Result |
| --- | --- |
| `snapshot` | Clones the manifest `url`, archives `cutoff` into `snap/`, runs `setup`, seals the tree and writes `snap.done.json`. `--force` rebuilds a snapshot that exists. |
| `verify` | Checks the answer key. Each repro must exit 1 on the snapshot, 1 on `fix^`, and 0 on `fix`. |
| `prefix` | Reports which of the repo's known bugs the oracle under `--oracle DIR` catches. |

Options shared by all commands:

| Option | Default |
| --- | --- |
| `--bench DIR` | `bench` in the goracle module the binary was built from, located as for `BUG_SEARCH_FRAMEWORK` |
| `--cache DIR` | `BUG_SEARCH_CACHE`, else `$XDG_CACHE_HOME/bug-search`, else `~/.cache/bug-search` |
| `--keys DIR` | `BUG_SEARCH_KEYS`, else `~/.local/share/bug-search/keys` |

`prefix` options:

| Option | Default | Meaning |
| --- | --- | --- |
| `--oracle DIR` | required | The folder to stage into each tree. |
| `--seed N` | random | The exploration seed. Accepts a uint64, or an int64 that is cast to uint64. |
| `--judge` | `none` | How flips are judged. See [Judge](#judge). |
| `--placebo` | off | Also runs each fix's placebo pair (`fix^^`, `fix^`). |
| `--quiet` | off | Prints only the totals. Allowed for `train` repos only. |
| `--timeout-s S` | 60 | The limit for one test, in seconds. |

The parser is strict. An unknown option, a repeated option, or a value that is missing or malformed is an error. A value that starts with `-` must use the `--opt=-x` form. `prefix` checks every argument, the environment knobs, the framework and the oracle folder before it runs anything.

### Exit codes and output

| Exit | When |
| --- | --- |
| 0 | Success, or `--help`. Help goes to stdout. |
| 1 | An error, printed as `bug-search: <message>` on stderr, or a `verify` that has failing rows. |
| 2 | No command, or an unknown command. |

`verify` prints one row per bug in key order:

```text
B1	OK	snap=1 pairs=[(1, 0)]
B2	FAIL	snap=0 pairs=[(1, 0), ('T', 0)]
B3	FAIL	missing <keys>/lib/key/repro/B3.{go,mjs}
OK 1 ok, 2 failing
```

`'T'` is a timeout. An indented or bulleted line that looks like a bug line gets a `WARN` row, because it is not checked.

`prefix` prints one row per bug, then the totals:

```text
B1	CAUGHT	flips=1 judged=0/0 not_on_snapshot=0 still_fail_on_fix=0	B1 | <key line>
B2	missed	flips=0 judged=0/0 not_on_snapshot=1 still_fail_on_fix=0 couldnt_run	B2 | <key line>
oracle catches 1/2 bugs (stable flips, unjudged)
caught B1
```

`couldnt_run` marks a bug where an exploration or a replay did not finish. A bug the key names without a usable fix prints as `unusable <ID>: <reason>`.

## Files

### Bench manifests

`<bench>/<name>/manifest.json` describes one repo. The parser rejects unknown fields, and each error names the file and the field.

| Field | Type | Meaning |
| --- | --- | --- |
| `name` | string | Must match the folder name. |
| `url` | string | The clone URL. |
| `cutoff` | 40-hex sha | The snapshot commit. |
| `split` | `"train"` or `"test"` | `--quiet` is allowed only for `train`. |
| `kind`, `area`, `hint` | string | Descriptive text. |
| `tsx` | boolean | `.mjs` repros load `tsx` from the snapshot's `node_modules`. |
| `setup` | string array | Shell commands run in `snap/` after the archive. |
| `treeSetup` | string array | Shell commands run in each fix tree. |
| `setupTimeoutSec` | positive number | The limit for one setup command. |
| `weak`, `contaminated` | class id array | Flags for bugs, as in the key. |
| `live` | `{"base": sha, "fixes": [id...]}` | Fixes written for bugs that are still present upstream. |

A folder whose manifest fails to load is an error only when a command names it.

### Answer keys

The keys stay outside the repository, at `<keys>/<name>/`:

| Path | Content |
| --- | --- |
| `key/ANSWER-KEY.md` | One line per bug: `<ID> \| ...`, where `<ID>` is a capital letter followed by digits. |
| `key/repro/<ID>.go` or `<ID>.mjs` | The repro for one bug. `.go` is tried first. |
| `live/<ID>.patch` | One live fix, applied in `live.fixes` order on top of `live.base`. |

A key line names its fixes as hex words of 7 to 40 characters. A word counts when it is the prefix of a commit in the clone. A column `weak` or `contaminated`, with an optional `(note)`, flags the bug. The runner merges these flags with the manifest's `weak` and `contaminated` lists, but no command scores flagged bugs apart, as upstream's do not. The key is read as UTF-8 with the BOM removed. Each invalid UTF-8 sequence becomes one U+FFFD, as `TextDecoder` decodes it, and `\r\n` and `\r` become `\n`.

A bug is unusable when no word names a commit, or when every fix is a root commit. `verify` fails it, and `prefix` reports it and does not score it.

### Cache

| Path | Content |
| --- | --- |
| `repos/<name>/full/` | The clone with full history. |
| `repos/<name>/snap/` | The sealed snapshot. |
| `repos/<name>/snap.done.json` | The seal marker: url, cutoff, setup, content hash, file digests, seal id. |
| `locks/<name>.snapshot.lock` | Held while a `snapshot` run works on the repo. |
| `trees/<name>-<hash>/<sha>` | A built tree for one fix or parent, published as a symlink. The hash covers the snapshot path, the `treeSetup` as `JSON.stringify` writes it, and the seal, as upstream computes it. |
| `prefix/<name>/runs/<key>.json` | Cached oracle runs. |
| `prefix/judge/<name>/` | Judge requests, answers and run folders. |
| `prefix/staged/`, `prefix/scratch/` | Temporary oracle copies and scratch modules. |

## Snapshots and sealing

`snapshot` holds a lock file per repo. A second run waits and logs the holder's pid once. A lock whose pid is dead, or that names no pid, is taken over.

The run archives the cutoff into a temporary folder and renames it to `snap/`. Then it runs `setup` at the final path, because installers write absolute paths. Each command runs with `sh -c` in its own process group, so a timeout kills the whole group. A command is done when it exits and its output pipes close, so a background process that keeps them open runs into the limit too. The default limit is 900 seconds, set by `setupTimeoutSec` or `BUG_SEARCH_SETUP_TIMEOUT_SEC`. A `pnpm install` that runs past its limit counts as done, with a warning, when it wrote `node_modules/.modules.yaml` after it started.

After setup, the run hashes every file except those in `node_modules` folders. It makes the tree read-only, then writes `snap.done.json`. A snapshot without the marker is unfinished. A snapshot made from another url, cutoff or setup is refused unless you pass `--force`. A refused run changes nothing.

`verify` and `prefix` check the seal before they score. A changed, added or removed file stops them:

```text
<name>: refusing to score: <detail>; changed: ...; added: ...; removed: ... Rebuild the snapshot with: goracle bug-search snapshot <name> --force
```

The clone fetches a cutoff, fix or live base that is missing, by sha. Live fixes become commits on `refs/bug-search/live`, made with a fixed author and date so the shas are reproducible.

Fix trees are `git archive` outputs plus `treeSetup`. They link the snapshot's dependency folders. A tree build is tried 3 times.

## Repros

`verify` runs each repro with the tree root as its argument and a 20-second limit. Exit 1 means the bug is present, and exit 0 means it is absent. Any other result fails the row.

| Kind | How it runs |
| --- | --- |
| `<ID>.go` | Built as `package main` in the tree's module through `go build -overlay`, at `zz_bugsearch_repro/<ID>/main.go`. The tree stays read-only. A build failure counts as exit 2. The build has its own 300-second limit. A tree without a `go.mod` gets one at the go command's own version, as `go mod init` writes it. |
| `<ID>.mjs` | `node [--import <snap>/node_modules/tsx/dist/esm/index.mjs] --expose-gc <ID>.mjs <root>`, as upstream. |

The repro environment drops `NODE_OPTIONS`, `VITEST*` and `GORACLE_*`, and sets a private `TMPDIR`.

## Oracles

`--oracle DIR` names a folder. Every `*_oracle_test.go` file under it is an oracle, and the other files in the folder are staged with them. A folder that only has JavaScript `*.oracle.property.test.*` files gets an error that points to the upstream runner.

For each run, the runner builds a scratch module. It copies the staged files to their relative paths, symlinks every other entry of the tree, and joins the goracle framework through a generated `go.work`. Then it runs this command once per oracle package:

```sh
go test -json -count=1 -timeout=0 [-run PATTERN] ./PKG
```

The framework is the module at `BUG_SEARCH_FRAMEWORK`, or the module the binary was built from. A tree without a `go.mod` gets one at the go command's own version, as `go mod init` writes it. The `go.work` version is the higher of the tree's and the framework's. When the tree is the framework module, the framework is not added a second time.

Each test has a limit of `--timeout-s` seconds. The clock follows `-json` run events, and a parent's clock restarts when one of its subtests ends. A package with no test end for the limit plus 60 seconds is stopped.

### Evidence contract

The runner sets `GORACLE_EVIDENCE_DIR` and reads the framework's `internal/evidence.Record` files (only `*.json`).

| Run | Environment |
| --- | --- |
| Exploration on `fix^` | `GORACLE_SEED=<seed>`, `GORACLE_RUNS_MULTIPLIER=50` |
| Replay on the snapshot and on `fix` | `GORACLE_REPLAY=<token>`, with `-run` set to `evidence.Pattern(record.Test)` |

A record of kind `violation` is a failure. Its property is `record.Property`, or `record.Test` when that is empty. Its history is the last `counterexample: ` line of `Detail`. Its replay token is the text after ` -case ` on the `replay: ` line. A failure without a token is kept but not replayed, and the bug is marked `couldnt_run`.

A run cannot run when a test passes its limit, a package fails to build or load, a test fails without a violation, or the output does not end the way a finished `go test -json` run does.

### Scoring

For each fix of each bug, the oracle explores `fix^`. Each failure it finds replays on the snapshot and on `fix`. A stable flip fails on the snapshot and passes on the fix. Without a judge, a bug with a stable flip is caught.

`not_on_snapshot` counts found failures that pass on the snapshot. `still_fail_on_fix` counts found failures that still fail on the fix.

`--placebo` repeats this on (`fix^^`, `fix^`). A bug that flips there flips without its fix. A pair is skipped when `fix^` is another fix the key names, or when `fix^` is a root commit.

A run record is cached when it finished, reported, and had no unhandled failure. The cache key is a sha256 of the staged files, the test limit, the seal, the framework id, the tree name, the environment, the package and the test. The framework id hashes `go env GOVERSION`, the framework `go.mod`, and every source and embedded file of every package in the framework module, as upstream hashes all of its built files. Editing the oracle, the framework or the toolchain therefore reruns the jobs.

## Judge

A judge checks that a flip is the bug the key describes. Each bug shows the judge up to 5 flips, one property at a time.

| `--judge` | Behavior |
| --- | --- |
| `none` | Any stable flip counts. |
| `claude` | Runs `claude -p ... --model haiku` on batches of 12, with a 600-second limit per batch. A failed batch is retried once for its unanswered entries. |
| `cache-only` | Uses only answers already in the judge cache. A missing answer counts as unanswered. |

With a judge, a bug is caught when the judge confirms one of its flips. The totals line reports how many requests had no answer.

The cache stores each batch as `judge-in-<id>.json` and `judge-out-<id>.json`. Each entry has a key: a sha256 of the repro path below the run folder (`<name>/repros/<ID>/<file>`), the finding, the first 1,500 code points of the repro, and the sorted candidates. Answers come from every pair whose two files parse. When two pairs answer one key, the newer pair wins.

## Environment

| Variable | Default | Meaning |
| --- | --- | --- |
| `BUG_SEARCH_CACHE` | see `--cache` | Runtime state. |
| `BUG_SEARCH_KEYS` | see `--keys` | The answer keys. |
| `BUG_SEARCH_FRAMEWORK` | the binary's module | The goracle module that oracles import. By default it is the source folder the binary was built from. A binary built with `-trimpath`, or one whose folder is gone, uses its release in the module cache and downloads it with `go mod download` when missing. |
| `BUG_SEARCH_REPRO_PROCS` | no cap | The most repro processes at once. |
| `BUG_SEARCH_SETUP_TIMEOUT_SEC` | 900 | The setup limit when the manifest sets none. |
| `AR_JUDGE_PARALLEL` | 6 | The most judge batches at once. |

Numeric variables must be positive integers written in digits.

`Ctrl-C` and `SIGTERM` kill every child process group, remove the run's lock and scratch folders, and exit 130 or 143 without a message. A second signal exits at once.

## Deliberate differences

| Upstream | Go port |
| --- | --- |
| vitest runs `*.oracle.property.test.ts` files. | `go test` runs `*_oracle_test.go` files in a scratch module. |
| Repros are `.mjs`. | Repros are `.go` or `.mjs`. `.go` is tried first. |
| Exploration scales runs through the vitest config. | Exploration sets `GORACLE_RUNS_MULTIPLIER=50`. |
| Per-test limit from vitest. | Per-test limit from `go test -json` events, plus a stall limit. |
| Starts wherever Node runs. | Runs on Unix systems and refuses to start on others. |

The `bench` directory includes all 70 upstream manifests at revision `ef99779`. The 68 ordinary manifests load without keys. The two with live fixes, `emittery` and `nanostores`, require private patches under `<keys>/<name>/live/`. Treat each setup command as third-party code. Inspect it before running a snapshot.

## Limits

- The JavaScript oracle runner is not ported. Use upstream for `.oracle.property.test.*` files.
- Each oracle package is one `go test` process. One slow package holds its lane until its own limit.
- Replay requires the structured history and token in the violation record. A hand-written campaign without a token cannot prove a flip.
- Unix only. On other systems every command refuses to start, because setup commands run with `sh -c`, a limit kills a whole process group, and trees rely on symlinks and file modes. `tar` and `git` must be present.

## Tests

```sh
go test -count=1 ./internal/bugsearch ./cmd/goracle
```

The end-to-end tests build Git fixtures in temporary folders, with an isolated Git config and fixed commit dates. They do not use the network. The judge tests use a fake `claude` binary and never call a remote judge.

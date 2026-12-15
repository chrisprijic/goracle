# bug-search

Read this when you run the bug-search benchmark, add a benchmark repo or an answer key, write a repro, or change `cmd/goracle` or `internal/bugsearch`.

`bug-search` measures an oracle against known bugs. A benchmark repo is a library frozen at a cutoff commit. Its private answer key lists bugs in that snapshot and the upstream commits that fixed them. The command runs the oracle on the commit before each fix and counts a bug as caught when a failure it finds is a stable flip: the failure replays on the snapshot and does not replay on the fix.

The Go port follows upstream `packages/bug-search` command for command. The manifests, key format, cache paths, sealing, scoring and exit codes are the same, and the judge files have the same format. Oracles are Go `*_oracle_test.go` files run with `go test`, and repros may be Go programs. See [Deliberate differences](#deliberate-differences).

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
| `--bench DIR` | none, required |
| `--cache DIR` | `BUG_SEARCH_CACHE`, else `$XDG_CACHE_HOME/bug-search`, else `~/.cache/bug-search` |
| `--keys DIR` | `BUG_SEARCH_KEYS`, else `~/.local/share/bug-search/keys` |

`--bench` names the folder of repo manifests. goracle ships none. Upstream's 70 are in `packages/bug-search/bench` of a [TanStack/oracles](https://github.com/TanStack/oracles) checkout. A command run without `--bench` stops and says so.

`prefix` options:

| Option | Default | Meaning |
| --- | --- | --- |
| `--oracle DIR` | required | The folder to stage into each tree. |
| `--seed N` | 1 | The exploration seed. Accepts a uint64, or an int64 that is cast to uint64. |
| `--judge` | `claude` | How flips are judged. See [Judge](#judge). |
| `--placebo` | off | Also runs each fix's placebo pair (`fix^^`, `fix^`). |
| `--quiet` | off | Prints only the totals. Allowed for `train` repos only. |
| `--timeout-s S` | 60 | The limit for one test, in seconds. |

The parser is strict. An unknown option, a value on a flag that takes none, or a value that is missing or malformed is an error. A repeated option keeps its last value, as upstream's `node:util` parser does. A value that starts with `-` must use the `--opt=-x` form. `prefix` checks every argument, the environment knobs, the framework and the oracle folder before it runs anything.

### Exit codes and output

| Exit | When |
| --- | --- |
| 0 | Success, or `--help`. Help goes to stdout. |
| 1 | An error, printed as `bug-search: <message>` on stderr, or a `verify` that has failing rows. |
| 2 | No command, or an unknown command. |
| 130, 143 | `SIGINT` or `SIGTERM` stopped the run. Nothing is printed. |

`verify` prints one row per bug in key order:

```text
B1	OK	snap=1 pairs=[(1, 0)]
B2	FAIL	snap=0 pairs=[(1, 0), ('T', 0)]
B3	FAIL	missing <keys>/lib/key/repro/B3.{go,mjs}
FAIL 1 ok, 2 failing
```

`'T'` is a timeout. The last line starts with `OK` only when no row fails. An indented or bulleted line that looks like a bug line gets a `WARN` row, because it is not checked.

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
| `split` | `"train"` or `"test"` | Keep the test split out of any tuning. `--quiet` is allowed only for `train`. |
| `kind` | string | One or two words for the kind of library, such as `parser`. |
| `area` | string | The public API in scope, by package, module and function names. It is written for the workers who search the snapshot, so it describes the code, never the bugs. |
| `hint` | string | How to run code against `<root>`, also written for the workers. |
| `tsx` | boolean | `.mjs` repros load `tsx` from the snapshot's `node_modules`. |
| `setup` | string array | Shell commands that rebuild the snapshot's dependency state. Each runs in order with `sh -c` in `snap/`, and the first failure stops the run. Empty means the snapshot needs nothing. |
| `treeSetup` | string array, optional | Shell commands run in each fix tree before it becomes read-only, with `$SNAP` and `$TREE` set. |
| `setupTimeoutSec` | positive number, optional | Seconds one `setup` or `treeSetup` command may run. |
| `weak`, `contaminated` | class id array | The classes the key marks `weak` or `contaminated`. |
| `live` | `{"base": sha, "fixes": [id...]}`, optional | Fixes written for bugs that are still present upstream. See [Live fixes](#live-fixes). |

A folder whose manifest fails to load is an error only when a command names it.

### Answer keys

The keys stay outside the repository, at `<keys>/<name>/`:

| Path | Content |
| --- | --- |
| `key/ANSWER-KEY.md` | One line per bug: `<ID> \| ...`, where `<ID>` is a capital letter followed by digits. |
| `key/repro/<ID>.go` or `<ID>.mjs` | The repro for one bug. `.go` is tried first. |
| `key/CUTOFF` | The cutoff sha, for readers. No command reads it. |
| `key/SKIPPED.md` | Fixes that could not be reproduced, and why. Optional, and no command reads it. |
| `live/<ID>.patch` | One live fix, applied in `live.fixes` order on top of `live.base`. |

A key line names its fixes as hex words of 7 to 40 characters. A word counts when it is the prefix of a commit in the clone. A column `weak` or `contaminated`, with an optional `(note)`, flags the bug. The runner merges these flags with the manifest's `weak` and `contaminated` lists, but no command scores flagged bugs apart, as upstream's do not. The key is read as UTF-8 with the BOM removed. Each invalid UTF-8 sequence becomes one U+FFFD, as `TextDecoder` decodes it, and `\r\n` and `\r` become `\n`.

When a line names no commit of the clone, `verify` and `prefix` fetch origin once and read its branches too. A failed fetch leaves the local history, with a warning.

A bug is unusable when no word names a commit, or when every fix is a root commit. `verify` fails it, and `prefix` reports it and does not score it.

### Cache

| Path | Content |
| --- | --- |
| `repos/<name>/full/` | The clone with full history. |
| `repos/<name>/snap/` | The sealed snapshot. |
| `repos/<name>/snap.done.json` | The seal marker: url, cutoff, setup, content hash, file digests, seal id. |
| `locks/<name>.snapshot.lock` | Locked with `flock` while a `snapshot` run works on the repo. The file stays. |
| `trees/<name>-<hash>/<sha>` | A built tree for one fix or parent, published as a symlink. The hash covers the snapshot path, the `treeSetup` as `JSON.stringify` writes it, and the seal, as upstream computes it. |
| `prefix/<name>/runs/<key>.json` | Cached oracle runs. |
| `prefix/judge/<name>/` | Judge requests, answers and run folders. |
| `prefix/staged/`, `prefix/scratch/` | Temporary oracle copies and scratch modules. |

## Snapshots and sealing

`snapshot` holds a lock per repo: an exclusive `flock` on `locks/<name>.snapshot.lock`, held on the open file until the run ends. A second run waits, tries again every 100 ms, and logs the holder's pid once, as the holder wrote it in the file. The kernel drops the lock when its run ends or dies, so a dead run never blocks a later one and no run takes over another's lock. The file is never removed, because a run that removed it while another waited could let two runs hold the lock at once.

The run archives the cutoff into a temporary folder and renames it to `snap/`. Then it runs `setup` at the final path, because installers write absolute paths. Each command runs with `sh -c` in its own process group, so a timeout kills the whole group. A command is done when it exits and its output pipes close, so a background process that keeps them open runs into the limit too. The command is reaped as soon as it exits, so a background process that waits for it to be gone can finish. The default limit is 900 seconds, set by `setupTimeoutSec` or `BUG_SEARCH_SETUP_TIMEOUT_SEC`. Setup and test limits round up to whole milliseconds, as upstream's timers do, so a positive limit never becomes no limit. A `pnpm install` that runs past its limit counts as done, with a warning, when it wrote `node_modules/.modules.yaml` after it started.

After setup, the run hashes every file except those in `node_modules` folders. It makes the tree read-only, then writes `snap.done.json`. A snapshot without the marker is unfinished. A snapshot made from another url, cutoff or setup is refused unless you pass `--force`. A refused run changes nothing.

`verify` and `prefix` check the seal before they score. A changed, added or removed file stops them:

```text
<name>: refusing to score: <detail>; changed: ...; added: ...; removed: ... Rebuild the snapshot with: goracle bug-search snapshot <name> --force
```

The clone fetches a cutoff, fix or live base that is missing, by sha. Live fixes become commits on `refs/bug-search/live`, made with a fixed author and date so the shas are reproducible.

Fix trees are `git archive` outputs plus `treeSetup`. They link the snapshot's dependency folders, except that a workspace package points at the tree's own copy. A tree request starts over, up to 3 times, when the snapshot is rebuilt while the tree builds.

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
go test -json -count=1 -timeout=0 -parallel=1 [-run PATTERN] ./PKG
```

`-parallel=1` runs one test body at a time, so two units never keep evidence at once.

The framework is the module at `BUG_SEARCH_FRAMEWORK`, or the module the binary was built from. A tree without a `go.mod` gets one at the go command's own version, as `go mod init` writes it. A staged `go.mod` takes the place of the tree's. The `go.work` version is the higher `go` line of the scratch module and the framework, or the go command's own when neither `go.mod` has one. The runner reads each `go.mod` with `go mod edit -json`, as the go command parses it, comments included. Each `use` path is quoted, so a path may hold spaces. When the tree is the framework module, the framework is not added a second time.

Each test has a limit of `--timeout-s` seconds. The clock follows `-json` run events, and a parent's clock restarts when one of its subtests ends. The runner reads the clock every second and stops a package with a test past its limit. A test that ends past its limit before that read times out the run too, as a vitest test past its limit fails with a timeout. A package with no test end for the limit plus 60 seconds is stopped.

### Evidence contract

The runner sets `GORACLE_EVIDENCE_DIR` and `GORACLE_RUNNING_PREFIX=GORACLE`, and reads the framework's `internal/evidence.Record` files (only `*.json`). An oracle whose `Config` names another prefix fails with the runner's message, so its run cannot stand.

| Run | Environment |
| --- | --- |
| Exploration on `fix^` | `GORACLE_SEED=<seed>`, `GORACLE_RUNS_MULTIPLIER=50` |
| Replay on the snapshot and on `fix` | `GORACLE_SEED`, `GORACLE_PATH`, `GORACLE_PROPERTY` and `GORACLE_UNIT` from `record.Replay`, with `-run` set to `evidence.Pattern(record.Replay.Test)` |
| Replay of a failure with no `record.Replay` | No variable, with `-run` set to `evidence.Pattern(record.Test)` |

A record of kind `violation` is a failure. Its property is `record.Property`, or `record.Test` when that is empty. Its law, history and difference are `record.Law`, `record.History` and `record.Difference`, which holds both sides of the comparison when the violation has them. `record.Replay` is what the failure's Replay line selects: the random unit beside the failing one, at the seed and path of the failing history. A case or fixed history prints no Replay line, so its replay reruns the failing test, as upstream's does. When several tests record the same property and history, they are one failure, in the place of the first and with the record of the last, as upstream keeps it.

A run cannot run when a test passes its limit, a package fails to build or load, a test fails without a violation, its evidence cannot be read, or the output does not end the way a finished `go test -json` run does.

### Scoring

For each fix of each bug, the oracle explores `fix^`. Each failure it finds replays on the snapshot and on `fix`. A stable flip fails on the snapshot and passes on the fix. Without a judge, a bug with a stable flip is caught.

`not_on_snapshot` counts found failures that pass on the snapshot. `still_fail_on_fix` counts found failures that still fail on the fix.

`--placebo` repeats this on (`fix^^`, `fix^`). A bug that flips there flips without its fix. A pair is skipped when `fix^` is another fix the key names, or when `fix^` is a root commit.

A run record is cached when it ended within its limits, reported, and had no unhandled failure. The cache key is a sha256 of the staged files, each by the sha256 of its bytes, the test limit, the seal, the framework id, the go settings the job runs under, the tree name, the environment, the package and the test.

The go settings are the go version that the go command picks for the job's `go.work`, from `go env GOVERSION`, and every setting that `go env -changed` lists in the job's environment. That list covers `GOFLAGS`, `CGO_ENABLED`, `GOOS`, `GOARCH`, `GOEXPERIMENT` and the C compiler settings, whether they come from the environment or from the go env file. Both are read before the cache is consulted. A workspace ignores the `toolchain` line of the framework's own `go.mod`, so that line does not count. Other variables that a test reads do not count, as upstream's key holds only the job's own environment.

The framework id hashes every file of the framework module, except version control folders and nested modules. Which Go files and assets a build compiles or embeds depends on the toolchain and the go settings of each job, so no file is left out. Editing any file of the oracle folder or the framework, changing a go setting, or running under another toolchain therefore reruns the jobs.

## Judge

A judge checks that a flip is the bug the key describes. Each bug shows the judge up to 5 flips, one property at a time, in failure key order. Keys sort as upstream's JavaScript sort does, by UTF-16 code units, so a character above U+FFFF sorts before one from U+E000 to U+FFFF. Go's byte order would put it after.

| `--judge` | Behavior |
| --- | --- |
| `none` | Any stable flip counts. |
| `claude` | Runs `claude -p ... --model haiku` on batches of 12, with a 600-second limit per batch. A failed batch is retried once for its unanswered entries. |
| `cache-only` | Uses only answers already in the judge cache. A missing answer counts as unanswered. |

With a judge, a bug is caught when the judge confirms one of its flips. The totals line reports how many requests had no answer.

The judge reads a request file with the flip's law, property, history and the violation's first line, and the bug's key line as the one candidate. Upstream's request shows expected and actual values instead, which Go evidence records do not carry.

The cache stores each batch as `judge-in-<id>.json` and `judge-out-<id>.json`. Each entry has a key: a sha256 of the repro path below the run folder (`<name>/repros/<ID>/<file>`), the finding, the first 1,500 code points of the repro, and the sorted candidates. Answers come from every pair whose two files parse. When two pairs answer one key, the newer pair wins.

## Environment

| Variable | Default | Meaning |
| --- | --- | --- |
| `BUG_SEARCH_CACHE` | see `--cache` | Runtime state. |
| `BUG_SEARCH_KEYS` | see `--keys` | The answer keys. |
| `BUG_SEARCH_FRAMEWORK` | the binary's module | The goracle module that oracles import. By default it is the source folder the binary was built from, else the binary's release in the module cache (see below). |
| `BUG_SEARCH_REPRO_PROCS` | no cap | The most repro processes at once. |
| `BUG_SEARCH_SETUP_TIMEOUT_SEC` | 900 | The setup limit when the manifest sets none. |
| `AR_JUDGE_PARALLEL` | 6 | The most judge batches at once. |

Numeric variables must be positive integers written in digits.

A binary built with `-trimpath`, or one whose source folder is gone, finds the goracle module in the module cache under the version the binary records. It downloads that version with `go mod download` when missing. This needs a version that a module proxy serves, such as a release installed with `go install github.com/chrisprijic/goracle/cmd/goracle@VERSION`. A local build records `(devel)` or a pseudo-version of the checkout's commit, and a module proxy serves neither `(devel)`, a `+dirty` version, nor a commit that was never pushed. Give such a build the checkout:

```sh
BUG_SEARCH_FRAMEWORK=/path/to/goracle goracle bug-search prefix NAME --oracle DIR --bench BENCH
```

`Ctrl-C` and `SIGTERM` kill every child process group, release the run's lock, remove its scratch folders, a partial clone included, and exit 130 or 143 without a message. The rename of `snap.done.json` into place is the commit point of a snapshot, as the link is for a tree. A stop that comes before it publishes nothing and removes the temporary marker, even when the seal and the marker were written. A stop that comes after it leaves the snapshot published. A second signal exits at once.

## Deliberate differences

| Upstream | Go port |
| --- | --- |
| vitest runs `*.oracle.property.test.ts` files. | `go test` runs `*_oracle_test.go` files in a scratch module. |
| Repros are `.mjs`. | Repros are `.go` or `.mjs`. `.go` is tried first. |
| Exploration scales runs through the vitest config. | Exploration sets `GORACLE_RUNS_MULTIPLIER=50`. |
| Per-test limit from vitest. | Per-test limit from `go test -json` events, read every second, plus a stall limit. A test that ends past its limit times out the run, as in vitest. |
| The run key names the versions of vitest, fast-check and the oracles package, and the files of its build. Staged files enter it as UTF-8 text. | The run key names the go settings each job runs under and every file of the framework module, since the toolchain builds the framework into each test binary under those settings. Staged files enter it by the sha256 of their bytes, so a change to a byte that is not valid UTF-8 counts. |
| Ships its 70 manifests and reads them by default from its own package folder (config.ts lines 10 to 13). | Ships no manifests, so `--bench` is required. Upstream's are read from a TanStack/oracles checkout. |
| Starts wherever Node runs. | Runs on Linux, macOS, the BSDs and illumos, the Unix systems with `flock`, and refuses to start on others. |
| A run creates the snapshot lock file with its pid and removes it at the end. A waiting run takes over a lock whose pid is dead, so two waiters can take over at once and both hold it. | A run holds a `flock` on the lock file, which the kernel drops when the run ends or dies. No run takes over a lock, and the file is never removed. The pid in it only names the holder in the waiting message. |
| A judge request shows expected and actual values. | A judge request shows the law, property, history and violation, so its text, and with it its cache key, usually differs from upstream's. A verdict is shared between the two runners when the fields its key covers match: the repro path below the run folder, the finding, the first 1,500 code points of the repro and the candidates. |

The oracle language of this port is Go, so `prefix` stages only Go oracle files. Every upstream manifest is a JavaScript library whose oracles are `*.oracle.property.test.*` files, so `prefix` cannot score any of them today. Score those with the upstream runner. What works here on upstream's bench:

- `snapshot` builds the 68 manifests without live fixes. The two with live fixes, `emittery` and `nanostores`, also need private patches under `<keys>/<name>/live/`.
- `verify` checks a repo's key when you have the private key, with its `.mjs` repros run by `node` as upstream runs them.
- `prefix` scores Go oracle files against repos whose manifests and keys you add. See [Adding a benchmark repo](#adding-a-benchmark-repo).

The port was checked against upstream's manifests at revision `ef99779`:

```sh
git clone https://github.com/TanStack/oracles
goracle bug-search snapshot NAME --bench oracles/packages/bug-search/bench
```

Treat each setup command as third-party code. Inspect it before running a snapshot.

## Contamination policy

A model that saw a fix in its training data can "find" the bug from memory. The benchmark then measures recall of training data, not bug finding. These rules, upstream's (`packages/bug-search/docs/benchmark.md`), prevent it:

1. **The author-date rule.** A class counts only if the author date of its fix is on or after the model cutoff in force. For the current model generation, that date is **2026-07-01**. Use the author date (`git log -1 --format=%ad <sha>`), not the committer date: a rebase or squash merge can give an old fix a new committer date. The cutoff commit itself must also be dated on or after the model cutoff.
2. **Marking.** A class that breaks the rule, for example a class kept from an older key, is marked `| contaminated (<reason>)` on its key line and listed in the manifest's `contaminated` array. Report results with and without contaminated classes. A new key should have no contaminated classes.
3. **Keys are private, fixes are public.** The answer keys are kept out of this repository (decision by Kyle Mathews, 2026-11-23), but the upstream fixes are public, so a later model can be trained on them. When a new model generation has a later training cutoff, all current keys become contaminated for it. Each new generation therefore needs fresh keys: new cutoffs and new fixes authored after that model's cutoff, built and verified as [Adding a benchmark repo](#adding-a-benchmark-repo) describes. Change the date in rule 1 to the new model cutoff when you build them.

Keep old keys for comparisons with earlier runs, but do not use them to measure a model whose training cutoff is after their fixes.

Across upstream's 70 manifests at `ef99779`, 42 classes are weak and 10 are contaminated. Report scores both with and without these classes. No command splits the score for you.

## Adding a benchmark repo

This is upstream's process (`packages/bug-search/docs/adding-a-benchmark.md`) with this port's commands. A benchmark repo is a snapshot of a library from before a set of real bug fixes, plus an answer key of those fixes. The key must be exact: every class needs a repro that fails before the maintainer's fix and passes after it, under the scorer's exact conditions.

You write `<bench>/<name>/manifest.json` in your bench folder (see [Bench manifests](#bench-manifests)) and, optionally, `<bench>/<name>/NOTES.md` with anything a later reader must know and nothing about the bugs. The key goes in the private keys folder, never in this repository (see [Answer keys](#answer-keys)).

### Safety rules

- Never push, open issues, pull requests or comments upstream, or commit to the upstream repo.
- Never stop processes by name (no `pkill` or `killall`). Stop only a pid you recorded.
- Do not use `rm -rf` with variable paths. Use `mktemp -d` for scratch work.
- Run every repro under a time limit, so a hang ends on its own, for example `perl -e 'alarm 20; exec @ARGV' node ...`. The scorer kills a repro after 20 seconds.

### 1. Clone and choose the cutoff

1. Make a full clone, with history, of the upstream repo.
2. List the commits since the model cutoff in force (see [Contamination policy](#contamination-policy)). Find the behavioral bug fixes. A behavioral fix changes what a caller of the public API observes: a wrong value, a wrong order, a missing or extra event or call, a throw that should not happen, a missing throw, a leak or a hang. Ignore docs, types-only, build, CI, test-only, dependency bumps, refactors, performance changes without a behavior change, and dev tooling. Read the diff of each candidate, not only its subject.
3. Choose a cutoff commit before as many behavioral fixes as possible, usually the parent of the first good fix. Prefer one that leaves at least 8 fixes after it. If the repo cannot give 5 reproducible classes, stop and write `UNSUITABLE.md` with the reason and the fix list.
4. In a monorepo, restrict the benchmark to the packages that have the fixes, and name them in `area`.

### 2. Build the snapshot

Work out `setup` by hand in a scratch extraction (`git -C repo archive <cutoff> | tar -x -C snap`). Record every command you ran, in order, in the manifest's `setup`: `goracle bug-search snapshot <name>` must rebuild your snapshot from a fresh extraction with only these commands. Do not change the snapshot by hand. Write the commands with no machine-specific paths, and let them write only inside the extraction or under `mktemp -d`.

- **A JavaScript library.** Install so that every dependency, `tsx` included, resolves from one root `node_modules`: each fix tree links the snapshot's `node_modules` folders, and `.mjs` repros load `tsx` from the root one.
  - pnpm: `pnpm install --frozen-lockfile --config.node-linker=hoisted --ignore-scripts`. If `tsx` is missing, run `npm pkg set devDependencies.tsx=<version>`, then `pnpm install --no-frozen-lockfile --config.node-linker=hoisted --ignore-scripts`. (`pnpm add -w -D tsx` gives the same lockfile, but in some environments it does not exit after it finishes.)
  - npm with a lockfile: `npm ci --ignore-scripts`, then `npm install -D tsx@<version> --ignore-scripts` if `tsx` is missing.
  - npm without a lockfile: add `--before=<ISO time>`, so that a rebuild resolves the same versions.
  - Pin `tsx` to an exact version. For DOM code, use `happy-dom` or `jsdom` only from the root `node_modules`, set up inside the repro.
- **A Go library.** Dependencies live in the module cache, not the tree, so `setup` can be empty or run `go mod download`.
- **Generated files** that are not in git: generate them in `setup`, stage a copy under `node_modules/`, and copy it into each tree with `treeSetup`, for example `mkdir -p src/schemas && cp -n "$SNAP"/node_modules/.zs-schemas/*.json src/schemas/`. A tree is read-only once built, so a repro cannot copy the files itself.
- If a package imports a sibling workspace package, make sure the import resolves from source or from a build in the snapshot. Prefer repros that import the package source directly.

### 3. Reproduce each fix

For each behavioral fix after the cutoff, write `key/repro/<ID>.go` or `<ID>.mjs`. An ID is one capital letter chosen for the repo plus a number, such as `V1`.

- **Invocation:** see [Repros](#repros). The working directory is `key/repro/` and the tree under test is the one argument. A `.go` repro imports the tree's packages by their module path. An `.mjs` repro imports from `<root>/...` with absolute paths (`pathToFileURL`). Never import from the key folder or from a fixed tree.
- **Exit codes:** 1 when the bug is present (print `BUG: ...` on stdout), 0 when it is absent (print `OK: ...`), and 2 on a setup error. An exit 1 with empty stdout and `Error` on stderr counts as a crash (2), so always print the verdict on stdout. A `.go` repro that does not build on a tree counts as 2 there.
- **Time:** keep each repro under 10 seconds.
- **Determinism:** no wall-clock verdicts. Use fake timers or a controlled clock, and real waits only for a microtask or a settle of 50 ms or less.
- **Public API:** test through the public API, as a caller observes it.
- **Classes:** merge fixes that repair the same caller-visible behavior into one class, and list all of their shas. Split one commit into several classes when it fixes distinct behaviors.
- **Skips:** some fixes cannot be made to fail before and pass after: environment-only bugs, browser behavior you cannot emulate, and code added after the cutoff. Write each one in `key/SKIPPED.md` with the reason.

### 4. Write the key

`key/ANSWER-KEY.md` has a short header, then one line per class:

```text
<ID> | <one-line behavior description> | <smallest case: call -> obs ..., expected ...> | <fix sha(s), 7+ hex chars> | family: <guess>
```

- Put no hex string of 7 or more characters on the line other than the fix shas: every such word is matched against the history.
- `family` is your guess at the bug family: boundary, shapes, obligations, views, invalidation, crosscheck, shadow, hostile-deps, schedules, generations or other.
- Append ` | weak` when the snapshot fails the repro for a different reason than the one the fix addresses, or when the repro checks configuration rather than behavior.
- Append ` | contaminated (<reason>)` to a class that breaks the author-date rule. New keys should have none.
- Copy every `weak` and `contaminated` ID into the manifest, so that reports can show the scores with and without them.

`key/CUTOFF` holds the cutoff sha.

### 5. Verify under the scorer

Run `goracle bug-search snapshot <name>`, then `goracle bug-search verify <name>`. `verify` builds the trees the way the scorer does. A class that fails its row does not stay in the key: fix the repro, or drop the class and record the drop in `SKIPPED.md`.

A repro that passes in a scratch setup can fail in the scorer's trees. Common causes:

- an import that resolves only in the snapshot, for example from a package's own `node_modules` or from a build output;
- a generated file that is in the snapshot but not in the git trees;
- a dependency that a later commit added, so the fix tree needs a package the snapshot does not have;
- a verdict that depends on load or timing, which the 20-second limit and parallel runs expose.

Then rebuild from nothing: run `snapshot` and `verify` again with a new `--cache`. This proves that the manifest alone reproduces the benchmark.

### Live fixes

A bug that is still present upstream has no maintainer fix, so the scorer cannot check a repro against it. To make it a key class, write the fix yourself.

1. Confirm the bug: the documented contract must promise the behavior the repro checks. Drop a behavior that is a design question.
2. Check out the base, usually the upstream HEAD, in a scratch clone. Write the smallest fix that makes the repro pass. Run the library's own tests with its own runner, under a time limit. If the fix breaks a test that asserts the current behavior, the bug is a design question: do not keep it.
3. Write each fix as `<keys>/<name>/live/<ID>.patch`, a `git diff` with `a/` and `b/` prefixes. The patches form a chain: the first applies on the base, and each later one on the result of the one before. Keep the fixes independent, so that every repro still fails on its fix's parent.
4. List them in the manifest's `live` field, in order: `"live": {"base": "<full sha>", "fixes": ["N14", "N15"]}`.
5. Run `goracle bug-search snapshot <name>`. On every run, even when the snapshot is up to date, it fetches the base if the clone lacks it and applies the patches as commits on `refs/bug-search/live`. A manifest with no live fixes has the ref removed. It prints no shas: read them, newest first, with `git -C <cache>/repos/<name>/full log --format='%H %s' refs/bug-search/live`.
6. Write a key line for each class with its live sha, as for any fix.

Every live commit has the author and committer `bug-search <bug-search@invalid>`, the date 2026-11-14T00:00:00Z and the message `live fix <ID>`, and no user or system git configuration takes part. A sha therefore depends only on the base, the patches and their order. A change to a patch changes its sha and the shas of every patch after it: run `snapshot` again and update those key lines.

## Limits

- Each oracle package is one `go test` process. One slow package holds its lane until its own limit.
- Unix systems with `flock` only: Linux, macOS, the BSDs and illumos. On other systems every command refuses to start, because setup commands run with `sh -c`, a limit kills a whole process group, a snapshot run holds a `flock`, and trees rely on symlinks and file modes. `tar` and `git` must be present.

## Tests

```sh
go test -count=1 ./internal/bugsearch ./cmd/goracle
```

The end-to-end tests build Git fixtures in temporary folders, with an isolated Git config and fixed commit dates. They do not use the network. The judge tests use a fake `claude` binary and never call a remote judge.

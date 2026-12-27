# Evidence reuse and the daemon

Read this when you change `internal/reuse`, when a check reuses evidence it should not, or when `goracle gaps --daemon` falls back to a cold run.

Package `internal/reuse` keeps the evidence of mutant runs between checks of one Go package, and runs checks in an optional per-package daemon. The worktrees and clones of a repository on one machine share the evidence, and so do sessions. It ports the store of upstream `evidence.mjs`, the daemon of `daemon.mjs`, and the input rule of `inputs.mjs`. It uses only the standard library.

## API

| Call | Does |
| --- | --- |
| `ReadInputs(ctx context.Context, pkg string, extra []string) (Inputs, error)` | Reads every input listed in [What a fingerprint covers](#what-a-fingerprint-covers). `pkg` is an absolute directory. Each `extra` path is a file or directory tree that the tests read, absolute or relative to `pkg`. |
| `Inputs.Digest` | The fingerprint: a SHA-256 digest of those inputs. |
| `Inputs.All` | The import path of a package that can read every environment variable, or empty. See [Environment variables](#environment-variables). |
| `(Inputs).Ask(names []string)` | Adds the variables that the unmodified tests read to those that count. |
| `(Inputs).With(src []byte) Inputs` | Returns the inputs of the package when `src` replaces one of its Go files. |
| `(Inputs).Variables() string` | Returns a digest of the variables that count and their values. |
| `(Inputs).Covers(names []string) bool` | Reports whether `Variables` holds every variable that a mutant's run read. |
| `(Inputs).Portable(text string) string`, `Local` | `Portable` replaces the checkout's folder in text with a placeholder, and `Local` puts this checkout's folder back. |
| `Open(ctx context.Context, pkg string) (*Store, error)` | Opens the package's store. Once a day it also removes entries no check has used for 14 days. |
| `NewReport(pkg string) (string, error)` | Names a new report directory under the package's state directory. |
| `StatePrefix` | Starts the name of every state directory. Change it here and nowhere else. |
| `(*Store).Get(key string) ([]byte, bool)` | Returns the data stored under `key`. A missing or damaged entry is a miss. |
| `(*Store).Put(key string, data []byte) error` | Stores `data` under `key`, replacing any earlier entry. |
| `Dispatch(ctx context.Context, pkg string, args []string, stdout, stderr io.Writer, cold func() int) int` | Runs the check that `args` asks for in the package's daemon, starting a daemon when none runs, and relays its output to `stdout` and `stderr`. When no daemon can take it, notes why on `stderr` and returns `cold()`. When `ctx` ends, it leaves the daemon, which drops the check. |
| `Stop(pkg string, w io.Writer) error` | Stops the package's daemon and notes what it did on `w`. |
| `ServeIfRequested(run func(ctx context.Context, args []string, stdout, stderr io.Writer) int) bool` | Serves as a daemon when `Dispatch` started this process for that, and reports whether it did. `ctx` ends when the client leaves. |

A key is any string. The caller builds it from the fingerprint, the variables' digest and everything else that decides a run, such as the mutation, the seed, and the test timeout. The store names the entry by the SHA-256 of the key.

`cmd/goracle` uses the API this way:

1. `main` calls `ServeIfRequested(serveGaps)` before it parses flags, and returns when it reports true.
2. `runGaps` claims the run's `--out` directory with `run.pid` and opens its `stream.log`. For `--daemon` it calls `Dispatch` with its own arguments and `--out <dir>`, so the daemon writes where a cold run would, and with the cold check as `cold`. For `--stop-daemon` it calls `Stop`.
3. `serveGaps` parses its flags with its own `flag.FlagSet`, runs the check in the directory the client claimed, writes its summary to the stdout writer and its stream to the stderr writer it gets, and returns the exit code. It must not call `os.Exit`, since the daemon calls it again for the next request. When its `ctx` ends it writes nothing more.
4. The check calls `ReadInputs` once, and `Ask` after the baseline. Then it calls `Get` before each mutant run and `Put` after it, and reads the inputs once more at the end to see that none changed. `--no-store` skips `Open`, `Get`, and `Put`. `--audit-reuse` judges a share of the stored mutants again from fresh runs. A fresh result replaces the stored one, and one that cannot be stored, such as from a run that read an untracked file or variable, deletes it.

`Stop` returns an error only for a stop that did not complete. The command then ends with an internal error, exit code 3, as upstream's does.

## What a fingerprint covers

A fingerprint changes when any of these inputs changes:

- The bytes of the running executable, so new CLI code never reads evidence written by old code.
- `go env -json`, except `GOGCCFLAGS`, which names a new temporary directory on every call. It covers `GOVERSION`, `GOROOT`, `GOFLAGS`, `GOOS`, `GOARCH`, the `CGO_` settings, and the module settings.
- Every file at the top level of the package directory, whatever its kind, and the whole `testdata` tree. A linked worktree's `.git` file is left out, since it names the worktree, and a run that opens it is not stored.
- The source files of each local package that the package or its tests import, as `go list -deps -test` lists them, and the files those packages embed. A local package is one outside `GOROOT` and the module cache: the main module, workspace modules, local `replace` targets, and `vendor`.
- The module path and version of each dependency in the module cache.
- `go.mod`, `go.sum`, and `vendor/modules.txt` of each local module, and `go.work` and `go.work.sum`.
- Each `extra` path.

A missing file is an input, so creating `go.sum` or a declared file changes the fingerprint. A symbolic link counts by its target text and by what it reaches. Files count by their mode and bytes, never by their times, so `touch` or a checkout that rewrites the same text keeps the fingerprint, and `chmod` changes it, as upstream's stat inputs do (oracle-gaps/inputs.mjs lines 170 to 201).

A path inside the repository counts by its place in the repository, so two checkouts with the same files have one fingerprint. A path outside it counts whole.

`ReadInputs` reads every file each time and keeps no memo. On a darwin/arm64 machine it took about 130 ms for `net/http` from GOROOT and 180 ms for `examples/quota`, whose code outside the standard library it also searches for variable names. A check calls it twice.

### Environment variables

A session sets variables that no test reads, such as a session ID. Only a variable that the tests can read counts, and a mutant's key holds its value:

- A variable whose name appears in a string of the code: the package, its tests, and each package they import outside the standard library. This finds a read before the tests start, which Go's test log misses.
- A variable that an unmodified run read, as Go's test log shows. This finds a name that the code builds while it runs.
- `GODEBUG`, `GOGC`, `GOMAXPROCS`, `GOMEMLIMIT`, `GORACE`, `GOROOT`, `GOTRACEBACK`, `TZ` and `ZONEINFO`, which Go reads without a line in the log.
- The variables that name the folders of `os.TempDir`, `os.UserHomeDir`, `os.UserCacheDir` and `os.UserConfigDir`, such as `HOME` and `TMPDIR`. A call before the tests start leaves no line in the log.

`_`, `OLDPWD`, `PWD` and `SHLVL` never count. When a mutant's run reads any other variable, the check does not store its result. The key of an authored mutant also holds the variables that its edit can read, by the same rules.

Every variable counts when the code can read them all without naming them. That is so when it copies the environment (`os.Environ`), starts a program (`os/exec`, `os.StartProcess`, `syscall.ForkExec`), or holds C. The check looks for the names of these functions, so a function of your own named `Environ` or `StartProcess` counts too. A standard library package that imports `os/exec`, such as `go/build`, has the same effect. The check then prints a note that names the package. Worktrees still share results, but two sessions with different variables do not.

## Store

Each package has a store, `<root>/store/<key>`, which every checkout of its repository on the machine shares. The key is that of upstream's `oracle-gaps`: the first 16 hex digits of the SHA-1 of the repository's identity and the package's path in it.

| The repository | Its identity |
| --- | --- |
| Has an `origin` remote | `remote:` and the URL without its protocol, user, port and `.git`, in lower case. An origin that is a folder on the machine has the identity of the repository there. |
| Has no `origin` | `commit:` and its first commit |
| Is not under Git | `path:` and the package's folder, so nothing is shared |

`<root>` is `$GORACLE_GAPS_CACHE` when set. Otherwise it is `oracle-gaps` in `$XDG_CACHE_HOME` or `~/.cache`, and in `%LOCALAPPDATA%` on Windows, as upstream's is. Both tools can use one store folder, since upstream keeps its results in files named `evidence`.

| Path in the store | Holds |
| --- | --- |
| `package` | The repository's identity and the package's path in it, for a person who reads the cache. |
| `entries/<2 hex>/<64 hex>` | One entry per key. |

Earlier versions kept a store per folder in `oracle-gaps/<24 hex>` under Go's `os.UserCacheDir`, which is `~/Library/Caches` on macOS. Nothing reads or removes those now, and you can delete them.

## State directory

Each checkout of a package has a state directory of its own, `$TMPDIR/goracle-gaps-<12 hex>`. The digits come from the user ID and the package directory's real path. Upstream's is `oracle-gaps-<12 hex>`. The prefix differs because one folder can hold both a Go and a TypeScript package. The log of a [background run](gaps.md#running-in-the-background) is in a folder of its own, `goracle-gaps-<digits>`.

| Path in the state directory | Holds |
| --- | --- |
| `package` | The package directory. |
| `out/<time>-<8 hex>` | The report of a check without `--out`. |
| `startup.lock` | The client that can launch a daemon for this package. |
| `daemon.lock` | The daemon's lock, and its process id. |
| `daemon.sock` | The live daemon's socket. |
| `daemon.log` | The daemon's log. A client truncates it before starting a daemon once it passes 1 MiB. |

`<root>/pruned` records when `Open` last removed unused entries.

An entry is a header and the data. The header names the format, the SHA-256 of the key, the SHA-256 of the data, and the data length. `Get` checks all three. A truncated, extended, or altered entry, or another key's entry copied over, is a miss. The caller then computes the run again and `Put` replaces the entry.

`Put` writes a temporary file in the entry's directory and renames it over the entry. A reader sees the old entry or the new one, never part of either. Processes need no lock to share a store. Two writers of one key each write a whole entry, and the last rename wins. Windows refuses a rename over a file that another process has open or is renaming over at the same moment. The write then gives way, and the entry in place stays: it was stored for the same key. The `package` file is written the same way. `Get` updates an entry's modification time at most once a day, and that time is its last use.

## Daemon

One daemon serves one package, through a Unix socket. Packages never share a daemon, a lock, or a store. Two checkouts of a package share its store, and each has its own daemon.

### Start

`Dispatch` connects to `daemon.sock`. If no daemon answers, one client takes `startup.lock` and checks `daemon.lock`. If the daemon lock is free, that client starts the executable with `GORACLE_GAPS_DAEMON=<package>` and its own environment. It holds the startup lock until it connects or gives up. Other clients retry the socket while they wait. This prevents a second process from starting late and taking over after a stop.

The new process runs in its own session and appends its output to `daemon.log`. `ServeIfRequested` takes an exclusive `flock` on `daemon.lock` (`LockFileEx` on Windows). The kernel releases the lock when the daemon dies. The lock holder removes a dead daemon's socket and then listens.

The state directory has mode 0700. Goracle refuses it when another user owns it or when others can enter it. On Unix, a client connects only to a socket this user owns, because a request carries the client's environment.

### Requests

A request carries the client's code identity, package, arguments, environment, and working directory. The daemon runs one request at a time and queues the rest. For each request it:

1. Changes to the client's working directory.
2. Replaces its whole environment with the client's.
3. Points `os.Stdout` and `os.Stderr` at pipes that stream to that client only.
4. Calls `run`, passing the two pipes as its stdout and stderr writers.
5. Restores its streams and sends the exit code.

Variables that one run sets do not reach the next request. A child process that a run leaves running holds the pipe open for at most 2 seconds after `run` returns. Then the daemon closes the pipe, so the child's later output reaches no client. A panic in `run` reaches the client's standard error with exit code 2, and the daemon closes after the reply. A queued request whose client has left is skipped. A running check whose client has left is dropped: the daemon reads the connection after the request, and when the read ends it cancels the check's context, so the check writes nothing more into the run's directory (`daemon.mjs` lines 24 to 28).

### Heartbeat and fallback

The daemon sends a beat every second to each client that waits, whether its request is queued or running. The beat comes from its own goroutine, so a long check keeps its client. A client falls back to a cold run, `cold()`, after the note `goracle gaps: note <why>; this check runs cold` on `stderr`, in these cases:

- No daemon answers within 10 seconds.
- The daemon refuses the request, for example when it cannot enter the working directory.
- The daemon dies during the check. Output it sent before it died stays, and the cold run's output follows.
- The daemon sends nothing for 60 seconds. The note reads `the package's daemon sent nothing for 60 s; this check runs cold`, as upstream's does. Upstream leaves such a daemon to drop the check once it runs again. The Go client kills the daemon and its process group first, since the frozen check would otherwise write into the directory that the cold run now writes. Each test process runs in a process group of its own, so that the daemon can end it with the processes it started. Such a kill misses them, and a test process that never ends runs on until you end it.

When the client is stopped, as by SIGINT, it closes its side of the connection for writing. The daemon then drops the check, unless the check began its ending, whose exit code it still sends. The client waits until that check has ended before it releases `run.pid`, as upstream's client waits for its stop (index.mjs lines 609 to 638).

A daemon whose code differs from the client's answers "other code" and closes. A daemon that is closing answers "closing". In both cases the client waits for the daemon to release its lock, starts a new one, and asks again, at most three times in all.

### Stop and idle exit

`Stop` asks the daemon to stop. The daemon finishes its running check, refuses its queue, closes its socket, and releases its lock. `Stop` returns once the lock is free and notes `stopped the daemon for <package>`. With no daemon, it notes `no daemon runs for <package>` and returns nil.

A daemon also closes after 30 minutes with no request, and when its socket is gone.

## Limits

- The daemon saves little time in Go. `go test` startup is cheap, and the store, which cold runs share, holds the reuse. The daemon mainly queues checks of one package so they run one at a time.
- A fingerprint misses inputs outside its list. A test that reads files outside its package directory and `testdata`, a dependency's data files read at run time, or tools such as the C compiler must be declared through `extra`. A changed GOROOT source file, or an edited module cache with `-modcacherw`, is missed.
- A variable that counts and changes on every run, such as a CI build number, stops reuse.
- A read of a variable before the tests start, or through `syscall.Getenv`, is missed when no string holds the whole name, such as in `os.Getenv("MY_" + "FLAG")`, or when a standard library package other than `os` and `time` makes it. So is one in a test process that ends early, which leaves no log, but such a result is never stored.
- Two checkouts share results only when they run the same executable. `go tool goracle` from the module cache gives both the same one. In goracle's own repository each checkout builds its own, which holds its folder and commit. There, build one executable for both, or build each with `-trimpath -buildvcs=false`.
- Two checkouts share results only while the package's inputs are the same in both: the same files with the same modes. Untracked files at the top level of the package count too.
- A test that depends on where its checkout is, such as on the length of its path, can get another checkout's result.
- A write to the package directory by its own tests changes the fingerprint and loses reuse, never correctness.
- The daemon applies the client's environment and working directory. Other process settings, such as the umask and resource limits, come from the client that started it. Go's default `log` logger keeps the stream it had at startup, so a run's `log` output goes to `daemon.log`.
- The daemon's `run` must not keep state between calls, such as a global `flag.CommandLine`.
- On Windows the daemon can kill only itself when its client gives up on it, not the processes it started.
- Platforms without `flock` or `LockFileEx`, such as Solaris and Plan 9, have no daemon. `Dispatch` runs the check cold.
- A daemon killed with SIGKILL leaves its socket file. The next daemon for that package removes it, and so does a client that killed the daemon.
- The store keeps entries for 14 days after last use. A sweep runs at most once a day, from `Open`.

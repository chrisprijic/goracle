# Evidence reuse and the daemon

Read this when you change `internal/reuse`, when a check reuses evidence it should not, or when `goracle gaps --daemon` falls back to a cold run.

Package `internal/reuse` keeps the evidence of mutant runs between checks of one Go package, and runs checks in an optional per-package daemon. It ports the store of upstream `evidence.mjs`, the daemon of `daemon.mjs`, and the input rule of `inputs.mjs`. It uses only the standard library.

## API

| Call | Does |
| --- | --- |
| `Fingerprint(pkg string, extra []string) (string, error)` | Returns a SHA-256 digest of every input listed in [What a fingerprint covers](#what-a-fingerprint-covers). `pkg` is an absolute directory. Each `extra` path is a file or directory tree that the tests read, absolute or relative to `pkg`. |
| `Open(pkg string) (*Store, error)` | Opens the package's store. Once a day it also removes entries no check has used for 14 days. |
| `(*Store).Get(key string) ([]byte, bool)` | Returns the data stored under `key`. A missing or damaged entry is a miss. |
| `(*Store).Put(key string, data []byte) error` | Stores `data` under `key`, replacing any earlier entry. |
| `Dispatch(ctx context.Context, pkg string, args []string, stdout, stderr io.Writer, cold func() int) int` | Runs the check that `args` asks for in the package's daemon, starting a daemon when none runs, and relays its output to `stdout` and `stderr`. When no daemon can take it, notes why on `stderr` and returns `cold()`. When `ctx` ends, it leaves the daemon, which drops the check. |
| `Stop(pkg string, w io.Writer) error` | Stops the package's daemon and notes what it did on `w`. |
| `ServeIfRequested(run func(ctx context.Context, args []string, stdout, stderr io.Writer) int) bool` | Serves as a daemon when `Dispatch` started this process for that, and reports whether it did. `ctx` ends when the client leaves. |

A key is any string. The caller builds it from the fingerprint and everything else that decides a run, such as the mutation, the seed, and the test timeout. The store names the entry by the SHA-256 of the key.

`cmd/goracle` uses the API this way:

1. `main` calls `ServeIfRequested(serveGaps)` before it parses flags, and returns when it reports true.
2. `runGaps` claims the run's `--out` directory with `run.pid` and opens its `stream.log`. For `--daemon` it calls `Dispatch` with its own arguments and `--out <dir>`, so the daemon writes where a cold run would, and with the cold check as `cold`. For `--stop-daemon` it calls `Stop`.
3. `serveGaps` parses its flags with its own `flag.FlagSet`, runs the check in the directory the client claimed, writes its summary to the stdout writer and its stream to the stderr writer it gets, and returns the exit code. It must not call `os.Exit`, since the daemon calls it again for the next request. When its `ctx` ends it writes nothing more.
4. The check calls `Fingerprint` once, then `Get` before each mutant run and `Put` after it. `--no-store` skips `Open`, `Get`, and `Put`. `--audit-reuse` judges a share of the stored mutants again from fresh runs. A fresh result replaces the stored one, and one that cannot be stored, such as from a run that read an untracked file, deletes it.

`Stop` returns an error only for a stop that did not complete. The command then ends with an internal error, exit code 3, as upstream's does.

## What a fingerprint covers

A fingerprint changes when any of these inputs changes:

- The bytes of the running executable, so new CLI code never reads evidence written by old code.
- `go env -json`, except `GOGCCFLAGS`, which names a new temporary directory on every call. It covers `GOVERSION`, `GOROOT`, `GOFLAGS`, `GOOS`, `GOARCH`, the `CGO_` settings, and the module settings.
- Every process environment variable, except `_`, `OLDPWD`, `PWD`, and `SHLVL`.
- Every file at the top level of the package directory, whatever its kind, and the whole `testdata` tree.
- The source files of each local package that the package or its tests import, as `go list -deps -test` lists them, and the files those packages embed. A local package is one outside `GOROOT` and the module cache: the main module, workspace modules, local `replace` targets, and `vendor`.
- The module path and version of each dependency in the module cache.
- `go.mod`, `go.sum`, and `vendor/modules.txt` of each local module, and `go.work` and `go.work.sum`.
- Each `extra` path.

A missing file is an input, so creating `go.sum` or a declared file changes the fingerprint. A symbolic link counts by its target text and by what it reaches. Files count by their mode and bytes, never by their times, so `touch` or a checkout that rewrites the same text keeps the fingerprint, and `chmod` changes it, as upstream's stat inputs do (oracle-gaps/inputs.mjs lines 170 to 201).

`Fingerprint` reads every file each time and keeps no memo. On `net/http` from GOROOT it took about 120 ms on a darwin/arm64 machine, most of it in `go list` and `go env`.

## Store

Each package has a state directory, `<root>/<key>`. The key is the first 24 hex digits of the SHA-256 of the package directory's real path. `<root>` is `$GORACLE_GAPS_CACHE` when set, else `oracle-gaps` under `os.UserCacheDir`.

| Path in the state directory | Holds |
| --- | --- |
| `package` | The package directory, for a person who reads the cache. |
| `entries/<2 hex>/<64 hex>` | One entry per key. |
| `startup.lock` | The client that can launch a daemon for this package. |
| `daemon.lock` | The daemon's lock, and its process id. |
| `daemon.addr` | The socket path of the live daemon. |
| `daemon.log` | The daemon's log. A client truncates it before starting a daemon once it passes 1 MiB. |

`<root>/pruned` records when `Open` last removed unused entries.

An entry is a header and the data. The header names the format, the SHA-256 of the key, the SHA-256 of the data, and the data length. `Get` checks all three. A truncated, extended, or altered entry, or another key's entry copied over, is a miss. The caller then computes the run again and `Put` replaces the entry.

`Put` writes a temporary file in the entry's directory and renames it over the entry. A reader sees the old entry or the new one, never part of either. Processes need no lock to share a store. Two writers of one key each write a whole entry, and the last rename wins. Windows refuses a rename over a file that another process has open or is renaming over at the same moment. The write then gives way, and the entry in place stays: it was stored for the same key. The package file and `daemon.addr` are written the same way. `Get` updates an entry's modification time at most once a day, and that time is its last use.

## Daemon

One daemon serves one package, through a Unix socket. Packages never share a daemon, a lock, or a store.

### Start

`Dispatch` reads `daemon.addr` and connects to that socket. If no daemon answers, one client takes `startup.lock` and checks `daemon.lock`. If the daemon lock is free, that client starts the executable with `GORACLE_GAPS_DAEMON=<package>` and its own environment. It holds the startup lock until it connects or gives up. Other clients retry the socket while they wait. This prevents a second process from starting late and taking over after a stop.

The new process runs in its own session and appends its output to `daemon.log`. `ServeIfRequested` takes an exclusive `flock` on `daemon.lock` (`LockFileEx` on Windows). The kernel releases the lock when the daemon dies. The lock holder removes a dead daemon's socket, listens, and then writes `daemon.addr`.

Sockets live in `$TMPDIR/oracle-gaps-<uid>`, a directory the daemon creates with mode 0700. The daemon refuses that directory when another user owns it or when others can enter it. On Unix, a client connects only to a socket this user owns, because a request carries the client's environment.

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

`Stop` asks the daemon to stop. The daemon finishes its running check, refuses its queue, closes its socket, removes `daemon.addr`, and releases its lock. `Stop` returns once the lock is free and notes `stopped the daemon for <package>`. With no daemon, it notes `no daemon runs for <package>` and returns nil.

A daemon also closes after 30 minutes with no request, and when its socket or `daemon.addr` is gone.

## Limits

- The daemon saves little time in Go. `go test` startup is cheap, and the store, which cold runs share, holds the reuse. The daemon mainly queues checks of one package so they run one at a time.
- A fingerprint misses inputs outside its list. A test that reads files outside its package directory and `testdata`, a dependency's data files read at run time, or tools such as the C compiler must be declared through `extra`. A changed GOROOT source file, or an edited module cache with `-modcacherw`, is missed.
- Any change to an environment variable invalidates every entry. A variable that changes on every run, such as a CI build number, stops reuse.
- A write to the package directory by its own tests changes the fingerprint and loses reuse, never correctness.
- The daemon applies the client's environment and working directory. Other process settings, such as the umask and resource limits, come from the client that started it. Go's default `log` logger keeps the stream it had at startup, so a run's `log` output goes to `daemon.log`.
- The daemon's `run` must not keep state between calls, such as a global `flag.CommandLine`.
- On Windows the daemon can kill only itself when its client gives up on it, not the processes it started.
- Platforms without `flock` or `LockFileEx`, such as Solaris and Plan 9, have no daemon. `Dispatch` runs the check cold.
- A daemon killed with SIGKILL leaves its socket file. The next daemon for that package removes it, and so does a client that killed the daemon.
- The store keeps entries for 14 days after last use. A sweep runs at most once a day, from `Open`.

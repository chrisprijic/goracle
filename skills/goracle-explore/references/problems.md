# Problems you may hit

Open this file when one of these happens. Each entry says what to do, and
what to tell the developer.

## Module setup

**The repository's `go` line is older than the module needs.** The
`go` line in `github.com/chrisprijic/goracle`'s `go.mod` is the minimum. Raising the
repository's own `go` line is the developer's decision: tell them what it
changes, and do not raise it until they agree.

**`go get` cannot find `github.com/chrisprijic/goracle`.** The module is used from a
local checkout. Point the module at it first, as
`go mod edit -replace github.com/chrisprijic/goracle=../goracle` with the
checkout's path, then `go get`. Tell the developer that `go.mod` now points at
a local path that must change before the work is shared.

**A vendored repository.** With a `vendor/` directory, run `go mod vendor`
after adding the requirement, or the build ignores it. Say so in one line.
Run goracle commands with `GOFLAGS=-mod=readonly`, since `vendor/` holds
only the packages the code imports.

**A workspace (`go.work`).** Add the requirement to the module that holds the
code you test, and run commands from that module's directory.

## Probes

**The probe needs only the exported API.** Make a scratch module next to
nothing: `mktemp -d`, then `go mod init probe`, a `replace` from the
repository's module path to the repository directory, and `go get` that
path. Write `main.go` and `go run .`.

**The probe needs unexported code, or the package is `internal/`.** A
scratch module cannot import it. Write the probe as a `_test.go` file in the
scratch directory and add it to the package through an overlay, so the
repository stays unchanged:

```sh
P=$(mktemp -d)
printf '{"Replace":{"%s/zz_probe_test.go":"%s/probe_test.go"}}' "$PKG_DIR" "$P" > "$P/overlay.json"
go test -overlay "$P/overlay.json" -run '^TestProbe$' -v -count=1 "$PKG_DIR"
```

A finding that only an unexported call shows may be unreachable: reproduce
it through the exported API before you present it.

**Build tags or cgo.** Run the probe with the tags and `CGO_ENABLED` the
repository's own tests use (look in its `Makefile` or CI config).

**A probe needs a value from the repository's test helpers.** Test helpers
in `_test.go` files are not importable. Copy the few lines you need into the
probe, and say so.

## Data

Every history and observation must be data: the rules are in
[data](../../../docs/data.md). Two values are equal when their encodings
match. These catch people:

| Value | What happens | Do instead |
| --- | --- | --- |
| a nonzero `time.Time`, such as `time.Now()` | not data, even after `Round(0)` or `UTC()` | observe `t.UnixNano()` for an instant, or a duration measured inside `goracle.UseClock` |
| a func, a channel, a complex number | never data | observe what the contract says it produces |
| a struct with set unexported fields | not data | observe exported fields or getters |
| `-0` against `0` | different values | the model returns the sign the contract promises |
| a nil slice or map against an empty one | different values | the model returns what the contract returns |
| an `error` | compared by its internal structure, which the contract rarely promises | observe what the contract promises: a sentinel's name via `errors.Is`, a typed error's fields via `errors.As` |

Normalize only a difference the contract does not promise, and say which one
in the oracle's prose.

## Runs

**The oracle file fails before any history runs** (a build error, a
validation error such as a missing `Owns`, or a generator that panics). The
gap check refuses with the error. Fix the oracle file and run again. This is
the oracle's own setup, not a finding: say so in a line.

**A pass that did not run.** `go test` caches passing results. Run with
`-count=1`, and check that the property's subtests appear in `-v` output.

**`go test` runs the oracles twice as slow under `-race`.** Keep `-race` in
the repository's gate, and lower `Runs` only with a stated reason.

**The driver starts goroutines.** Join them before the driver returns, and
call the recorder from one goroutine. A leaked goroutine can record into the
next history, which shows up as `indeterminate` gaps.

**A mutant hangs.** A mutant that loops forever shows as `timeout`. That is a
known CLI limitation: report it, and add no driver timeout for it.

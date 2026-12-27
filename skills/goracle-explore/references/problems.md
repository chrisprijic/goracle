# Problems you may hit

Open this file when one of these happens. Each entry says what to do, and
what to tell the developer.

## Installs

**The repository's `go` line is older than the module needs.** `go get` would
raise it. This is the developer's decision. Tell them that the oracle needs
the `go` line in `github.com/chrisprijic/goracle`'s own `go.mod`, and that
raising theirs changes the language version and the toolchain for the whole
module. Offer to raise it and then run their suite, to show whether it still
passes. Do not raise it until they agree.

**The repository vendors its dependencies.** Run `go mod vendor`
(`go work vendor` in a workspace) after `go get`, or the build ignores the new module. `vendor/` holds only the
packages that the code imports, so run every goracle command with
`GOFLAGS=-mod=readonly`. Tell the developer this in one line as you install.

**The repository is a workspace** (`go.work`). Add the module to the `go.mod`
of the module that holds the code, and run the commands from its directory.

**An install fails.** Show the error in a line or two, say what you think
caused it, and ask before you try anything that changes more than the
packages the oracle needs. Once the install works, go on from where you
were: the findings and the approved laws still stand, so do not probe or
propose again.

**Lint.** `goracle lint` comes when the repository's setup is
finished. If the
repository's own lint already covers the oracle file's folder, run it on
the file, as `goracle-design` says.

**Lint autofix changes what an oracle observes.** An autofix can rewrite code
in ways that change behavior (for example a `defer` in a loop into a call at the end of
its body). Review each autofix in an oracle file before
you run it, and undo any that changes what the driver observes.

**The repository's lint picks up the oracle file.** If its lint (`golangci-lint`,
`staticcheck`) now fails on the oracle file, tell the
developer in one line. Leaving it out of that lint is part of finishing
the setup. Do not change their lint config in a first session.

## Runs

**The oracle file fails before any test runs** (a build error, a missing
`Owns`, a generator that panics while it is built). The gap check reports
the file as failing, with the error but no law. Fix the oracle file, and
run the gap check again. This is the oracle's own setup, not a finding: say
so in a line.

**The gap check runs out of memory** on a very large oracle suite (thousands
of tests), and the system kills it. Run it again with `--contexts 2`. Keep
every test and history: do not shrink the oracle to make it fit.

**A build tag or cgo.** An oracle file that the active build leaves out passes
by not running. Run the gap check with the `GOFLAGS=-tags=…` and `CGO_ENABLED`
that the repository's own tests use (look in its `Makefile` or CI config).

## Probes

**The code is in an `internal/` package, or unexported.** A scratch module
cannot import it. Write the probe as a test file in the scratch directory, and
add it to the package through an overlay, so the repository stays unchanged:

```sh
P=$(mktemp -d)
printf '{"Replace":{"%s/zz_probe_test.go":"%s/probe_test.go"}}' "$PKG_DIR" "$P" > "$P/overlay.json"
go test -overlay "$P/overlay.json" -run '^TestProbe$' -v -count=1 "$PKG_DIR"
```

**The scratch module cannot find the code.** In the scratch directory, run
`go mod init probe`, `go mod edit -replace <module path>=<repo>`, and
`go get <module path>`. Do not change the repository's `go.mod`.

**A probe needs a helper from the repository's tests.** A `_test.go` file
cannot be imported. Copy the lines you need unchanged into the probe, and tell
the developer that you did.

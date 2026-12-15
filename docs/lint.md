# Linting oracle files

Read this when you run `goracle lint`, when a report names an `oracle/` rule, when you add a probe to production code, or when you change `internal/oraclelint`.

`goracle lint` reports the shortcuts that let an oracle pass without enforcing its law. It ports the nine rules of `@tanstack/eslint-plugin-oracles` to Go. It reads source with `go/parser`, does no type checking, and needs neither a build nor anything outside the standard library. It resolves names across the files of a package, and into the other packages of the same module, which it finds through the nearest `go.mod`.

## Running it

```sh
go run ./cmd/goracle lint ./...
go run github.com/chrisprijic/goracle/cmd/goracle lint -config recommended ./internal/...
go run ./cmd/goracle lint -json ./examples/quota
go run ./cmd/goracle lint -rules -config production
```

Each argument is a directory, a tree written `dir/...`, or a Go file. A tree walk skips `testdata`, `vendor`, and directories whose names start with `.` or `_`. A file argument limits the reports to that file, but the linter still reads the whole package so that helpers in other files resolve. With no argument the linter reads `./...`.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-config` | `strict` | The rule set: `recommended`, `production`, or `strict`. |
| `-env-prefix` | `GORACLE` | The prefix of the replay variables, as `goracle.Configure` sets it. |
| `-json` | off | Print the reports as a JSON array of objects with `file`, `line`, `column`, `rule`, `id`, and `message`. With no reports it prints `[]`. |
| `-rules` | off | Print the rules of the config and exit. |

The command exits with 0 when there are no reports or for `-h`, 1 when there are reports, and 2 for an unknown flag or config, a missing path, or a file that does not parse. A text report has the form `file:line:column: oracle/rule (id): message`. Paths are relative to the working directory, or absolute for files outside it. The `id` names the message within its rule and stays stable across wording changes.

Go programs can run the same check through package `github.com/chrisprijic/goracle/lint`.

## File roles

Each file has one or more roles, and a config reads only the roles it lists.

- An oracle file declares a `goracle.Property` composite literal, or is a test file named `oracle_test.go` or `*_oracle_test.go`.
- A production file is any `.go` file that is not a test file.
- A test file is any `_test.go` file.

The framework's own package tests the machinery, so its files are never oracle files. Until the runner in `next/` replaces the root package, lint reads an import of `github.com/chrisprijic/goracle/next` as the framework, counts `goracle.Run(t, p)` as a registration of `p`, and treats `next/` as the framework's own package. Rules that name an old type, such as `GeneratedHistories` or `goracle.Probe`, do not see the new runner's `Generated` or `probe.Report`.

## Configs

| Config | Files | Rules |
| --- | --- | --- |
| `recommended` | Oracle files | All rules except `probe-form` |
| `production` | Production files | `no-oracle-disable`, `probe-form` |
| `strict` | All files | All nine rules |

Each rule also has a scope. In `strict`, `probe-form` reads production files only, `no-oracle-disable` reads every file, and the other rules read oracle files only.

The ESLint `recommended` config sets `noInlineConfig` for oracle files. Go linters have no shared switch like that, so `no-oracle-disable` reports the directives that would silence an oracle check instead.

## Rules

| Rule | Reports | Message ids |
| --- | --- | --- |
| `oracle/law-block` | An oracle file that declares a property but has no law block, a law block without a contract, or a contract line that calls an assertion or test helper. | `missingLawBlock`, `missingContract`, `contractNotPublic` |
| `oracle/owns` | A property without an `Owns` list, an empty list, or an entry that `ownership.Validate` would refuse. | `missingOwns`, `emptyOwns`, `unknownOwner` |
| `oracle/no-disabled` | A test that stops enforcing its law: a skip, a condition around a registration, a run with at most one generated history, a private replay variable, a build constraint, or a `TestMain` that may not call `m.Run`. | `skip`, `guarded`, `alias`, `singleRun`, `replayVariable`, `buildConstraint`, `testMain` |
| `oracle/no-unit-test` | A test in an oracle file that does not register an oracle property. | `unitTest`, `emptyTest`, `importedRegistration`, `incompleteProperty` |
| `oracle/no-oracle-disable` | A directive comment that would silence an oracle check. | `oracleDisable` |
| `oracle/oracle-property-only` | A raw property campaign, a raw fuzz target, or a history checked outside its property's campaign. | `rawCampaign`, `rawFuzz`, `rawEvaluate` |
| `oracle/pure-model` | A model, check, generator, or other pure part of a property that reads a clock, a timer, or ambient randomness. | `impure` |
| `oracle/probe-form` | A call to `goracle.Probe` in production code that is not in the probe form. | `probeForm` |
| `oracle/replayable-seed` | A seed that the replay variables cannot select, or code that sets a replay variable. | `ambientSeed`, `sharedWrite` |

### law-block

The rule reads oracle files that declare a property. The law block is the comment group above `package`. Without one, the linter takes the first comment group before the first declaration that holds more than directives such as `//go:build`. The contract is either a fenced code block or, in `//` comments, a run of tab-indented lines that `gofmt` renders as code, with at least one line containing `// →`.

```go
// This oracle owns quota.go#Quota.Spend.
//
//	q := quota.New(10)
//	q.Spend(4) // → true, 6 left
//
// Laws: a spend never takes the balance below zero.
package quota_test
```

A contract line may not call `Error`, `Errorf`, `Fatal`, `Fatalf`, `Fail`, `FailNow`, `Skip`, `Skipf`, `Log`, or `Logf` on `t`, `tb`, `b`, or `f`. It may not call `assert` or `require`, `Observe`, `Reach`, or `RunOne`, `reflect.DeepEqual`, `cmp.Diff`, `cmp.Equal`, or anything in the `oracles` package.

### owns

The entry forms are the ones [static ownership](ownership.md) accepts.

| Entry | Accepted when |
| --- | --- |
| `quota.go` | `quota.go` is a production file of the package directory that this platform builds. |
| `quota.go#New` | The file also declares a function `New`. |
| `quota.go#Quota.Spend` | The file also declares a method `Spend` on `Quota`, generic or not. |
| `quota.go#limit` | The file also declares a package variable or constant `limit`. `init` names the file's `init` functions. |

A type is not a unit, so `quota.go#Quota` is refused, and so is the blank name. The linter reads the list through parentheses, variables and constants in any file of the package or of a module package, `append`, `slices.Concat`, and `slices.Clone`. A list built any other way, such as by a function call, may hold entries the linter cannot see, so it is not reported as missing or empty.

### no-disabled

- `skip` reports `t.Skip`, `t.Skipf`, and `t.SkipNow` in an oracle file, including a skip inside a helper in another file.
- `guarded` reports a property registration inside `if`, `switch`, or `select`, or after a statement that can return or exit early. A registration inside a guarded helper in another file is reported at the call.
- `alias` reports `p.Run`, `p.Fuzz`, or `t.Skip` passed as a value, because the linter cannot follow it.
- `singleRun` reports a property with `GeneratedHistories.Arbitrary` whose `Runs` is 0 or 1.
- `replayVariable` reports `os.Getenv`, `os.LookupEnv`, or `syscall.Getenv` of a name ending in `_SEED`, `_PATH`, `_PROPERTY`, `_UNIT`, `_REPLAY`, or `_RUNS` that is not a shared variable. The shared variables are `GORACLE_SEED`, `GORACLE_PATH`, `GORACLE_PROPERTY`, `GORACLE_UNIT`, and `GORACLE_REPLAY`, with `-env-prefix` replacing `GORACLE` in all but the last.
- `buildConstraint` reports a `//go:build` or `// +build` line on an oracle file.
- `testMain` reports an oracle file whose package has a `TestMain` that calls `m.Run` only under a condition, or never.

### no-unit-test

A `Test` or `Fuzz` function in an oracle file may register properties with `p.Run(t)` or `p.Fuzz(f)`, declare properties, call `t.Parallel` or `t.Helper`, branch or loop around those statements, run subtests, and call helpers whose bodies keep to the same statements. A skip is allowed here because `no-disabled` reports it. A helper in the same file is judged where its subtests are written.

- `unitTest` reports a test or subtest that does anything else, a call that hands a test function to a helper in another file, a `Benchmark` function, and an `Example` with an `// Output:` comment.
- `emptyTest` reports a test or subtest that registers nothing.
- `importedRegistration` reports a call to a helper in another file or a module package that registers a property declared there.
- `incompleteProperty` reports a registration of a property whose literal the linter cannot find, or whose literal lacks a complete plan. Supply `Resolve` or pair `Driver` with `Model`, `ModelWithTrace` or `Relation`. The purity check follows `Relation` the same way it follows `Check`.

### no-oracle-disable

The rule reports `//nolint` with no list, `//nolint:all`, a `//nolint:` list with a name that starts with `oracle`, and a `//lint:ignore` or `//lint:file-ignore` whose checks start with `oracle`. Names compare without case.

### oracle-property-only

- `rawCampaign` reports `quick.Check` and `quick.CheckEqual` from `testing/quick`, `rapid.Check`, `rapid.MakeCheck`, and `rapid.MakeFuzz` from `pgregory.net/rapid`, the `prop.ForAll` family from `github.com/leanovate/gopter/prop`, and `goracle.RunCampaign`.
- `rawFuzz` reports `f.Fuzz` on a `*testing.F`. Use `Property.Fuzz(f)`.
- `rawEvaluate` reports `p.RunOne` on a property. Add the input to `Enumerated` or, for a generated property, add a named regression to `Fixed`.

### pure-model

The rule checks `Model`, `ModelWithTrace`, `Check`, `Relation`, `Reached` and `Predict` on `Property`. On `GeneratedHistories` it checks `Arbitrary`, `Accepts` and `Shrink`. It also checks `Plan.Model`, `ConstructedHistory.Build` and `Calibration.Corrupt`. The `Driver` may read anything.

A pure part may not call `time.Now`, `time.Since`, `time.Until`, `time.Sleep`, `time.After`, `time.AfterFunc`, `time.Tick`, `time.NewTicker`, or `time.NewTimer`. It may not call a top-level function of `math/rand` or `math/rand/v2` other than the constructors such as `New`, `NewSource`, and `NewPCG`, or anything in `crypto/rand`. So a generator built from a fixed seed, such as `rand.New(rand.NewPCG(1, 2))`, is allowed. The rule follows calls into functions of the package and of module packages, and the report names the function the read happens in.

### probe-form

The probe form is one expression statement.

```go
goracle.Probe(ctx, "quota#exhausted", remaining == 0)
```

The name is a string literal of the form `package#state`, where the package part matches `[a-z][a-z0-9_]*` and the state part matches `[a-zA-Z][a-zA-Z0-9.-]*`. The context must be able to carry an oracle run, so `context.Background()` and `context.TODO()` are reported. The context and the condition may not contain a function literal, a channel receive, `new`, `make`, `append`, or `&T{}`, because those cost work in production when no oracle runs. Any other use of `goracle.Probe` is reported, including a function value and a deferred or `go` call. Go needs no guard around the call, since `Probe` returns at once when the context carries no oracle run.

### replayable-seed

- `ambientSeed` reports an entry of `GeneratedHistories.FixedSeeds`, or the argument of `goracle.FixedSeed`, computed from a clock or ambient randomness, directly or through a helper. Use a number literal or a constant. `Property.Run` adds a fresh seed of its own and logs it.
- `sharedWrite` reports `os.Setenv`, `os.Unsetenv`, or `Setenv` on a test value that sets a shared variable or `GORACLE_RUNS_MULTIPLIER`.

## Differences from the ESLint plugin

These upstream reports have no Go counterpart.

- `.only` does not exist in `go test`.
- The run multiplier is applied by the framework, so a literal `Runs` needs no check.
- ESLint settings, unknown test sources, and legacy import paths are ESLint or JavaScript concepts.
- `Property.Run` selects a replay on its own, so there are no replay helpers to exempt from `guarded`.

These Go reports are new: build constraints, `TestMain`, method values, benchmarks and examples with output, `f.Fuzz`, and private replay variable names.

## Limits

The linter reads syntax, so it misses what only types or execution show.

- Method calls are not followed. A pure part that calls a method that reads the clock is not reported, and a registration through a method of a wrapper type is not seen as one.
- A property reached through a range variable, a map, a parameter, or a function result is not seen as a property literal. Its registration is reported as `incompleteProperty`.
- Packages outside the module are not read, so a helper in another module that reads the clock or registers tests is invisible.
- Map iteration order and goroutine scheduling in a pure part are not detected.
- `Resolve` is not checked for purity, because it builds the plan from the driver's side.
- A file name suffix such as `_linux.go` is not reported as a build constraint. `owns` does refuse an entry that names a file this platform does not build, so its result can differ by platform, as `ownership.Validate` does.
- A `var` without an initializer is opaque, so an `Owns` list held in one is not reported as empty.
- The package part of a probe name is not checked against the package clause.
- Test frameworks that register specs at package level, such as Ginkgo, are not recognized.

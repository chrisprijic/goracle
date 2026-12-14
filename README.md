# goracle

goracle is an independent, Go-native port of [TanStack Oracles](https://github.com/TanStack/oracles/tree/ef99779e3cee77c93fa87e4792f38e0084d294ac) for model-based testing.

Generate sequences of calls and compare your implementation with a reference model. When they disagree, goracle shrinks the failing sequence so you can replay it with `go test`. Use `goracle gaps` to inject faults one at a time and see which ones your tests miss.

The [port guide](docs/port.md) maps upstream features to their Go equivalents and explains where the runtimes differ.

To reuse a [pbt](https://github.com/ymotongpoo/pbt) generator, set `Property.Histories` to `goracle.DiscoveryHistories[H]` with `Arbitrary` and `Runs` and call `Run(t)`. The [first zero example](histories_example_test.go) checks a search against `slices.Index`. Run it with `go test -count=1 -v -run '^TestFirstZero$' .`. To keep a failure as a regression, add the reported history to [`DiscoveryHistories.Fixed`](docs/reference.md#pbt-discovery).

## Install the CLI

```sh
go install github.com/chrisprijic/goracle/cmd/goracle@latest
goracle --help
```

| Command | Use it to |
| --- | --- |
| [goracle gaps](docs/gaps.md) | Test which injected changes your checks catch. |
| [goracle replay](docs/reference.md#replay-and-fuzzing) | Reproduce one history. |
| [goracle lint](docs/lint.md) | Find shortcuts in oracle tests and probes. |
| [goracle bug-search](docs/bug-search.md) | Evaluate an oracle against known bugs in a Git snapshot. |
| [goracle init](docs/agent-guide.md) | Install agent skills and project instructions. Preview writes with `-dry-run`. |

## Go support

goracle supports both [Go release lines maintained by the Go team](https://go.dev/doc/devel/release#policy). Go has no separate LTS channel. The minimum is Go 1.26.0. The preferred toolchain for this checkout is Go 1.27.5.

The toolchain preference applies when working in goracle itself. Consumers on Go 1.26 can import the module without switching to 1.27.

## Choose the question

| Question | Run from the module root |
| --- | --- |
| **Contract discovery.** Does the unchanged API return the promised empty JSON array? | `go test -count=1 ./examples/queryids -run '^TestContract$'` |
| **Metamorphic relation.** Does reversing the inputs change the response? | `go test -count=1 ./examples/queryids -run '^TestHistoryRelation$'` |
| **Gap discovery.** Which injected changes do those checks miss? | `go run ./cmd/goracle gaps --package examples/queryids --source queryids.go` |

The [two properties](examples/queryids/queryids_oracle_test.go) check different
promises. A function that always returns `null` would agree with itself under
reversal and still break the contract. A mutation failure shows that a test
caught a planted change. Look under **Unchanged code** for actual discrepancies.
Confirm new expectations with the maintainer before adopting them. See
[how the agent handles decisions](skills/references/behavior.md).

## Try the spending example

Run these commands from the module root.

```sh
go test -count=1 -v ./examples/quota
go test ./examples/quota -fuzz '^FuzzSpend$' -fuzztime 5s
go run ./cmd/goracle lint ./examples/...
go run ./cmd/goracle gaps --package ./examples/quota --source quota.go
```

[The example](examples/quota/quota_test.go) checks a ten-unit spending limit. The model totals accepted requests. The driver records the decision and remaining balance after each call. One fixed history includes a zero request and an exact spend. A calibration makes the first observation accept zero and requires the budget law to reject it.

The first command checks 211 histories. The last command prints the report path. The [binary search example](examples/search/find_oracle_test.go) compares the first matching index with a linear scan. Its driver records runtime panics so the law can reject an out-of-bounds access. It also shows a probe, two forced probe controls and a bound on extra work.

Replay the second generated history in the spending example with a chosen seed.

```sh
GORACLE_PROPERTY=spending GORACLE_SEED=42 GORACLE_PATH=1 \
  GORACLE_UNIT='random seed: generated' \
  go run ./cmd/goracle replay examples/quota/quota_test.go
```

## Add a property to another module

Add goracle in the module that contains your tests.

```sh
go get github.com/chrisprijic/goracle@latest
```

For a package with `func Allowed(n int) bool` in `limit.go`, save the following as `limit_test.go`.

```go
// Allowed accepts positive counts.
//
//  Allowed(0) // → false
//  Allowed(1) // → true
package limit

import (
	"testing"

	"github.com/chrisprijic/goracle"
)

var positive = goracle.Property[int, bool]{
	ID: "positive",
	Law: goracle.Law{Name: "admission", Statement: "Only positive counts are allowed."},
	Owns: []string{"limit.go#Allowed"},
	Histories: goracle.GeneratedHistories[int]{
		Fixed: []goracle.FixedHistory[int]{{Name: "zero", History: 0}, {Name: "one", History: 1}},
		Arbitrary: func(tape *goracle.Tape) int { return tape.Intn(201) - 100 },
		Runs: 100,
	},
	Model: func(n int) goracle.Trace[bool] {
		return goracle.Trace[bool]{{Checkpoint: "allowed", Value: n >= 1}}
	},
	Driver: func(n int, r *goracle.Recorder[bool]) error {
		r.Observe("allowed", Allowed(n))
		return nil
	},
}

func TestAllowed(t *testing.T) { positive.Run(t) }
func FuzzAllowed(f *testing.F) { positive.Fuzz(f) }
```

Run `go test -count=1 .` in the package directory. If a law fails, run the printed replay command there. Keep the reduced input in `Fixed` when you fix the bug. A fault caught only by a random draw remains a gap.

If zero and one cover the whole domain, use `Histories: goracle.EnumeratedHistories[int]{Enumerated: []int{0, 1}}` and omit the fuzz target. Here, `Fixed` checks both boundaries on every run and `Arbitrary` draws more inputs. The [query IDs example](examples/queryids/queryids_oracle_test.go) shows both forms.

To check whether the property catches faults, run the gap command in the same directory.

```sh
go run github.com/chrisprijic/goracle/cmd/goracle gaps --source limit.go --fail-on-gaps
```

## Work with a coding agent

Give the agent [the Go oracle workflow](docs/agent-guide.md) and the package you want to check. The guide links the setup, exploration, design, review and evaluation skills.

[The reference](docs/reference.md) covers replay, configuration, Go-specific limits, and report statuses.

## Check a change

Run `make check` before opening a PR. [GitHub Actions](.github/workflows/go.yml) runs the same checks on pull requests and pushes to main with the latest Go 1.26 and 1.27 patches. Use `make check-supported` locally to run both pinned toolchains (1.26.12 and 1.27.5).

| Target | What it does |
| --- | --- |
| `make fmt` | Rewrite Go formatting and imports. |
| `make fmt-check`, `make goimports` | Report formatting or import changes without writing them. |
| `make tidy`, `make vet` | Check module metadata and run Go vet. |
| `make lint` | Run Staticcheck and goracle lint across the module. |
| `make test`, `make race` | Run uncached tests. The full check uses the race detector. |
| `make docs`, `make build` | Read package documentation and compile every package. |

The first run downloads pinned versions of goimports and Staticcheck. These tools stay outside the library's dependencies. The integration tests use temporary Go modules and local Git repositories.

## License

[MIT](LICENSE) © 2026 Chris Prijic. See [third-party notices](NOTICE) for the original TanStack Oracles license.

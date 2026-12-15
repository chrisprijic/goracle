# Go mutation instrumentation

Read when adding an operator or diagnosing an unexpected gap.

`goracle gaps` reads the active files and their Go types from the same analysis as [ownership](ownership.md). It prepares replacements in a temporary directory. A `go test -c -overlay` build produces one test executable for all operator edits in a package. Each execution selects a site with `GORACLE_MUTANT`. The original files remain untouched. The build sets `-cover=false` because coverage rewriting can bypass overlays. A compiled regression runs with `GOFLAGS=-cover=true` in the caller's environment.

Each ID gives a file, line and column, with an operator suffix when more than one edit starts there. A stable key is the file, the owning symbol, the operator, and the tokens of the innermost statement that holds the site joined by single spaces, as upstream's is, such as `quota.go#Quota.Spend:binary-swap:if amount <= 0 { return false }`. The nth repeat of one key in a file ends in `~n`. Reformatting, comments and new lines elsewhere preserve the key. Identical repeated statements can change ordinal after insertion.

## Operators

The operator names below come from [upstream mutation switches](https://github.com/TanStack/oracles/blob/ef99779e3cee77c93fa87e4792f38e0084d294ac/packages/oracles/oracle-gaps/schemata.mjs). Go reports use the same names except where indicated.

| Upstream operator | Go behavior |
| --- | --- |
| `binary-swap` | Swap equality with inequality, strict with inclusive ordering, or AND with OR. Preserve short circuit evaluation for the selected operator. Go has no `??`. |
| `drop-not`, `bool-flip` | Remove negation or flip a boolean literal. |
| `arithmetic-swap` | Swap numeric addition and subtraction. Go also covers nonliteral operands, addressable increments and decrements and standalone compound assignments. |
| `if-true`, `if-false`, `loop-false` | Force either outcome of an if, or prevent a conditional for loop from entering. |
| `field-drop` | Leave a keyed struct field at its zero value and skip computing the value. |
| `delete-call` | Skip a standalone call and its arguments. |
| `value-undefined` | Go reports `value-zero`. Skip a single-result call and return the Go zero value. |
| `return-undefined` | Go reports `return-zero`. Evaluate the expression, then return the zero value. Skip expressions already known to be zero. |
| `optional-chain` | Go has no optional chaining. Use an authored fault to remove a nil guard. |

Go requires a defined type in place of JavaScript's undefined value. A returned call can have two distinct sites because skipping a call removes its effects. A struct field retains its place and type. For conditions, the instrumentation records branch outcomes and whether a forced result could change one. An ordering site keeps the first operand pair each test sees in a run with no mutant active, as upstream does, without calling user formatting methods. The report lists up to three distinct pairs across the owner tests. An addition or subtraction records an infection where the swap changes the value, and a step always does. A tie distinguishes the operators. The report can also identify redundant logical expressions and fractional ties outside an integer input domain.

The Go compiler requires constant expressions in some positions. The instrumenter skips constant declarations, type expressions and folded arithmetic. It preserves deferred and goroutine call statements, direct recover calls, multiple-result expressions and probe statements. When an expression's type comes from a package the file does not import, the generated copy imports it. When a local declaration shadows the type's name at that point, the generated copy declares an alias for the type at file level and uses that. It leaves an expression alone only when no source can name its type: the type is unexported from another package, Go's internal and vendor rules forbid the import, or the shadowed type is itself declared inside a function. Addition and subtraction on such a type stay instrumented unless both operands are made up only of constants and shifts of constants, typed or untyped (`1<<n - 1`, `dep.Max<<n - 1`). For a semantic fault outside the operator set, use an [authored replacement](gaps.md#authored-faults). The checker refuses overlays that fail to build or change the stable unmutated trace.

## Work

Each function entry and loop iteration in an instrumented file consumes one unit. `site.Begin` opens one test's measurement window and `site.End` returns its counters. `site.End` without `site.Begin` panics with a message that says so. The command runs tests serially within a process and uses separate processes for concurrent mutants. One mutex guards the counters. Measured on darwin/arm64, a function entry costs about 5 ns, an ordering site about 15 ns, and a mix of sites on eight goroutines about 207 ns per pass, so the lock stays until goroutine-heavy code shows a need. Package-initialization hits are visible to each test. Work during initialization is outside the test's count.

Calls beyond the safety budget fail the bounded work law, on any goroutine. A cut on a goroutine other than the test's own ends the process, so `site.BeforeCut` lets the test save the verdict first. Its function runs outside the runtime's lock with a copy of the counters. A runtime deadlock can identify a test with no progress. A parent process enforces the wall limit independently. It never infers a law violation from wall time alone. A bounded clock failure in a driver comes from `UseClock`'s budget of virtual time instead.

Counts are compared only when the two baseline runs agree. Direct references to clock, OS, network, runtime, unsafe or cryptographic packages, and goroutine launches, conservatively mark the enclosing function as opaque. Counts cannot see work in uninstrumented dependencies, arbitrary native calls or remote processes. Use a controlled dependency in a driver when the bound matters. Join every goroutine before the driver returns.

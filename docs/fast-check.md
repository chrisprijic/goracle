# fast-check coverage

Read when choosing a `gen` grammar for something fast-check offers, when an oracle needs a generator `gen` lacks, or when a new fast-check release comes out.

Package [gen](../gen/gen.go) stands in for [fast-check](https://github.com/dubzzz/fast-check) 4.10.2, the generator library upstream oracles use. It does not cover all of it yet. The goal is eventual equivalence with fast-check: every runtime export that makes sense in Go gets a `gen` form or a reason it needs none. The gaps are still to be built, and each gap row says what to use until then.

| Status | Exports |
| --- | --- |
| covered | 25 |
| equivalent | 22 |
| gap | 30 |
| not needed | 45 |
| total | 122 |

- **covered:** `gen` has a function for the export.
- **equivalent:** another `gen` form, or the Go standard library, does the same job.
- **gap:** `gen` lacks it for now. The row names what works until then.
- **not needed:** a JavaScript notion with no meaning in Go, or a part of running tests that the root package owns, such as `assert` or `scheduler`. The row says which.

A test, `TestFastCheckCoverage` in `gen`, keeps this page true. It reads the export names pinned in [gen/testdata/fast-check-exports.txt](../gen/testdata/fast-check-exports.txt) and fails when an export has no row or several, when a row names no export, when the counts above differ from the rows, or when a `gen.` or `goracle.` name on this page does not exist. A gap does not fail it.

## Exports

The rows follow the order of `Object.keys` on the module. An export's option types share its row.

| Export | Status | Go | Notes |
| --- | --- | --- | --- |
| `Arbitrary` | covered | `gen.Arbitrary[T]` | The type of every grammar. |
| `ExecutionStatus` | not needed | | A runner result. The root package reports outcomes through `testing.T`. |
| `PreconditionFailure` | not needed | | The error `pre` throws. The root package owns running a history. |
| `Random` | equivalent | `*rand.Rand` from `math/rand/v2` | `gen.Arbitrary` draws from one. |
| `Stream` | equivalent | `iter.Seq` | `gen.Tree` yields its shrinks as one, and `gen.Custom` takes one. |
| `Value` | equivalent | `gen.Tree[T]` | A drawn value with its shrinks built at draw time, where fast-check keeps a context. |
| `VerbosityLevel` | not needed | | Runner output, which `go test -v` and the root package's reports give. |
| `__commitHash` | not needed | | JavaScript build metadata. |
| `__type` | not needed | | The JavaScript module format. |
| `__version` | not needed | | JavaScript build metadata. A Go module records its version in `go.mod`. |
| `afterEach` | not needed | | A runner hook. The root package owns hooks: a `goracle.Driver` sets up and tears down each history. |
| `anything` | not needed | | JavaScript values of any type. A Go history has a static type. |
| `array` | covered | `gen.Slice(a, min, max)` | |
| `assert` | not needed | `goracle.Run` | The root package runs properties. |
| `asyncDefaultReportMessage` | not needed | | Runner report text. |
| `asyncModelRun` | not needed | `goracle.Property` | The root package runs a history: its Driver runs each command and its Model predicts each result. |
| `asyncProperty` | not needed | `goracle.Property` | Go needs no separate asynchronous property. |
| `asyncStringify` | not needed | | Printing JavaScript promises. |
| `asyncToStringMethod` | not needed | | A JavaScript printing hook. |
| `base64String` | covered | `gen.Base64String(min, max)` | |
| `beforeEach` | not needed | | A runner hook, owned by the root package as `afterEach` is. |
| `bigInt` | gap | `gen.Integer` over `int64` or `uint64`, or a `gen.Slice` of `uint64` words that the Driver builds into a `*big.Int` | A `*big.Int` is not data, so a history holds its words. |
| `bigInt64Array` | equivalent | `gen.Slice(gen.Integer[int64](math.MinInt64, math.MaxInt64), min, max)` | |
| `bigUint64Array` | equivalent | `gen.Slice(gen.Integer[uint64](0, math.MaxUint64), min, max)` | |
| `boolean` | covered | `gen.Bool()` | |
| `chainUntil` | equivalent | `gen.Chain` in a Go function that calls itself until it returns a `gen.Constant` | |
| `check` | not needed | `goracle.Run` | The root package runs properties. |
| `clone` | gap | `gen.Map` from one value to a slice or struct that repeats it | Equal copies that shrink together. A value with pointers, slices or maps needs a copy for each place. |
| `cloneIfNeeded` | not needed | | Cloning JavaScript values. The root package copies a data history before each run. |
| `cloneMethod` | not needed | | A JavaScript symbol. |
| `commands` | covered | `gen.Commands(start, max, arbs...)` of values with the methods of `gen.Command` | `Check` is fast-check's `check`, and `Run` is the half of its `run` that changes the model. The Driver runs the real thing, with a switch on the type of the command, and the property's Model and Check judge it. No `replayPath` is needed. |
| `compareBooleanFunc` | gap | `gen.Slice` or `gen.MapOf` of answers, from which the Driver builds the function | A func is not data, so a history holds its table. |
| `compareFunc` | gap | `gen.Slice` or `gen.MapOf` of answers, from which the Driver builds the function | As for `compareBooleanFunc`. |
| `configureGlobal` | not needed | `goracle.Config` | Runner configuration. |
| `constant` | covered | `gen.Constant(v)` | |
| `constantFrom` | covered | `gen.ConstantFrom(vs...)` | |
| `context` | not needed | | A log for the run. The Driver gets a `context.Context` and logs through the test. |
| `createDepthIdentifier` | gap | The depth of each `gen.Recursive` | It shares one depth between arbitraries. Each `gen.Recursive` counts its own. |
| `date` | gap | `gen.Integer[int64](lo, hi)` of Unix seconds or nanoseconds, which the Driver turns into a `time.Time` | A `time.Time` is not data. |
| `default` | not needed | | The JavaScript module object. |
| `defaultReportMessage` | not needed | | Runner report text. |
| `dictionary` | covered | `gen.MapOf(k, v, min, max)` | |
| `domain` | gap | `gen.Map` over a `gen.Slice` of `gen.String` labels, joined with dots | |
| `double` | covered | `gen.Float(min, max)` | It shrinks to simpler values, as below. |
| `emailAddress` | gap | `gen.Map` over a `gen.Struct` of a local part and a domain, joined with `@` | |
| `entityGraph` | gap | `gen.Struct` of a node count and a `gen.Slice` of edges as index pairs | |
| `falsy` | not needed | | JavaScript's falsy values. |
| `float` | covered | `gen.Float[float32](min, max)` | |
| `float32Array` | equivalent | `gen.Slice(gen.Float[float32](lo, hi), min, max)` | |
| `float64Array` | equivalent | `gen.Slice(gen.Float(lo, hi), min, max)` | |
| `func` | gap | `gen.Slice` or `gen.MapOf` of results, from which the Driver builds the function | As for `compareBooleanFunc`. |
| `gen` | gap | `gen.Chain` for a value that depends on another | Drawing inside the property waits for a decision on take-back. |
| `getDepthContextFor` | gap | The depth of each `gen.Recursive` | As for `createDepthIdentifier`. |
| `hasAsyncToStringMethod` | not needed | | A JavaScript printing hook. |
| `hasCloneMethod` | not needed | | A JavaScript cloning hook. |
| `hasToStringMethod` | not needed | | A JavaScript printing hook. |
| `hash` | equivalent | `fnv.New32a` from `hash/fnv` | |
| `ignoreEqualValues` | not needed | | A runner plugin. The root package owns which histories run. |
| `infiniteStream` | gap | A `gen.Slice` prefix from which the Driver builds an `iter.Seq` | A stream is not data, so a history holds its prefix. |
| `installGlobalPlugin` | not needed | | Runner plugins. |
| `int16Array` | equivalent | `gen.Slice(gen.Integer[int16](math.MinInt16, math.MaxInt16), min, max)` | |
| `int32Array` | equivalent | `gen.Slice(gen.Integer[int32](math.MinInt32, math.MaxInt32), min, max)` | |
| `int8Array` | equivalent | `gen.Slice(gen.Integer[int8](math.MinInt8, math.MaxInt8), min, max)` | |
| `integer` | covered | `gen.Integer(min, max)` | For every integer type, so it covers the sized integers too. |
| `interruptAfterTimeLimit` | not needed | | Runner time limits: a property's `Timeout`. |
| `ipV4` | gap | `gen.Map(gen.Slice(gen.Integer[byte](0, 255), 4, 4), ...)` that formats with `netip.AddrFrom4` | |
| `ipV4Extended` | gap | The `ipV4` stand-in, with `gen.OneOf` over the written forms | |
| `ipV6` | gap | `gen.Map(gen.Slice(gen.Integer[byte](0, 255), 16, 16), ...)` that formats with `netip.AddrFrom16` | |
| `json` | gap | `gen.Map` of the `jsonValue` stand-in through `json.Marshal` | |
| `jsonValue` | gap | `gen.Recursive` over `any`, with a `gen.OneOf` of `gen.Map`s to `any`: of `gen.Bool`, `gen.Float` and `gen.String` as its base, and of `gen.Slice` and `gen.MapOf` to extend it | |
| `letrec` | covered | `gen.Recursive(base, extend, depth)` | `self` stands for `tie` of the arbitrary being defined. Two kinds that hold each other are one `gen.Recursive` inside the other's `extend`, and only the outer kind shrinks to a smaller one of its own through the other. |
| `limitShrink` | covered | `gen.LimitShrink(a, max)` | |
| `lorem` | gap | `gen.Map(gen.Slice(gen.ConstantFrom(words...), min, max), ...)` that joins with spaces | |
| `map` | covered | `gen.MapOf(k, v, min, max)` | |
| `mapToConstant` | equivalent | `gen.Map(gen.Integer(0, n-1), build)` | fast-check builds it the same way. `gen.MapBack` adds take-back. |
| `maxSafeInteger` | not needed | | JavaScript's limit of 2 to the 53rd. `gen.Integer(math.MinInt, math.MaxInt)` covers the whole `int`. |
| `maxSafeNat` | not needed | | As for `maxSafeInteger`. |
| `memo` | equivalent | `gen.Recursive(base, extend, depth)` | It builds one arbitrary for each depth, as `memo` does. |
| `mixedCase` | covered | `gen.MixedCase(a)` | It has no settings to change what the other case is. |
| `modelRun` | not needed | `goracle.Property` | As for `asyncModelRun`. |
| `nat` | equivalent | `gen.Integer(0, max)` | |
| `noBias` | covered | `gen.NoBias(a)` | |
| `noShrink` | covered | `gen.NoShrink(a)` | |
| `object` | not needed | | JavaScript objects of any shape. |
| `oneof` | covered | `gen.OneOf(arbs...)` | `gen.Weight(n, a)` stands for `{ arbitrary: a, weight: n }`. Its depth settings are gaps, below. |
| `option` | covered | `gen.Ptr(a)` | Its frequency and nil value are gaps, below. |
| `pre` | not needed | | A precondition. A `goracle.Generated` grammar draws only legal histories, and the root package owns running them. |
| `property` | not needed | `goracle.Property` | The root package runs properties. |
| `readConfigureGlobal` | not needed | `goracle.Config` | Runner configuration. |
| `record` | covered | `gen.Struct(gen.Field(get, a), ...)` | |
| `resetConfigureGlobal` | not needed | `goracle.Config` | Runner configuration. |
| `sample` | gap | `a.Draw(rand.New(rand.NewPCG(seed, uint64(i))), i).Value()` for each index `i` | |
| `scheduledModelRun` | gap | A `gen.Slice` of `uint64` choices in the history, which the Driver passes to `goracle.ScheduleFrom` | |
| `scheduler` | not needed | `goracle.ScheduleFrom` | The root package owns scheduling: a Driver runs tasks on its scheduler. |
| `schedulerFor` | not needed | `goracle.ScheduleFrom` | As for `scheduler`. |
| `set` | equivalent | `gen.MapOf(a, gen.Constant(struct{}{}), min, max)` | |
| `shuffledSubarray` | covered | `gen.Shuffle(values, min, max)` | With both bounds `len(values)` it draws permutations. |
| `skipEqualValues` | not needed | | A runner plugin, as for `ignoreEqualValues`. |
| `sparseArray` | not needed | | JavaScript arrays with holes. |
| `statistics` | gap | `gen.Arbitrary` drawn in a loop and counted. A property's reach counts measure states. | |
| `stream` | equivalent | `iter.Seq` | |
| `string` | covered | `gen.String(runes, min, max)` | Three of its units are `gen.PrintableASCII()` (its default), `gen.ASCII()` and `gen.Rune()`. The grapheme units are gaps, below. |
| `stringMatching` | covered | `gen.StringMatching(re, max)` | `max` stands for `maxLength`, and is required. |
| `stringify` | not needed | | Printing values. The root package prints histories through its data codec. |
| `subarray` | covered | `gen.Subset(values, min, max)` | |
| `timeout` | not needed | | Runner time limits: a property's `Timeout`. |
| `toStringMethod` | not needed | | A JavaScript printing hook. |
| `tuple` | equivalent | `gen.StructOf[T](arbs...)` | A struct with one field for each position. |
| `uint16Array` | equivalent | `gen.Slice(gen.Integer[uint16](0, math.MaxUint16), min, max)` | |
| `uint32Array` | equivalent | `gen.Slice(gen.Integer[uint32](0, math.MaxUint32), min, max)` | |
| `uint8Array` | equivalent | `gen.Slice(gen.Integer[byte](0, 255), min, max)` | |
| `uint8ClampedArray` | equivalent | `gen.Slice(gen.Integer[byte](0, 255), min, max)` | Clamping is a JavaScript conversion rule. |
| `ulid` | gap | `gen.Map(gen.String(gen.ConstantFrom([]rune("0123456789ABCDEFGHJKMNPQRSTVWXYZ")...), 25, 25), ...)` that puts `0` first | |
| `unbiased` | not needed | | A runner plugin. `noBias` is its form for one grammar. |
| `uniqueArray` | covered | `gen.UniqueSlice(a, key, min, max)` | A selector or comparator becomes a key compared with `==`. |
| `uuid` | gap | `gen.Map(gen.Slice(gen.Integer[byte](0, 255), 16, 16), ...)` that sets the version and variant bits in a copy | |
| `webAuthority` | gap | `gen.Map` over a `gen.Struct` of `gen.String` parts, formatted with `net/url` | |
| `webFragments` | gap | `gen.Map` over a `gen.Struct` of `gen.String` parts, formatted with `net/url` | |
| `webPath` | gap | `gen.Map` over a `gen.Struct` of `gen.String` parts, formatted with `net/url` | |
| `webQueryParameters` | gap | `gen.Map` over a `gen.Struct` of `gen.String` parts, formatted with `net/url` | |
| `webSegment` | gap | `gen.Map` over a `gen.Struct` of `gen.String` parts, formatted with `net/url` | |
| `webUrl` | gap | `gen.Map` over a `gen.Struct` of `gen.String` parts, formatted with `net/url` | |

## Settings not covered yet

Some covered exports take settings that `gen` lacks. They are gaps too.

| Setting | Use until then |
| --- | --- |
| `oneof` `depthSize` and `withCrossShrink` | `gen.Recursive`, which draws a uniform limit on the depth of each value and shrinks a value to the ones inside it. A value that holds none does not shrink to one of `base`. |
| `option` frequency and nil value | `gen.OneOf` over `gen.Constant` of the nil value and `gen.Map` of the element, with a `gen.Weight` on either. |
| `string` units `grapheme` and `grapheme-composite` | `gen.Map` over a `gen.Slice` of `gen.ConstantFrom` of the graphemes, joined |
| `double` and `float` `noInteger` | `gen.Filter` over `gen.Float` that keeps values with a fraction, with bounds inside ±8388607.5 for `float32` or ±4503599627370495.5 for `float64`. Every value beyond them is whole, so `gen.Filter` would give up. |
| `double` and `float` `minExcluded` and `maxExcluded` | The next value inside the bound: `math.Nextafter(lo, hi)` and `math.Nextafter(hi, lo)`, or `math.Nextafter32` for `float32`. |
| `record` `requiredKeys` | A pointer field with `gen.Ptr`, where nil stands for a missing key. |
| `size` | Explicit maximum lengths. |

## Deliberate differences

- `gen.Recursive` shrinks a value to the values directly inside it, which `letrec` never does. A sum that fails because of one operand shrinks to that operand.
- `gen.Commands` calls `Check` while it draws, so every command of a history runs, and a fixed history with one out of turn is refused. fast-check's `commands` draws without the model, and `modelRun` skips each command whose `check` fails.
- `gen.NoShrink` and `gen.LimitShrink` also hide the values inside a part from a `gen.Recursive` around it, which would shrink to them.
- `gen.Weight` works on the parts of `gen.Commands` too, where fast-check's `commands` takes no weights. A weight is at least 1: leave out a branch that should never be drawn. Anywhere else a weight panics when the generator is built.
- `gen.Shuffle` shrinks toward the order of the values it was given. `shuffledSubarray` only drops elements, so a permutation does not shrink at all.
- `gen.StringMatching` draws only strings that match. It ignores case with `(?i)`, where `stringMatching` throws. A `^` or `$` that is not at an end panics, where `stringMatching` ignores it and draws strings that do not match `a^b`. Lookaheads and backreferences are not part of Go's `regexp`, and neither draws `\b`.
- `gen.Float` never draws NaN, and NaN joins a range through `gen.OneOf(gen.Float(lo, hi), gen.Constant(math.NaN()))`. It shrinks toward whole numbers and short fractions, so `x >= 37.3` ends at 38 where fast-check's `double` ends at 37.3, and `x != 0` ends at 1 where it ends at 5e-324.
- `gen.Base64String` draws what an encoder writes for some bytes. `base64String` also draws strings such as `PN==`, whose stray bits a strict decoder rejects.
- `gen.MixedCase` restores the case of letters until the fewest differ. It changes one character for another, so `ß` stays, where `mixedCase` can write `SS`. It also takes back a string that its part draws in lower case or in upper case, where `mixedCase` needs an `untoggleAll` for that.
- `gen.UniqueSlice` and `gen.MapOf` compare keys with `==`, as Go maps do. fast-check holds NaN equal to itself, and the default of its `uniqueArray` holds -0 apart from 0.
- When `gen.UniqueSlice` or `gen.MapOf` cannot reach its minimum length, it panics and says why. fast-check draws again without end.
- `gen.String` does not mix in JavaScript property names such as `__proto__`.

## A new fast-check release

To compare a new release, list its runtime exports in an empty directory:

```sh
npm install fast-check@latest
node -e 'console.log(Object.keys(require("fast-check")).sort().join("\n"))'
```

Replace the names in `gen/testdata/fast-check-exports.txt` with the output, below its first line, and set the version on that line to the one npm installed. Then run `go test ./gen -run TestFastCheckCoverage`. It names each new export that needs a row and each row whose export is gone. Update the version on this page, add the rows, and recount.

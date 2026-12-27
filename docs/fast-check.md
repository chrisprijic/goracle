# fast-check coverage

Read when choosing a `gen` grammar for something fast-check offers, when an oracle needs a generator `gen` lacks, or when a new fast-check release comes out.

Package [gen](../gen) stands in for [fast-check](https://github.com/dubzzz/fast-check) 4.10.2, the generator library upstream oracles use. Every runtime export has a Go form or a reason that it needs none. Some [settings](#settings-not-covered-yet) are still missing. The [package documentation](../gen/doc.go), which `go doc ./gen` prints, lists the generators by what they draw.

| Status | Exports |
| --- | --- |
| covered | 51 |
| equivalent | 25 |
| gap | 0 |
| not needed | 46 |
| total | 122 |

- **covered:** `gen` has a function for the export.
- **equivalent:** another `gen` form, the root package or the Go standard library does the same job.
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
| `bigInt` | covered | `gen.BigInt(min, max)` | Both bounds are required. A `*big.Int` is not data, so a history that holds one is replayed but not saved. |
| `bigInt64Array` | equivalent | `gen.Slice(gen.Integer[int64](math.MinInt64, math.MaxInt64), min, max)` | |
| `bigUint64Array` | equivalent | `gen.Slice(gen.Integer[uint64](0, math.MaxUint64), min, max)` | |
| `boolean` | covered | `gen.Bool()` | |
| `chainUntil` | equivalent | `gen.Chain` in a Go function that calls itself until it returns a `gen.Constant` | |
| `check` | not needed | `goracle.Run` | The root package runs properties. |
| `clone` | covered | `gen.Clone(a, n)` | A slice of n equal copies. They share no memory, except what `a` itself shares, as `gen.Constant` does. |
| `cloneIfNeeded` | not needed | | Cloning JavaScript values. The root package copies a data history before each run. |
| `cloneMethod` | not needed | | A JavaScript symbol. |
| `commands` | covered | `gen.Commands(start, max, arbs...)` of values with the methods of `gen.Command` | `Check` is fast-check's `check`, and `Run` is the half of its `run` that changes the model. The Driver runs the real thing, with a switch on the type of the command, and the property's Model and Check judge it. No `replayPath` is needed. |
| `compareBooleanFunc` | covered | `gen.CompareBooleanFunc[T]()` | As for `func`. |
| `compareFunc` | covered | `gen.CompareFunc[T]()` | As for `func`. |
| `configureGlobal` | not needed | `goracle.Config` | Runner configuration. |
| `constant` | covered | `gen.Constant(v)` | |
| `constantFrom` | covered | `gen.ConstantFrom(vs...)` | |
| `context` | not needed | | A log for the run. The Driver gets a `context.Context` and logs through the test. |
| `createDepthIdentifier` | equivalent | The `depth` of each `gen.Recursive` | It makes several arbitraries share one depth. In Go, kinds that hold each other are one `gen.Recursive` inside the `extend` of another, each with its own limit. |
| `date` | covered | `gen.Date(min, max)` | To the nanosecond, where `date` stops at the millisecond, and in UTC. Every one is valid, as with `noInvalidDate`. A `time.Time` is not data, so a history that holds one is replayed but not saved. |
| `default` | not needed | | The JavaScript module object. |
| `defaultReportMessage` | not needed | | Runner report text. |
| `dictionary` | covered | `gen.MapOf(k, v, min, max)` | |
| `domain` | covered | `gen.Domain()` | |
| `double` | covered | `gen.Float(min, max)` | It shrinks to simpler values, as below. |
| `emailAddress` | covered | `gen.EmailAddress()` | |
| `entityGraph` | equivalent | `gen.Build` with links as indexes | The Company example of `gen.Build` draws teams, employees and their managers. An index stands for a link, because a pointer between two entities is not data when it makes a cycle. |
| `falsy` | not needed | | JavaScript's falsy values. |
| `float` | covered | `gen.Float[float32](min, max)` | |
| `float32Array` | equivalent | `gen.Slice(gen.Float[float32](lo, hi), min, max)` | |
| `float64Array` | equivalent | `gen.Slice(gen.Float(lo, hi), min, max)` | |
| `func` | covered | `gen.Func[In](out)` | It takes one argument. A struct holds more. A func is not data, so a history that holds one is replayed but not saved. |
| `gen` | covered | `gen.Build(body)`, `gen.Draw(d, a)` | It draws while it builds a value, not inside the property, since a history is complete before it runs. So a path replays it, which a `gen` path does not. It cannot take a value back. |
| `getDepthContextFor` | not needed | | It reads the depth that `oneof` and `letrec` count, for an arbitrary written by hand. A Go function that builds one takes a depth as its argument. |
| `hasAsyncToStringMethod` | not needed | | A JavaScript printing hook. |
| `hasCloneMethod` | not needed | | A JavaScript cloning hook. |
| `hasToStringMethod` | not needed | | A JavaScript printing hook. |
| `hash` | equivalent | `fnv.New32a` from `hash/fnv` | |
| `ignoreEqualValues` | not needed | | A runner plugin. The root package owns which histories run. |
| `infiniteStream` | covered | `gen.InfiniteStream(a)` | An `iter.Seq`. A sequence is not data, so a history that holds one is replayed but not saved. |
| `installGlobalPlugin` | not needed | | Runner plugins. |
| `int16Array` | equivalent | `gen.Slice(gen.Integer[int16](math.MinInt16, math.MaxInt16), min, max)` | |
| `int32Array` | equivalent | `gen.Slice(gen.Integer[int32](math.MinInt32, math.MaxInt32), min, max)` | |
| `int8Array` | equivalent | `gen.Slice(gen.Integer[int8](math.MinInt8, math.MaxInt8), min, max)` | |
| `integer` | covered | `gen.Integer(min, max)` | For every integer type, so it covers the sized integers too. |
| `interruptAfterTimeLimit` | not needed | | Runner time limits: a property's `Timeout`. |
| `ipV4` | covered | `gen.IPv4()` | A string, as in fast-check. `gen.Map(gen.IPv4(), netip.MustParseAddr)` makes it a `netip.Addr`. |
| `ipV4Extended` | covered | `gen.IPv4Extended()` | Browsers accept these forms, but `net/netip` does not. |
| `ipV6` | covered | `gen.IPv6()` | `netip.ParseAddr` accepts every one. |
| `json` | covered | `gen.JSON(depth)` | |
| `jsonValue` | covered | `gen.JSONValue(depth)` | `depth` stands for `maxDepth`, and is required. An `any`, as `encoding/json` decodes it. |
| `letrec` | covered | `gen.Recursive(base, extend, depth)` | `self` stands for `tie` of the arbitrary being defined. Two kinds that hold each other are one `gen.Recursive` inside the other's `extend`, and only the outer kind shrinks to a smaller one of its own through the other. |
| `limitShrink` | covered | `gen.LimitShrink(a, max)` | |
| `lorem` | covered | `gen.Lorem(max)`, `gen.LoremSentences(max)` | One function for each `mode`. |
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
| `sample` | covered | `gen.Sample(a, n)`, `gen.SampleSeed(a, seed, n)` | It draws from a generator only, not from a property. |
| `scheduledModelRun` | equivalent | `goracle.ScheduleFrom(ctx, choices)` | The choices are a `gen.Slice` of `uint64` beside the `gen.Commands` in the history. [A sale with many buyers](../gen/example_schedule_test.go) is a whole program. |
| `scheduler` | not needed | `goracle.ScheduleFrom` | The root package owns scheduling: a Driver runs tasks on its scheduler. |
| `schedulerFor` | not needed | `goracle.ScheduleFrom` | As for `scheduler`. |
| `set` | equivalent | `gen.MapOf(a, gen.Constant(struct{}{}), min, max)` | |
| `shuffledSubarray` | covered | `gen.Shuffle(values, min, max)` | With both bounds `len(values)` it draws permutations. |
| `skipEqualValues` | not needed | | A runner plugin, as for `ignoreEqualValues`. |
| `sparseArray` | not needed | | JavaScript arrays with holes. |
| `statistics` | covered | `gen.Statistics(w, a, classify, n)`, `gen.StatisticsSeed(w, a, classify, seed, n)` | `w` stands for `logger`. A nil one writes to the console. |
| `stream` | equivalent | `iter.Seq` | |
| `string` | covered | `gen.String(runes, min, max)` | `min` and `max` count runes. Its units are `gen.PrintableASCII()` (its default), `gen.ASCII()`, `gen.Rune()` and, for `grapheme-composite`, `gen.PrintableRune()`. The `grapheme` unit is below. |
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
| `ulid` | covered | `gen.ULID()` | |
| `unbiased` | not needed | | A runner plugin. `noBias` is its form for one grammar. |
| `uniqueArray` | covered | `gen.UniqueSlice(a, key, min, max)` | A selector or comparator becomes a key compared with `==`. |
| `uuid` | covered | `gen.UUID(versions...)` | A string, as in fast-check. `gen.Map` with a library's parser makes it that library's type. |
| `webAuthority` | covered | `gen.WebAuthority(options)` | The settings are fields of `gen.WebAuthorityOptions`. |
| `webFragments` | covered | `gen.WebFragments()` | |
| `webPath` | covered | `gen.WebPath()` | |
| `webQueryParameters` | covered | `gen.WebQueryParameters()` | |
| `webSegment` | covered | `gen.WebSegment()` | |
| `webUrl` | covered | `gen.WebURL(options)` | The settings are fields of `gen.WebURLOptions`. `gen.Map` with a function that calls `url.Parse` makes it a `*url.URL`. |

## Settings not covered yet

Some covered exports take settings that `gen` lacks. They are gaps too.

| Setting | Use until then |
| --- | --- |
| `oneof` `depthSize` and `withCrossShrink` | `gen.Recursive`, which draws a uniform limit on the depth of each value and shrinks a value to the ones inside it. A value that holds none does not shrink to one of `base`. |
| `option` frequency and nil value | `gen.OneOf` over `gen.Constant` of the nil value and `gen.Map` of the element, with a `gen.Weight` on either. |
| `string` unit `grapheme`, which also draws characters of several runes | `gen.Map` over a `gen.Slice` of `gen.ConstantFrom` of such characters, joined with `strings.Join` |
| `json` and `jsonValue` `stringUnit` | A `gen.Recursive` over `any`, with a `gen.String` of other characters in it. |
| `double` and `float` `noInteger` | `gen.Filter` over `gen.Float` that keeps values with a fraction, with bounds inside ±8388607.5 for `float32` or ±4503599627370495.5 for `float64`. Every value beyond them is whole, so `gen.Filter` would give up. |
| `double` and `float` `minExcluded` and `maxExcluded` | The next value inside the bound: `math.Nextafter(lo, hi)` and `math.Nextafter(hi, lo)`, or `math.Nextafter32` for `float32`. |
| `record` `requiredKeys` | A pointer field with `gen.Ptr`, where nil stands for a missing key. |
| `size` | Explicit maximum lengths. |

## Deliberate differences

- `gen.Recursive` shrinks a value to the values directly inside it, which `letrec` never does. A sum that fails because of one operand shrinks to that operand.
- `gen.Commands` calls `Check` while it draws, so every command of a history runs, and a fixed history with one out of turn is refused. fast-check's `commands` draws without the model, and `modelRun` skips each command whose `check` fails.
- `gen.NoShrink` and `gen.LimitShrink` also hide the values inside a part from a `gen.Recursive` around it, which would shrink to them.
- `gen.Derive` builds a generator from a Go type, with rules for what the type leaves open. fast-check has no such function, since a JavaScript value carries no type to read.
- `gen.Weight` works on the parts of `gen.Commands` too, where fast-check's `commands` takes no weights. A weight is at least 1: leave out a branch that should never be drawn. Anywhere else a weight panics when the generator is built.
- `gen.Shuffle` shrinks toward the order of the values it was given. `shuffledSubarray` only drops elements, so a permutation does not shrink at all.
- `gen.StringMatching` draws only strings that match. It ignores case with `(?i)`, where `stringMatching` throws. A `^` or `$` that is not at an end panics, where `stringMatching` ignores it and draws strings that do not match `a^b`. Lookaheads and backreferences are not part of Go's `regexp`, and neither draws `\b`.
- `gen.Float` never draws NaN, and NaN joins a range through `gen.OneOf(gen.Float(lo, hi), gen.Constant(math.NaN()))`. It shrinks toward whole numbers and short fractions, so `x >= 37.3` ends at 38 where fast-check's `double` ends at 37.3, and `x != 0` ends at 1 where it ends at 5e-324.
- `gen.Base64String` draws what an encoder writes for some bytes. `base64String` also draws strings such as `PN==`, whose stray bits a strict decoder rejects.
- `gen.InfiniteStream` starts again from the same first value each time it is read, as Go sequences usually do. An `infiniteStream` goes on from where it stopped.
- `gen.JSON` takes back only the form it writes, where `json` takes back any text of a value it can draw. An array or object has up to 5 parts, where `jsonValue` draws up to 10 at the top and fewer deeper down. The values come out about as large.
- `gen.LoremSentences` writes 1 to 12 words in a sentence and takes back no longer one. `lorem` draws about as many, and takes back any number. A word of either function can shrink to a simpler one, such as `dolor` to `ipsum`. A word of `lorem` stays.
- `gen.MixedCase` restores the case of letters until the fewest differ. It changes one character for another, so `ß` stays, where `mixedCase` can write `SS`. It also takes back a string that its part draws in lower case or in upper case, where `mixedCase` needs an `untoggleAll` for that.
- `gen.WebURL` and its parts write every percent-encoded digit in upper case, as RFC 3986 asks. fast-check writes `%2a` for a character that needs no encoding, and `%C3` for one that does.
- `gen.PrintableRune` draws from 23 groups of characters, each as often, with Chinese, Korean and emoji among them. The `grapheme-composite` unit draws about 31,000 characters of more scripts, all as often, but leaves out most Chinese and Korean ones and most emoji.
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

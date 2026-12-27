# The generators of package gen

Read when you look for the generator of a value, or for an example that combines several.

Each function returns a `gen.Arbitrary[T]` unless its row says otherwise. Each has a runnable example that shows what it draws, named after it, such as `ExampleSlice`, in the `example_*_test.go` files of [gen](../gen). `go doc gen.Slice` prints its reference. To look at one of your own, print `gen.Sample(a, 10)`.

Coming from fast-check? [The coverage report](fast-check.md) lists its functions by name.

## Examples that combine them

| Example | Shows |
| --- | --- |
| [Visits to a site](../gen/example_derive_test.go) | A struct with a library's types, made by `gen.Derive` from a few rules |
| [HTTP requests](../gen/example_request_test.go) | Text of several formats in one value, and reads that come up more often than writes |
| [Staff of a company](../gen/example_build_test.go) | Values that point at each other, made by `gen.Build` |
| [Steps on a budget](../gen/example_test.go) | `gen.Commands`, where each step is legal after the ones before it (`ExampleCommands`) |
| [A sale with many buyers](../gen/example_schedule_test.go) | Commands whose parts run in a drawn order, which finds a lost update |
| [A calculator's input](../gen/example_test.go) | A type that holds itself, made by `gen.Recursive` (`ExampleRecursive`) |
| [A library's versions](../gen/example_library_test.go) | The generator that a library offers its users |

## Numbers and single values

| Generator | Draws |
| --- | --- |
| `gen.Integer(min, max)` | An integer of any type, often near 0, `min` or `max` |
| `gen.Float(min, max)` | A `float64` or `float32`, never NaN |
| `gen.BigInt(min, max)` | A `*big.Int` of any size |
| `gen.Bool()` | `true` or `false` |
| `gen.Date(min, max)` | A `time.Time` |
| `gen.Constant(v)` | Always `v` |
| `gen.ConstantFrom(vs...)` | One of `vs` |

## Text

Lengths count characters, not bytes. The first four draw a single `rune`, for `gen.String`.

| Generator | Draws |
| --- | --- |
| `gen.PrintableASCII()` | A character from space to `~` |
| `gen.PrintableRune()` | A character that a person can read, of many scripts, with emoji |
| `gen.ASCII()` | An ASCII character, control characters too |
| `gen.Rune()` | Any Unicode character |
| `gen.String(runes, min, max)` | A string of characters from `runes` |
| `gen.StringMatching(re, max)` | A string that matches a regular expression |
| `gen.MixedCase(a)` | A string of `a` with the case of some letters changed |
| `gen.Lorem(max)` | Up to `max` words of filler text |
| `gen.LoremSentences(max)` | Up to `max` sentences of it |
| `gen.JSON(depth)` | A JSON text |
| `gen.JSONValue(depth)` | What `encoding/json` decodes from one, as an `any` |
| `gen.Base64String(min, max)` | Base64 text |

## Names and addresses

All of these are strings. `gen.MapBack` with a library's parser makes them its types.

| Generator | Draws |
| --- | --- |
| `gen.UUID(versions...)` | A UUID, such as `4a605356-0014-4000-bfff-fff3d284df9c` |
| `gen.ULID()` | A ULID, such as `07HH560MTP0000000WZZZZZZZF` |
| `gen.IPv4()` | An address such as `172.6.3.2` |
| `gen.IPv4Extended()` | One in any form that a browser accepts, such as `0xfa.9742836` |
| `gen.IPv6()` | An address such as `5:2d3:d:fed::` |
| `gen.Domain()` | A domain name |
| `gen.EmailAddress()` | An email address, with the unusual characters that are allowed |
| `gen.WebURL(options)` | An address of a page, with the parts that the options turn on |
| `gen.WebAuthority(options)` | The server's part of one, with a user and a port if the options say so |
| `gen.WebPath()` | Its path |
| `gen.WebSegment()` | One part of the path |
| `gen.WebQueryParameters()` | What follows the `?` |
| `gen.WebFragments()` | What follows the `#` |

## Slices, maps and structs

| Generator | Draws |
| --- | --- |
| `gen.Slice(elem, min, max)` | A slice with `min` to `max` elements |
| `gen.UniqueSlice(elem, key, min, max)` | One whose elements have different keys |
| `gen.Subset(vs, min, max)` | Some of `vs`, in their order |
| `gen.Shuffle(vs, min, max)` | Some of `vs`, in any order |
| `gen.MapOf(keys, values, min, max)` | A map. One to `struct{}{}` is a set. |
| `gen.Ptr(elem)` | A pointer to a value of `elem`, or nil |
| `gen.StructOf[T](parts...)` | A struct, with a generator for each field in order |
| `gen.Struct(fields...)` | A struct, with a `gen.Field` for each field to fill |
| `gen.Field(get, a)` | Not a generator, but one field of a `gen.Struct` |
| `gen.Derive[T](rules...)` | A struct, by its type. [Derive it from its type](generators.md#derive-it-from-its-type) says how. |
| `gen.Override[T](field, a)` | Not a generator, but the rule of `gen.Derive` for one field |
| `gen.Clone(a, n)` | A slice of `n` equal values that share no memory |

## Values that depend on each other

| Generator | Draws |
| --- | --- |
| `gen.OneOf(as...)` | A value of one of `as` |
| `gen.Weight(n, a)` | What `a` does, `n` times as often in a `gen.OneOf` or `gen.Commands` |
| `gen.Map(a, to)` | `to` of a value of `a` |
| `gen.MapBack(a, to, from)` | The same, with the inverse that a fixed history needs |
| `gen.Filter(a, keep)` | The values of `a` for which `keep` is true |
| `gen.Chain(a, next)` | A value of the generator that `next` returns for a value of `a` |
| `gen.Build(body)` | What `body` makes of parts that it draws one at a time |
| `gen.Draw(d, a)` | Not a generator, but one of those parts |
| `gen.Recursive(base, extend, depth)` | A type that holds itself |
| `gen.Commands(start, max, as...)` | A list of steps, each legal after the ones before it |
| `gen.Custom(draw, shrink, contains)` | What your own functions say |

## Functions and sequences

| Generator | Draws |
| --- | --- |
| `gen.Func[In](out)` | A function from any `In` to a value of `out`, the same for the same argument |
| `gen.CompareFunc[T]()` | An order of all `T`, for `slices.SortFunc` |
| `gen.CompareBooleanFunc[T]()` | An order of all `T`, for `sort.Slice` |
| `gen.InfiniteStream(a)` | An endless `iter.Seq` of values of `a` |

## How a generator shrinks and draws

| Function | Returns |
| --- | --- |
| `gen.NoShrink(a)` | `a`, whose values stay as drawn |
| `gen.LimitShrink(a, max)` | `a`, with at most `max` smaller values to try |
| `gen.NoBias(a)` | `a`, without the extra draws near the edges |

## A look at what is drawn

| Function | Does |
| --- | --- |
| `gen.Sample(a, n)` | Returns `n` values |
| `gen.SampleSeed(a, seed, n)` | Returns the same `n` each time |
| `gen.Statistics(w, a, classify, n)` | Writes how often each kind of value comes up |
| `gen.StatisticsSeed(w, a, classify, seed, n)` | Writes the same each time |

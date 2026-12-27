# Generators for your own types

Read when you write a generator for a type of your own, when you publish one with a library, or when you build one from a schema.

A generator is a value of type `gen.Arbitrary[T]`. Nothing marks the ones of package `gen` as special: a function in any package can build one from them, and it fits wherever a `gen.Arbitrary[T]` does. [Example_library](../gen/example_library_test.go) is a whole program that does this for a version number.

## Build it from parts

Start from the generators that `gen` has. The result draws edge values, shrinks and takes values back because its parts do.

| The type | Build it with |
| --- | --- |
| A struct with exported fields | `gen.StructOf[T](parts...)`, or `gen.Struct` with a `gen.Field` for each field |
| A type with unexported fields, or one that only a constructor builds | `gen.MapBack(a, build, split)`, where `a` draws a struct of its parts |
| Text that a parser reads | `gen.MapBack(a, print, parse)`, where `a` draws what the text stands for |
| One of several kinds | `gen.OneOf(kinds...)`. The kinds of an interface need the conversion shown [below](#build-it-from-a-schema), with the interface in place of `any`. |
| A type that holds itself, such as a tree | `gen.Recursive(base, extend, depth)` |
| A value whose range depends on another | `gen.Chain(a, next)`, or `gen.Build(body)` for more than one step, such as a loop or things that point at each other |
| None of these | `gen.Custom(draw, shrink, contains)` |

Prefer `gen.MapBack` to `gen.Map`. Both draw and shrink, but only `gen.MapBack` takes a value back, which a fixed history needs. `gen.Chain` and `gen.Build` do not take one back either. `gen.Custom` makes no edge draws, so its own `draw` must return the values at the edges often enough.

## Publish it with a library

- Export a function that returns a `gen.Arbitrary[T]`, named after what it draws, such as `Versions(max)`. Take the limits as arguments, and panic when they allow no value, as `gen` does.
- Put it in a package of its own beside the library, such as `semvertest` beside `semver`. Then a program that imports the library does not import goracle.
- Offer text or a struct with exported fields too when the type has unexported ones. A failing history is saved only when it is [data](data.md), and a struct with unexported fields that are set is not. It is still replayed from its seed and path.
- A change to a generator can change the value that a seed and a path name. Say so in the release notes, since a user may have a Replay line of a failure at hand.

Users then combine it with any other generator:

```go
releases := gen.StructOf[Release](semvertest.Texts(20), gen.LoremSentences(1), gen.Bool())
```

## Build it from a schema

A schema that is known only when the program runs gives values of type `any`. A function that calls itself builds the generator, with a `gen.MapBack` at each level that turns a `T` into an `any` and back:

```go
func toAny[T any](a gen.Arbitrary[T]) gen.Arbitrary[any] {
	return gen.MapBack(a, func(v T) any { return v }, func(v any) (T, bool) {
		t, ok := v.(T)
		return t, ok
	})
}
```

An object with one generator for each key starts from an empty map, and adds a key at a time with a `gen.StructOf` of the map so far and the new value.

## Check it

`gen.Sample(a, 20)` shows what it draws, and `gen.Statistics` how often it draws each kind. A test of the library can take back every value of `gen.SampleSeed(a, seed, n)`:

```go
for _, v := range gen.SampleSeed(Versions(20), 1, 1000) {
	if _, err := Versions(20).TakeBack(v); err != nil {
		t.Errorf("%v: %v", v, err)
	}
}
```

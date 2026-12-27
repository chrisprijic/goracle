// Package gen draws values for tests: numbers, text, addresses, structs, lists
// of commands, or any type of your own. It plays the part that fast-check
// plays for TanStack Oracles, and is the only generator system in goracle.
//
// A generator is an [Arbitrary]. It draws values at random, often near the
// edges of its range, and shrinks a value that fails a test to a simpler one:
//
//	type Player struct {
//		Name  string
//		Score int
//	}
//
//	players := gen.Slice(gen.StructOf[Player](
//		gen.String(gen.PrintableRune(), 1, 12),
//		gen.Integer(0, 100),
//	), 0, 8)
//
// Give one to goracle.Generated to test a property with it, or print
// Sample(players, 10) to see what it draws. Each function has an example that
// shows its values. These show whole programs that combine several:
//
//   - [Derive]: visits to a site, a struct with types of a library.
//   - Example (Request): HTTP requests, with text of several formats.
//   - [Build]: the staff of a company, who point at each other.
//   - [Commands]: steps on a budget, each legal after the ones before it.
//   - Example (Schedule): a sale whose buyers take turns in a drawn order,
//     which finds a lost update.
//   - [Recursive]: the input of a calculator, which holds itself.
//   - Example (Library): the generator that a library offers its users.
//
// The module's docs/fast-check.md finds a generator by its fast-check name.
//
// # Numbers and single values
//
//   - [Integer] draws an integer of any type, often near 0 or a bound.
//   - [Float] draws a float64 or float32, never NaN.
//   - [BigInt] draws a *big.Int of any size.
//   - [Bool] draws true or false.
//   - [Date] draws a time.Time.
//   - [Constant] always draws the same value.
//   - [ConstantFrom] draws one of the values that you list.
//
// # Text
//
// A length counts characters, not bytes.
//
//   - [String] draws a string of characters, from one of the next four or any
//     other generator of runes.
//   - [PrintableASCII] draws a character from space to ~.
//   - [PrintableRune] draws a character that a person can read, of many
//     scripts, with emoji.
//   - [ASCII] draws any ASCII character, control characters too.
//   - [Rune] draws any Unicode character.
//   - [StringMatching] draws a string that matches a regular expression.
//   - [MixedCase] changes the case of some letters of a string.
//   - [Lorem] draws words of filler text.
//   - [LoremSentences] draws sentences of it.
//   - [JSON] draws a JSON text.
//   - [JSONValue] draws what encoding/json decodes from one, as an any.
//   - [Base64String] draws Base64 text.
//
// # Names and addresses
//
// These draw strings. [MapBack] with the parser of a library makes them its
// types.
//
//   - [UUID] draws a UUID, of the versions that you list if any.
//   - [ULID] draws a ULID.
//   - [IPv4] draws an address such as 172.6.3.2.
//   - [IPv4Extended] draws one in many forms that browsers accept, such as
//     0xfa.9742836.
//   - [IPv6] draws an address such as 5:2d3:d:fed::.
//   - [Domain] draws a domain name.
//   - [EmailAddress] draws an email address, with the unusual characters that
//     are allowed.
//   - [WebURL] draws the address of a page, with the parts that its options
//     turn on.
//   - [WebAuthority] draws the part of one that names the server.
//   - [WebPath] draws its path.
//   - [WebSegment] draws one part of the path.
//   - [WebQueryParameters] draws what follows the question mark.
//   - [WebFragments] draws what follows the number sign.
//
// # Slices, maps and structs
//
//   - [Slice] draws a slice.
//   - [UniqueSlice] draws one whose elements have different keys.
//   - [Subset] draws some of the values that you list, in their order.
//   - [Shuffle] draws some of them in any order.
//   - [MapOf] draws a map. One to struct{}{} is a set.
//   - [Ptr] draws a pointer or nil.
//   - [StructOf] draws a struct from a generator for each field, in order.
//   - [Struct] draws a struct from a Field for each field to fill.
//   - [Field] names one field of a Struct and its generator.
//   - [Derive] draws a struct by its type, from rules for what the type does
//     not tell.
//   - [Override] is the rule for one field.
//   - [Clone] draws equal values that share no memory, unless their generator
//     shares it, as Constant does.
//
// # Values that depend on each other
//
//   - [OneOf] draws from one of several generators.
//   - [Weight] makes one of them, or of the parts of Commands, more likely.
//   - [Map] changes each value with a function.
//   - [MapBack] does so with a function that has an inverse.
//   - [Filter] keeps the values that meet a condition.
//   - [Chain] draws from a generator that depends on another's value.
//   - [Build] draws what a function makes of parts that it draws one at a time.
//   - [Draw] draws one of those parts.
//   - [Recursive] draws a type that holds itself.
//   - [Commands] draws a list of steps, each legal after the ones before it.
//   - [Custom] draws, shrinks and recognizes values with your own functions.
//
// # Functions and sequences
//
// The arguments of a drawn function must be data, as in a history.
//
//   - [Func] draws a function that gives the same answer for the same argument.
//   - [CompareFunc] draws an order of the values of a type, for
//     slices.SortFunc.
//   - [CompareBooleanFunc] draws one for sort.Slice.
//   - [InfiniteStream] draws an endless iter.Seq.
//
// # How a generator draws and shrinks
//
//   - [NoShrink] keeps values as they were drawn.
//   - [LimitShrink] limits how many simpler values to try.
//   - [NoBias] stops the extra draws near the edges.
//   - [Sample] returns some values, to look at or to use in a plain test.
//   - [SampleSeed] returns the same ones each time.
//   - [Statistics] writes how often each kind of value comes up.
//   - [StatisticsSeed] writes the same each time.
//
// # Generators for your own types
//
// Nothing marks the generators of this package as special. A function in any
// package can build an Arbitrary from them, and it draws edge values, shrinks
// and takes values back because its parts do:
//
//   - A struct with exported fields: [StructOf], or [Struct] to leave some
//     fields zero.
//   - A struct with many fields, or with structs inside it: [Derive].
//   - A type with unexported fields, or one that only a constructor makes:
//     [MapBack] of a struct of its parts.
//   - Text that a parser reads: MapBack of what the text stands for.
//   - One of several kinds: [OneOf]. The kinds of an interface need the
//     conversion shown under Schemas, with the interface in place of any.
//   - A type that holds itself, such as a tree: [Recursive].
//   - A value whose range depends on another: [Chain], or [Build] for more
//     than one step, such as a loop or things that point at each other.
//   - None of these: [Custom].
//
// Prefer MapBack to [Map]. Both draw and shrink, but only MapBack takes a value
// back, which a fixed history needs. Chain and Build take none back either.
// Custom makes no edge draws, so its own draw function must return the values
// at the edges often enough.
//
// Choose StructOf over Derive where each field deserves a decision. A new field
// makes StructOf panic until it has a generator, while Derive draws it without
// a word if it has a rule for its type.
//
// # Generators of a library
//
// A library brings its own generators as functions that return an Arbitrary,
// named after what they draw, such as Versions(max). Users combine them with
// any other:
//
//	releases := gen.StructOf[Release](semvertest.Versions(20), gen.Bool())
//
// Take the limits as arguments, and panic when they allow no value, as this
// package does. A library with several types can export [Rules] of their
// generators too, so that Derive can fill a struct that uses them.
//
// Put them in a package of their own beside the library, such as semvertest
// beside semver. Then a program that imports the library does not import
// goracle.
//
// Offer text or a struct with exported fields too when the type has unexported
// ones. A failing history is saved only when it is data, and a struct with
// unexported fields that are set is not. It is still replayed from its seed and
// path.
//
// A change to a generator can change the value that a seed and a path name. Say
// so in the release notes, since a user may have a Replay line at hand.
//
// A test of the library can check that a generator takes back what it draws:
//
//	for _, v := range gen.SampleSeed(Versions(20), 1, 1000) {
//		if _, err := Versions(20).TakeBack(v); err != nil {
//			t.Errorf("%v: %v", v, err)
//		}
//	}
//
// # Schemas
//
// A schema that is known only when the program runs gives values of type any.
// A function that calls itself builds the generator, with a MapBack at each
// level that turns a T into an any and back:
//
//	func toAny[T any](a gen.Arbitrary[T]) gen.Arbitrary[any] {
//		return gen.MapBack(a, func(v T) any { return v }, func(v any) (T, bool) {
//			t, ok := v.(T)
//			return t, ok
//		})
//	}
//
// An object with one generator for each key starts from an empty map, and adds
// a key at a time with a StructOf of the map so far and the new value.
//
// # Shrinking and replays
//
// A drawn value carries what it needs to shrink: Draw returns a [Tree], the
// value with a lazy tree of smaller values built at draw time. Every
// combinator therefore shrinks, including Map without an inverse and Chain.
// An arbitrary can also rebuild that tree from a bare value with TakeBack,
// when every part of it can take the value back. The runner needs TakeBack
// only for fixed and constructed histories, so a source without them may
// use any combinator, and may draw values that are not data.
//
// A replay path is "draw:i:j:...": the draw's index, then the index of the
// child taken at each shrink step. Draw and Shrinks are deterministic, so a
// path names one value for one grammar version.
//
// Every constructor panics on an invalid part: the zero Arbitrary, a nil
// function, or an empty or negative range. So only the zero Arbitrary is
// invalid, and registration rejects it before drawing.
//
// # Edge draws and fast-check
//
// Draws lean toward the edges of their ranges as fast-check's do, so a
// campaign meets boundary values that uniform draws would almost never
// reach. Integer and Float sometimes draw next to zero, min or max, and
// Slice, String, UniqueSlice, MapOf, Commands, Subset, Shuffle and the
// repeats of StringMatching sometimes draw a short length. How often depends
// on the draw's index, which Draw takes beside the random stream.
// ConstantFrom, Bool and OneOf's choice of branch make no edge draws, as in
// fast-check, and nothing inside NoBias does.
//
// Some behavior differs from fast-check's on purpose. String does not mix
// in JavaScript property names such as __proto__, which mean nothing in
// Go. Float never draws NaN unless asked, and it shrinks toward whole
// numbers and short fractions, where fast-check's double shrinks toward
// the bound or the smallest double. UniqueSlice and MapOf compare keys
// with ==, as Go maps do, where fast-check holds NaN equal to itself and
// its uniqueArray holds -0 apart from 0. They panic when they cannot reach their
// minimum length, where fast-check keeps drawing without end.
//
// The package imports the standard library and goracle's internal data codec,
// whose equality decides membership.
package gen

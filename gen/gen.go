// Package gen is goracle's history grammar: the arbitraries that draw,
// shrink and take back histories. It plays the part fast-check plays
// upstream and is the only generator system in goracle. It does not cover
// all of fast-check yet: the module's docs/fast-check.md lists every
// fast-check export with its gen form or the gap that remains, on the way
// to eventual equivalence. It imports only the standard library.
//
// A drawn value carries what it needs to shrink: Draw returns a Tree, the
// value with a lazy tree of smaller values built at draw time. Every
// combinator therefore shrinks, including Map without an inverse and Chain.
// An arbitrary can also rebuild that tree from a bare value with TakeBack,
// when every part of it can take the value back. The runner needs TakeBack
// only for fixed and constructed histories, so a source without them may
// use any combinator, and may draw values that are not data.
//
// Every constructor panics on an invalid part: the zero Arbitrary, a nil
// function, or an empty or negative range. So only the zero Arbitrary is
// invalid, and registration rejects it before drawing.
//
//	upstream                       gen
//	fc.integer({min, max})         Integer(min, max)
//	fc.double({min, max})          Float(min, max)
//	fc.float({min, max})           Float[float32](min, max)
//	fc.boolean()                   Bool()
//	fc.constant(v)                 Constant(v)
//	fc.constantFrom(...vs)         ConstantFrom(vs...)
//	fc.oneof(...arbs)              OneOf(arbs...)
//	{arbitrary: a, weight: n}      Weight(n, a), in OneOf and Commands
//	fc.array(a, {min, max})        Slice(a, min, max)
//	fc.uniqueArray(a, {selector})  UniqueSlice(a, key, min, max)
//	fc.subarray(vs, {min, max})    Subset(vs, min, max)
//	fc.shuffledSubarray(vs, ...)   Shuffle(vs, min, max)
//	fc.string({unit, min, max})    String(runes, min, max)
//	unit: 'grapheme-ascii'         PrintableASCII()
//	unit: 'grapheme-composite'     PrintableRune()
//	unit: 'binary-ascii', 'binary' ASCII(), Rune()
//	fc.stringMatching(re, {max})   StringMatching(re, max)
//	fc.dictionary(k, v), fc.map    MapOf(k, v, min, max)
//	fc.set(a)                      MapOf(a, Constant(struct{}{}), min, max)
//	fc.option(a)                   Ptr(a)
//	fc.record({...})               Struct(Field(...), ...)
//	fc.tuple(...arbs)              StructOf[T](arbs...)
//	fc.letrec(tie => ...)          Recursive(base, extend, depth)
//	fc.commands(as, {maxCommands}) Commands(start, max, as...)
//	a.map(f)                       Map(a, f)
//	a.map(f, unmap)                MapBack(a, f, unmap)
//	a.filter(p)                    Filter(a, p)
//	a.chain(f)                     Chain(a, f)
//	fc.noShrink(a)                 NoShrink(a)
//	fc.limitShrink(a, max)         LimitShrink(a, max)
//	fc.noBias(a)                   NoBias(a)
//	fc.base64String({min, max})    Base64String(min, max)
//	fc.mixedCase(a)                MixedCase(a)
//	fc.uuid({version})             UUID(versions...)
//	fc.ulid()                      ULID()
//	fc.ipV4()                      IPv4()
//	fc.ipV4Extended()              IPv4Extended()
//	fc.ipV6()                      IPv6()
//	fc.domain()                    Domain()
//	fc.emailAddress()              EmailAddress()
//	fc.webUrl({...})               WebURL(WebURLOptions{...})
//	fc.webAuthority({...})         WebAuthority(WebAuthorityOptions{...})
//	fc.webPath(), fc.webSegment()  WebPath(), WebSegment()
//	fc.webQueryParameters()        WebQueryParameters()
//	fc.webFragments()              WebFragments()
//	fc.jsonValue({maxDepth})       JSONValue(depth)
//	fc.json({maxDepth})            JSON(depth)
//	fc.bigInt({min, max})          BigInt(min, max)
//	fc.date({min, max})            Date(min, max)
//	fc.func(out)                   Func[In](out)
//	fc.compareFunc()               CompareFunc[T]()
//	fc.compareBooleanFunc()        CompareBooleanFunc[T]()
//	fc.infiniteStream(a)           InfiniteStream(a)
//	fc.lorem()                     Lorem(max)
//	fc.lorem(sentences)            LoremSentences(max)
//	fc.sample(a, n)                Sample(a, n)
//	fc.sample(a, {seed})           SampleSeed(a, seed, n)
//	fc.statistics(a, f, n)         Statistics(w, a, f, n)
//	fc.statistics(a, f, {seed})    StatisticsSeed(w, a, f, seed, n)
//	fc.clone(a, n)                 Clone(a, n)
//	fc.gen()                       Build(body), with Draw(d, a)
//
// Derive builds a generator for a struct from its type, with rules for the
// parts that the type leaves open.
//
// A type of your own, or of a library, gets its generator from a function
// that returns an Arbitrary built from these. The library example shows one,
// and docs/generators.md says how to publish it.
//
// A replay path is "draw:i:j:...": the draw's index, then the index of the
// child taken at each shrink step. Draw and Shrinks are deterministic, so a
// path names one value for one grammar version.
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
package gen

import (
	"iter"
	"math/rand/v2"
)

// Tree is a value and its lazily built smaller values.
type Tree[T any] struct {
	value    T
	children iter.Seq[Tree[T]]
	selves   iter.Seq[self] // the subtrees Recursives drew inside value, or nil
}

// leaf is a tree without children.
func leaf[T any](v T) Tree[T] { return Tree[T]{value: v} }

// Value returns the tree's value. It is read-only: it may share slices, maps
// and pointers with its parent, its children, or a value an arbitrary
// captured, such as Constant's. A caller that changes it clones it first;
// the runner clones a data history before every execution and never
// changes a value that is not data.
func (t Tree[T]) Value() T { return t.value }

// Shrinks yields the children of the value, built on demand, in an order
// that is the same on every call. Each child's index is part of a replay
// path. A child need not be smaller: a Map child may equal its parent.
// Repeated shrinking ends because every walk descends a finite tree of the
// underlying primitives, given callbacks that are pure and a Custom shrink
// that reaches a value with no children.
func (t Tree[T]) Shrinks() iter.Seq[Tree[T]] {
	if t.children == nil {
		return func(func(Tree[T]) bool) {}
	}
	return t.children
}

// mapTree applies to to every value of t, lazily.
func mapTree[A, B any](t Tree[A], to func(A) B) Tree[B] {
	return Tree[B]{value: to(t.value), selves: t.selves, children: func(yield func(Tree[B]) bool) {
		for c := range t.Shrinks() {
			if !yield(mapTree(c, to)) {
				return
			}
		}
	}}
}

// filterTree drops every child of t, with its subtree, that keep rejects.
func filterTree[T any](t Tree[T], keep func(T) bool) Tree[T] {
	return Tree[T]{value: t.value, selves: t.selves, children: func(yield func(Tree[T]) bool) {
		for c := range t.Shrinks() {
			if keep(c.value) && !yield(filterTree(c, keep)) {
				return
			}
		}
	}}
}

// Arbitrary is an immutable grammar for T. Its zero value is invalid and
// fails registration, which detects it with reflect's IsZero, so no
// validity method is exported. Build one with the functions of this
// package.
type Arbitrary[T any] struct {
	// draw draws a value from r. bias is fast-check's biasFactor: a part
	// that can make an edge draw makes one a time in bias, and never when
	// bias is 0.
	draw func(r *rand.Rand, bias int) Tree[T]
	back func(T) (Tree[T], error)
	// weight is what Weight set, or 0.
	weight int
}

// Draw draws one value and its shrink tree, consuming only r. i is the
// draw's index in its stream, the first number of its replay path. Edge
// draws are most frequent in the first draws and grow rarer with each power
// of ten: one in 2 for i below 9, one in 3 below 99, one in 4 below 999,
// as fast-check's runIdToFrequency sets them.
func (a Arbitrary[T]) Draw(r *rand.Rand, i int) Tree[T] {
	bias := 2
	for n := i + 1; n >= 10; n /= 10 {
		bias++
	}
	return a.draw(r, bias)
}

// TakeBack rebuilds the shrink tree of a bare value: its root is the same as
// value. It returns an error naming the offending combinator, its path
// inside the value and the reason when the value is outside the language or
// a part of the grammar cannot take a value back: Map without an inverse,
// Chain, or a part built from them.
//
// Two values are the same in this package when they have one type and hold
// the same. NaN is the same as NaN, -0 is not 0, nil is not empty, and
// pointers compare by what they point at. A value nested deeper than 50,000
// levels is the same as nothing, so it is never taken back by comparison.
func (a Arbitrary[T]) TakeBack(value T) (Tree[T], error) { return a.back(value) }

// panicIfUnfit panics when a is the zero Arbitrary or has a weight, which the
// caller would ignore.
func panicIfUnfit[T any](a Arbitrary[T], who string) {
	if a.draw == nil {
		panic(who + " is the zero Arbitrary")
	}
	if !a.plain() {
		panic(who + weighted)
	}
}

// takeBackError explains why an arbitrary cannot take a value back. It is
// unexported: callers read its text, which registration prints.
type takeBackError struct {
	combinator string // the offending part, such as "gen.Map"
	path       string // where inside the value, in Go syntax, such as "[2].Lines"
	reason     string // why, such as "it has no inverse; use gen.MapBack"
}

// Error prints the combinator, the path and the reason.
func (e *takeBackError) Error() string {
	if e.path == "" {
		return e.combinator + ": " + e.reason
	}
	return e.combinator + " at " + e.path + ": " + e.reason
}

// refuse returns the take-back error of combinator for the value itself.
func refuse(combinator, reason string) error {
	return &takeBackError{combinator: combinator, reason: reason}
}

// within prefixes the path of a take-back error with seg, an index in
// brackets or a field path. Any other error passes unchanged.
func within(err error, seg string) error {
	e, ok := err.(*takeBackError)
	if !ok || seg == "" {
		return err
	}
	switch {
	case e.path == "":
		e.path = seg
	case e.path[0] == '[':
		e.path = seg + e.path
	default:
		e.path = seg + "." + e.path
	}
	return e
}

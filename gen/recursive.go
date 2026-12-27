package gen

import (
	"fmt"
	"iter"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
)

// Recursive draws values that hold smaller values of their own kind, such
// as syntax trees. base draws the simplest values, and extend builds a
// bigger one around self, which draws any smaller one:
//
//	type operation struct {
//		Left  any // int or operation
//		Op    rune
//		Right any // int or operation
//	}
//
//	gen.Recursive(gen.Integer(0, 9), func(self gen.Arbitrary[any]) gen.Arbitrary[operation] {
//		return gen.StructOf[operation](self, gen.ConstantFrom('+', '-'), self)
//	}, 3)
//
// The type of self decides the type of the values. base and extend's result
// may draw it, or, when it is an interface, types that implement it.
//
// depth is how many times extend may wrap a value, so 0 draws only from
// base. A value draws its own limit uniformly up to depth, and each value
// that self draws inside it draws one below that. So trees with many
// branches stay small, and values with one self, such as lists, stay far
// from a large depth. Draw a long list with Slice. Recursive calls extend
// once for each level, before the first draw, so extend must build the same
// arbitrary every time.
//
// At the lowest level self draws only from base. A Filter or UniqueSlice
// around self must find enough values there, or it panics as it draws.
//
// A value shrinks to each value that self drew directly inside it, in the
// order they were drawn, and then as base or extend shrinks it. A value that
// holds none, such as an empty slice, does not shrink to one from base.
//
// It takes back a value that base takes back, or that extend does within
// depth. When extend tries several shapes in a OneOf, build each with Struct
// and bind the field that tells them apart first. A shape that fails after
// its smaller values takes them back in vain, at every level, so the time
// and the error's text double with each.
//
// Recursive panics when depth is negative, extend is nil or returns the
// zero Arbitrary, or base or extend draws a type that self cannot hold.
func Recursive[B, T, E any](base Arbitrary[B], extend func(self Arbitrary[T]) Arbitrary[E], depth int) Arbitrary[T] {
	const who = "gen.Recursive"
	panicIfUnfit(base, who+": base")
	if extend == nil {
		panic(who + ": nil extend")
	}
	if depth < 0 {
		panic(who + ": depth " + strconv.Itoa(depth) + " is negative")
	}
	if !canHold[T, B]() {
		panic(fmt.Sprintf("%s: base draws %v, but self draws %v", who, reflect.TypeFor[B](), reflect.TypeFor[T]()))
	}
	if !canHold[T, E]() {
		panic(fmt.Sprintf("%s: extend draws %v, but self draws %v", who, reflect.TypeFor[E](), reflect.TypeFor[T]()))
	}
	// levels[k] draws values that extend wrapped k times at most, and once
	// at least when k is not 0.
	levels := []Arbitrary[T]{widen[T](base, who)}
	upTo := func(top int) Arbitrary[T] {
		return Arbitrary[T]{
			// The address of levels tells this Recursive's subtrees from others'.
			draw: func(r *rand.Rand, bias int) Tree[T] {
				return selfTree(&levels, levels[r.IntN(top+1)].draw(r, bias))
			},
			back: func(v T) (Tree[T], error) {
				t, err := backThrough[B, E](levels[:top+1], v, depth)
				if err != nil {
					return Tree[T]{}, err
				}
				return selfTree(&levels, t), nil
			},
		}
	}
	for k := range depth {
		next := extend(upTo(k))
		panicIfUnfit(next, who+": extend's result")
		levels = append(levels, widen[T](next, who))
	}
	return upTo(depth)
}

// backThrough takes v back through base, the first of levels, or else
// through the last, which draws every value the ones between them do. When
// neither can, it blames the one whose type v has.
func backThrough[B, E, T any](levels []Arbitrary[T], v T, depth int) (Tree[T], error) {
	const who = "gen.Recursive"
	isBase, isExtended := isA[B](v), isA[E](v)
	if !isBase && !isExtended {
		return Tree[T]{}, refuse(who, fmt.Sprintf("the value is %T, neither %v nor %v", v, reflect.TypeFor[B](), reflect.TypeFor[E]()))
	}
	t, baseErr := levels[0].TakeBack(v)
	if _, refused := baseErr.(*takeBackError); !refused || !isExtended {
		return t, baseErr
	}
	if len(levels) == 1 {
		return Tree[T]{}, refuse(who, "the value is at the depth limit of "+strconv.Itoa(depth)+", where only base can take it back, and base does not ("+baseErr.Error()+")")
	}
	t, err := levels[len(levels)-1].TakeBack(v)
	if _, refused := err.(*takeBackError); !refused || !isBase {
		return t, err
	}
	return Tree[T]{}, refuse(who, "neither base ("+baseErr.Error()+") nor extend ("+err.Error()+") takes the value back")
}

// self is a subtree that a Recursive drew inside a value.
type self struct {
	of   any // which Recursive drew it
	tree any // its *Tree[T], for the T of that Recursive
}

// selfTree is t as a value of the Recursive named by of: it shrinks first to
// each subtree of the same Recursive directly inside it.
func selfTree[T any](of any, t Tree[T]) Tree[T] {
	inside := t.selves
	if inside == nil {
		inside = func(func(self) bool) {}
	}
	out := Tree[T]{value: t.value, children: func(yield func(Tree[T]) bool) {
		for s := range inside {
			if s.of == of && !yield(*s.tree.(*Tree[T])) {
				return
			}
		}
		for c := range t.Shrinks() {
			if !yield(selfTree(of, c)) {
				return
			}
		}
	}}
	// Inside a larger value, out stands for its own subtrees. Those of other
	// Recursives stay in reach of the value around it.
	out.selves = func(yield func(self) bool) {
		if !yield(self{of, &out}) {
			return
		}
		for s := range inside {
			if s.of != of && !yield(s) {
				return
			}
		}
	}
	return out
}

// joined yields what each of parts yields, some of which may be nil. It is
// nil when all are, as they are in a value without a Recursive.
func joined(parts ...iter.Seq[self]) iter.Seq[self] {
	if !slices.ContainsFunc(parts, func(p iter.Seq[self]) bool { return p != nil }) {
		return nil
	}
	return func(yield func(self) bool) {
		for _, p := range parts {
			if p == nil {
				continue
			}
			for s := range p {
				if !yield(s) {
					return
				}
			}
		}
	}
}

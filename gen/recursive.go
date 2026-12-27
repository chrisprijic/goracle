package gen

import (
	"fmt"
	"math/rand/v2"
	"reflect"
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
// base. Each value draws its own depth uniformly, below that of the value
// around it, so most of a deep tree is shallow. Recursive calls extend once
// for each level, before the first draw, so extend must build the same
// arbitrary every time.
//
// A value shrinks to each value that self drew directly inside it, in the
// order they were drawn, and then as base or extend shrinks it. It takes
// back a value that base takes back, or that extend does within depth. When
// extend tries several shapes in a OneOf, bind the part that tells them
// apart before the parts from self: each shape that fails late takes its
// smaller values back again, at every level.
//
// Recursive panics when depth is negative, extend is nil or returns the
// zero Arbitrary, or base or extend draws a type that self cannot hold.
func Recursive[B, T, E any](base Arbitrary[B], extend func(self Arbitrary[T]) Arbitrary[E], depth int) Arbitrary[T] {
	const who = "gen.Recursive"
	panicIfZero(base, who+": base")
	if extend == nil {
		panic(who + ": nil extend")
	}
	if depth < 0 {
		panic(who + ": depth " + strconv.Itoa(depth) + " is negative")
	}
	if !fits[T, B]() {
		panic(fmt.Sprintf("%s: base draws %v, but self draws %v", who, reflect.TypeFor[B](), reflect.TypeFor[T]()))
	}
	if !fits[T, E]() {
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
		panicIfZero(next, who+": extend's result")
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
		return Tree[T]{}, refuse(who, fmt.Sprintf("the value is %s, neither %v nor %v", typeOf(v), reflect.TypeFor[B](), reflect.TypeFor[E]()))
	}
	t, baseErr := levels[0].TakeBack(v)
	if _, refused := baseErr.(*takeBackError); !refused || !isExtended {
		return t, baseErr
	}
	if len(levels) == 1 {
		reason := "the value is nested more than " + strconv.Itoa(depth) + " deep"
		if isBase {
			reason += ", or base should take it back but does not (" + baseErr.Error() + ")"
		}
		return Tree[T]{}, refuse(who, reason)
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
	out := Tree[T]{value: t.value, children: func(yield func(Tree[T]) bool) {
		if t.selves != nil {
			for _, s := range *t.selves {
				if s.of == of && !yield(*s.tree.(*Tree[T])) {
					return
				}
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
	in := []self{{of, &out}}
	if t.selves != nil {
		for _, s := range *t.selves {
			if s.of != of {
				in = append(in, s)
			}
		}
	}
	out.selves = &in
	return out
}

func appendSelves(in []self, more *[]self) []self {
	if more == nil {
		return in
	}
	return append(in, *more...)
}

// listed is in as a Tree holds it. Taking the address of in itself would
// allocate for every tree, and most hold no subtree.
func listed(in []self) *[]self {
	if len(in) == 0 {
		return nil
	}
	kept := in
	return &kept
}

func joined(a, b *[]self) *[]self {
	return listed(appendSelves(appendSelves(nil, a), b))
}

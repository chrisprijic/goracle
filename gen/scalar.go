package gen

import (
	"iter"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"

	"github.com/chrisprijic/goracle/internal/data"
)

// integral is the set of integer types Integer draws.
type integral interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 |
		~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr
}

// Integer draws integers in [min, max] uniformly, for every width of every
// integer type. It shrinks as fast-check's integer does. A value with no
// bound, drawn or taken back, shrinks to the value of the range nearest
// zero, then to points halfway closer to itself. Each child is bounded by
// the value tried just before it, which a walk that takes the first failing
// child saw pass, so the child's own children halve the gap to that bound
// instead of starting again from zero. One step from its bound, a child
// tries the bound once more, without a bound, in case another part of the
// history changed. It takes back any value in range, with no bound. It
// panics when min > max.
func Integer[T integral](min, max T) Arbitrary[T] {
	if min > max {
		panic("gen.Integer: min " + text(min) + " is above max " + text(max))
	}
	// Each value maps onto uint64 in order, so a span never overflows.
	to, from := func(v T) uint64 { return uint64(v) }, func(u uint64) T { return T(u) }
	if signed[T]() {
		to = func(v T) uint64 { return uint64(int64(v)) ^ 1<<63 }
		from = func(u uint64) T { return T(int64(u ^ 1<<63)) }
	}
	var zero T
	target := zero
	if min > zero {
		target = min
	} else if max < zero {
		target = max
	}
	lo, hi, goal := to(min), to(max), to(target)
	// node is the tree of u, whose children approach toward: goal, or the
	// bound when bounded is true (fast-check's shrinkInteger and
	// IntegerArbitrary.shrink).
	var node func(u, toward uint64, bounded bool) Tree[T]
	node = func(u, toward uint64, bounded bool) Tree[T] {
		return Tree[T]{value: from(u), kids: func(yield func(Tree[T]) bool) {
			gap := u - toward
			if u < toward {
				gap = toward - u
			}
			if bounded {
				if gap == 1 {
					yield(node(toward, goal, false))
					return
				}
				gap /= 2
			}
			last, known := toward, bounded
			for d := gap; d > 0; d /= 2 {
				next := u - d
				if u < toward {
					next = u + d
				}
				if !yield(node(next, last, known)) {
					return
				}
				last, known = next, true
			}
		}}
	}
	return Arbitrary[T]{
		draw: func(r *rand.Rand) Tree[T] {
			if hi-lo == math.MaxUint64 {
				return node(r.Uint64(), goal, false)
			}
			return node(lo+r.Uint64N(hi-lo+1), goal, false)
		},
		back: func(v T) (Tree[T], error) {
			if u := to(v); u < lo || u > hi {
				return Tree[T]{}, refuse("gen.Integer", text(v)+" is outside ["+text(min)+", "+text(max)+"]")
			}
			return node(to(v), goal, false), nil
		},
	}
}

func signed[T integral]() bool { return ^T(0) < 0 }

// text formats an integer without calling a method of its type.
func text[T integral](v T) string {
	if signed[T]() {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatUint(uint64(v), 10)
}

// Bool draws false or true. True shrinks to false.
func Bool() Arbitrary[bool] { return ConstantFrom(false, true) }

// Constant always draws v itself, borrowed, and never shrinks. It takes back
// a value data-equal to v: the same dynamic type and the same canonical
// encoding, so NaN equals NaN, -0 differs from 0, and nil differs from
// empty.
func Constant[T any](v T) Arbitrary[T] {
	return Arbitrary[T]{
		draw: func(*rand.Rand) Tree[T] { return leaf(v) },
		back: func(x T) (Tree[T], error) {
			eq, err := data.EqualChecked(x, v)
			if err != nil {
				return Tree[T]{}, err
			}
			if !eq {
				return Tree[T]{}, refuse("gen.Constant", "the value is not the constant")
			}
			return leaf(x), nil
		},
	}
}

// ConstantFrom draws one of a copy of values; the index shrinks like
// Integer's, toward earlier values. It takes back the first value
// data-equal to the given one. It panics when values is empty.
func ConstantFrom[T any](values ...T) Arbitrary[T] {
	if len(values) == 0 {
		panic("gen.ConstantFrom: no values")
	}
	values = slices.Clone(values)
	index := Integer(0, len(values)-1)
	pick := func(i int) T { return values[i] }
	return Arbitrary[T]{
		draw: func(r *rand.Rand) Tree[T] { return mapTree(index.Draw(r), pick) },
		back: func(x T) (Tree[T], error) {
			for i, v := range values {
				eq, err := data.EqualChecked(x, v)
				if err != nil {
					return Tree[T]{}, err
				}
				if eq {
					t, _ := index.TakeBack(i)
					return mapTree(t, pick), nil
				}
			}
			return Tree[T]{}, refuse("gen.ConstantFrom", "the value is none of the "+strconv.Itoa(len(values))+" constants")
		},
	}
}

// Custom describes a primitive outside the combinators by value: draw
// consumes only r, shrink yields legal values in a fixed order and must
// reach a value with no children in finitely many steps (purity alone does
// not ensure it; a shrink that yields its input forever is bounded only by
// the unit's shrink stop), and contains reports membership.
// Because it shrinks by value, it takes back any value contains accepts. It
// panics when a function is nil.
func Custom[T any](draw func(r *rand.Rand) T, shrink func(T) iter.Seq[T], contains func(T) bool) Arbitrary[T] {
	if draw == nil || shrink == nil || contains == nil {
		panic("gen.Custom: nil function")
	}
	var node func(T) Tree[T]
	node = func(v T) Tree[T] {
		return Tree[T]{value: v, kids: func(yield func(Tree[T]) bool) {
			for c := range shrink(v) {
				if !yield(node(c)) {
					return
				}
			}
		}}
	}
	return Arbitrary[T]{
		draw: func(r *rand.Rand) Tree[T] { return node(draw(r)) },
		back: func(v T) (Tree[T], error) {
			if !contains(v) {
				return Tree[T]{}, refuse("gen.Custom", "contains rejects the value")
			}
			return node(v), nil
		},
	}
}

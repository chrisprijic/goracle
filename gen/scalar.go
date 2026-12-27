package gen

import (
	"iter"
	"math"
	"math/bits"
	"math/rand/v2"
	"slices"
	"strconv"
	"unicode"

	"github.com/chrisprijic/goracle/internal/data"
)

// integral is the set of integer types Integer draws.
type integral interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 |
		~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr
}

// Integer draws integers in [min, max], for every width of every integer
// type. Most draws are uniform. An edge draw, as fast-check's integer makes
// them, is uniform over a short run of values at zero, at min or at max,
// each run as long as the log2 of the distance it covers. When the range
// spans zero, the run at zero comes up four times as often as each bound's
// run, and otherwise the run nearer zero comes up twice as often as the
// other.
//
// It shrinks as fast-check's integer does. A value with no bound, drawn or
// taken back, shrinks to the value of the range nearest zero, then to
// points halfway closer to itself. Each child is bounded by the value tried
// just before it, which a walk that takes the first failing child saw
// pass, so the child's own children halve the gap to that bound instead of
// starting again from zero. One step from its bound, a child tries the
// bound once more, without a bound, in case another part of the history
// changed. It takes back any value in range, with no bound. It panics when
// min > max.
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
	lo, hi, goal, z := to(min), to(max), to(target), to(zero)
	// node is the tree of u, whose children approach toward: goal, or the
	// bound when bounded is true (fast-check's shrinkInteger and
	// IntegerArbitrary.shrink).
	var node func(u, toward uint64, bounded bool) Tree[T]
	node = func(u, toward uint64, bounded bool) Tree[T] {
		return Tree[T]{value: from(u), children: func(yield func(Tree[T]) bool) {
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
		draw: func(r *rand.Rand, bias int) Tree[T] { return node(pick(r, bias, lo, hi, z, log2), goal, false) },
		back: func(v T) (Tree[T], error) {
			if u := to(v); u < lo || u > hi {
				return Tree[T]{}, refuse("gen.Integer", text(v)+" is outside ["+text(min)+", "+text(max)+"]")
			}
			return node(to(v), goal, false), nil
		},
	}
}

// pick draws a value of [lo, hi], with z the place of zero, all in
// Integer's order-preserving uint64 form. Most draws are uniform, and one in
// bias is an edge draw whose runs are as long as log says.
func pick(r *rand.Rand, bias int, lo, hi, z uint64, log func(uint64) uint64) uint64 {
	a, b := lo, hi
	if lo < hi && bias > 0 && r.IntN(bias) == 0 {
		a, b = edge(r, lo, hi, z, log)
	}
	if b-a == math.MaxUint64 {
		return r.Uint64()
	}
	return a + r.Uint64N(b-a+1)
}

// edge picks the run of values for an edge draw over [lo, hi]. The runs
// are those of fast-check's biasNumericRange: one around zero when [lo, hi]
// spans it, and one at each bound, each as long as log of the distance it
// covers.
func edge(r *rand.Rand, lo, hi, z uint64, log func(uint64) uint64) (uint64, uint64) {
	if lo < z && z < hi {
		below, above := log(z-lo), log(hi-z)
		switch n := r.IntN(6); {
		case n < 4:
			return z - below, z + above
		case n == 4:
			return hi - above, hi
		default:
			return lo, lo + below
		}
	}
	gap := log(hi - lo)
	nearLo := r.IntN(3) < 2
	if lo < z {
		nearLo = !nearLo
	}
	if nearLo {
		return lo, lo + gap
	}
	return hi - gap, hi
}

// log2 is the floor of the base 2 logarithm of v, which is above 0, as
// fast-check's integer measures a run.
func log2(v uint64) uint64 { return uint64(bits.Len64(v) - 1) }

// digits is the number of decimal digits of v, which is above 0, as
// fast-check's bigInt measures a run.
func digits(v uint64) uint64 {
	n := uint64(1)
	for ; v >= 10; v /= 10 {
		n++
	}
	return n
}

func signed[T integral]() bool { return ^T(0) < 0 }

// text formats an integer without calling a method of its type.
func text[T integral](v T) string {
	if signed[T]() {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatUint(uint64(v), 10)
}

// Bool draws false or true, uniformly as fast-check's boolean does. True
// shrinks to false.
func Bool() Arbitrary[bool] { return ConstantFrom(false, true) }

// Constant always draws v itself, shared, and never shrinks. It takes back
// a value data-equal to v: the same dynamic type and the same canonical
// encoding, so NaN equals NaN, -0 differs from 0, and nil differs from
// empty.
func Constant[T any](v T) Arbitrary[T] {
	return Arbitrary[T]{
		draw: func(*rand.Rand, int) Tree[T] { return leaf(v) },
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

// ConstantFrom draws one of a copy of values, uniformly with no edge draws
// as fast-check's constantFrom does. As there, every later value shrinks
// to the first value only. It takes back the first value data-equal to the
// given one. It panics when values is empty.
func ConstantFrom[T any](values ...T) Arbitrary[T] {
	if len(values) == 0 {
		panic("gen.ConstantFrom: no values")
	}
	values = slices.Clone(values)
	pick := func(i int) Tree[T] {
		if i == 0 {
			return leaf(values[0])
		}
		return Tree[T]{value: values[i], children: func(yield func(Tree[T]) bool) { yield(leaf(values[0])) }}
	}
	return Arbitrary[T]{
		draw: func(r *rand.Rand, _ int) Tree[T] { return pick(r.IntN(len(values))) },
		back: func(x T) (Tree[T], error) {
			for i, v := range values {
				eq, err := data.EqualChecked(x, v)
				if err != nil {
					return Tree[T]{}, err
				}
				if eq {
					return pick(i), nil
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
		return Tree[T]{value: v, children: func(yield func(Tree[T]) bool) {
			for c := range shrink(v) {
				if !yield(node(c)) {
					return
				}
			}
		}}
	}
	return Arbitrary[T]{
		draw: func(r *rand.Rand, _ int) Tree[T] { return node(draw(r)) },
		back: func(v T) (Tree[T], error) {
			if !contains(v) {
				return Tree[T]{}, refuse("gen.Custom", "contains rejects the value")
			}
			return node(v), nil
		},
	}
}

// ASCII draws the characters 0 to 127, control characters too, for String.
func ASCII() Arbitrary[rune] { return Integer[rune](0, unicode.MaxASCII) }

// PrintableASCII draws the characters from space to ~, for String. These are
// the ones that fast-check's string draws unless told otherwise.
func PrintableASCII() Arbitrary[rune] { return Integer(' ', '~') }

// Rune draws every Unicode character, for String: any code point that is not
// a surrogate. Most have no meaning yet or do not print.
func Rune() Arbitrary[rune] {
	const first, count = 0xD800, 0xE000 - 0xD800 // the surrogates
	return MapBack(Integer[rune](0, unicode.MaxRune-count), func(n rune) rune {
		if n >= first {
			n += count
		}
		return n
	}, func(c rune) (rune, bool) {
		if c >= first+count {
			c -= count
		}
		return c, true // MapBack refuses a surrogate: it does not map back to itself
	})
}

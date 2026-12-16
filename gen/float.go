package gen

import (
	"math"
	"math/bits"
	"math/rand/v2"
	"strconv"
	"unsafe"
)

// floating is the set of float types Float draws.
type floating interface{ ~float32 | ~float64 }

// Float draws floating-point numbers in [min, max], for float32 and float64
// alike. Write one bound as a float constant, as in Float(-1.0, 1), so Go
// infers a float type. It draws as fast-check's double and float do:
// uniformly over the values the type can represent in the range rather
// than over its length, so every power of two in the range comes up as
// often as any other, and tiny, ordinary and huge magnitudes all appear.
// Over the whole float64 range only about 1 draw in 100 falls between
// 0.001 and 1,000,000, so bound the range to the magnitudes that matter.
// Edge draws, made as Integer makes them, fall on the values next to zero
// and next to each bound. The range holds -0 when min is negative or is -0
// itself, an infinity only when a bound is one, and never NaN. To draw NaN
// as well, use OneOf(Float(min, max), Constant(T(math.NaN()))), which
// draws it in half its draws.
//
// It shrinks toward simple values: a whole number before a fraction, and a
// fraction with fewer binary digits before one with more. A whole number
// shrinks as Integer does over the whole numbers of the range, in which -0
// comes between 0 and -1. A fraction shrinks first to the whole numbers up
// to the one just past it, then to itself rounded to fewer binary digits,
// then to its fraction under a smaller whole part. It takes back any value
// in range. It panics when a bound is NaN or min is above max, where -0
// counts as below 0.
func Float[T floating](min, max T) Arbitrary[T] {
	l := double
	if unsafe.Sizeof(min) == 4 {
		l = single
	}
	lo, hi := float64(min), float64(max)
	if math.IsNaN(lo) || math.IsNaN(hi) || l.index(lo) > l.index(hi) {
		panic("gen.Float: range [" + l.text(lo) + ", " + l.text(hi) + "] is empty")
	}
	ilo, ihi := l.index(lo), l.index(hi)
	in := func(v float64) bool { i := l.index(v); return ilo <= i && i <= ihi }
	// The whole numbers of the range, counted, form an Integer range.
	var counts Arbitrary[int64]
	if wlo, whi := math.Ceil(lo), math.Floor(hi); wlo <= whi {
		counts = Integer(l.count(wlo), l.count(whi))
	}
	toWhole := func(n int64) T { return T(l.whole(n)) }
	whole := func(w float64) Tree[T] {
		t, _ := counts.TakeBack(l.count(w))
		return mapTree(t, toWhole)
	}
	var node func(v float64) Tree[T]
	node = func(v float64) Tree[T] {
		if v == math.Trunc(v) {
			return whole(v)
		}
		return Tree[T]{value: T(v), children: func(yield func(Tree[T]) bool) {
			a := math.Trunc(v)
			f, away := v-a, math.Copysign(1, v)
			// Whole numbers first: those up to the one just past v, then
			// that one, or the one just short of v when it is out of range.
			for _, w := range [2]float64{a + away, a} {
				if !in(w) {
					continue
				}
				t := whole(w)
				for c := range t.Shrinks() {
					if !yield(c) {
						return
					}
				}
				if !yield(t) {
					return
				}
				break
			}
			// Then v rounded toward and away from zero to k binary digits,
			// with k approaching v's own count from 1 as Integer does.
			n, last := fraction(v), v
			for d := n - 1; d > 0; d /= 2 {
				k := n - d
				t := math.Trunc(math.Ldexp(f, k))
				for _, c := range [2]float64{a + math.Ldexp(t, -k), a + math.Ldexp(t+away, -k)} {
					if c != math.Trunc(c) && c != last && in(c) {
						last = c
						if !yield(node(c)) {
							return
						}
					}
				}
			}
			// Then the same fraction under a whole part approaching a from
			// 0 as Integer does. The sum is exact: it needs no more digits
			// than v.
			for d := int64(a); d != 0; d /= 2 {
				if c := float64(int64(a)-d) + f; in(c) && !yield(node(c)) {
					return
				}
			}
		}}
	}
	return Arbitrary[T]{
		draw: func(r *rand.Rand, bias int) Tree[T] {
			u := pick(r, bias, uint64(ilo)^1<<63, uint64(ihi)^1<<63, 1<<63, l.log)
			return node(l.at(int64(u ^ 1<<63)))
		},
		back: func(v T) (Tree[T], error) {
			f := float64(v)
			if math.IsNaN(f) || !in(f) {
				return Tree[T]{}, refuse("gen.Float", l.text(f)+" is outside ["+l.text(lo)+", "+l.text(hi)+"]")
			}
			return node(f), nil
		},
	}
}

// layout is the binary form of one float type.
type layout struct {
	sign  uint64               // the sign bit
	exact float64              // 2 to the significand's width, where every value is whole
	bits  func(float64) uint64 // the bits of a value of the type
	value func(uint64) float64 // the value of bits of the type
	log   func(uint64) uint64  // the length of an edge run
	size  int                  // the width in bits
}

// double and single are the layouts of float64 and float32. fast-check's
// double draws its index as a bigInt and its float as an integer, so their
// edge runs are measured in decimal digits and in powers of two.
var (
	double = layout{1 << 63, 1 << 53, math.Float64bits, math.Float64frombits, digits, 64}
	single = layout{1 << 31, 1 << 24,
		func(v float64) uint64 { return uint64(math.Float32bits(float32(v))) },
		func(b uint64) float64 { return float64(math.Float32frombits(uint32(b))) },
		log2, 32}
)

// index is the place of v, which is not NaN, among the values of the type,
// as fast-check's doubleToIndex counts them: +0 is 0, -0 is -1, and each
// step away from zero is the next value.
func (l layout) index(v float64) int64 {
	m := int64(l.bits(v) &^ l.sign)
	if math.Signbit(v) {
		return -m - 1
	}
	return m
}

// at is the value at index i.
func (l layout) at(i int64) float64 {
	if i < 0 {
		return l.value(uint64(-i-1) | l.sign)
	}
	return l.value(uint64(i))
}

// count is the place of the whole number w among the whole numbers of the
// type, in order: w itself below exact, and one more for each value past
// it. As in index, -0 is -1, so -0 sits between 0 and -1.
func (l layout) count(w float64) int64 {
	m := math.Abs(w)
	n := int64(m)
	if m >= l.exact {
		n = int64(l.exact) + int64(l.bits(m)-l.bits(l.exact))
	}
	if math.Signbit(w) {
		return -n - 1
	}
	return n
}

// whole is the whole number counted n.
func (l layout) whole(n int64) float64 {
	if n < 0 {
		return -l.whole(-n - 1)
	}
	if n < int64(l.exact) {
		return float64(n)
	}
	return l.value(l.bits(l.exact) + uint64(n-int64(l.exact)))
}

func (l layout) text(v float64) string { return strconv.FormatFloat(v, 'g', -1, l.size) }

// fraction is the number of binary digits after the point of v, which is
// finite and not whole.
func fraction(v float64) int {
	m, e := math.Frexp(v)
	s := uint64(math.Abs(math.Ldexp(m, 53)))
	return 53 - e - bits.TrailingZeros64(s)
}

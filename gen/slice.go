package gen

import (
	"iter"
	"math/bits"
	"math/rand/v2"
	"slices"
	"strconv"
	"unicode/utf8"
)

// Slice draws non-nil slices of elem with a length in [min, max], leaning
// toward short slices as fast-check's array does. Most lengths are
// uniform. Some draws let elem make edge draws, and some of those take a
// length at most log2(max-min) above min.
//
// A slice shrinks by deleting spans, largest first, while its length stays
// at least min, then by shrinking each element in place. It takes back a
// slice of legal length whose elements elem takes back; nil only when min
// is 0, as nil. It panics when min is negative or above max.
func Slice[T any](elem Arbitrary[T], min, max int) Arbitrary[[]T] {
	panicIfUnfit(elem, "gen.Slice: elem")
	lengths(min, max, "gen.Slice")
	return Arbitrary[[]T]{
		draw: func(r *rand.Rand, bias int) Tree[[]T] {
			return sliceTree(drawn(r, bias, elem.draw, min, max), min, nil)
		},
		back: func(v []T) (Tree[[]T], error) {
			if err := misfit("gen.Slice", "length", len(v), min, max); err != nil {
				return Tree[[]T]{}, err
			}
			if v == nil {
				return leaf[[]T](nil), nil
			}
			elems := make([]Tree[T], len(v))
			for i, x := range v {
				t, err := elem.TakeBack(x)
				if err != nil {
					return Tree[[]T]{}, within(err, "["+strconv.Itoa(i)+"]")
				}
				elems[i] = t
			}
			return sliceTree(elems, min, nil), nil
		},
	}
}

// String draws strings of runes from runes with a rune count in [min, max],
// drawing and shrinking like Slice over the runes. A drawn rune that is not
// a Unicode scalar value panics as a grammar error; a shrink child that is
// not one is skipped. It takes back valid UTF-8 whose runes runes takes
// back; a path in its error is a byte offset. It panics when min is
// negative or above max.
func String(runes Arbitrary[rune], min, max int) Arbitrary[string] {
	panicIfUnfit(runes, "gen.String: runes")
	lengths(min, max, "gen.String")
	scalar := func(r *rand.Rand, bias int) Tree[rune] {
		t := runes.draw(r, bias)
		if !utf8.ValidRune(t.value) {
			panic("gen.String: drew " + strconv.QuoteRune(t.value) + ", which is not a Unicode scalar value")
		}
		return filterTree(t, utf8.ValidRune)
	}
	str := func(rs []rune) string { return string(rs) }
	return Arbitrary[string]{
		draw: func(r *rand.Rand, bias int) Tree[string] {
			return mapTree(sliceTree(drawn(r, bias, scalar, min, max), min, nil), str)
		},
		back: func(s string) (Tree[string], error) {
			if !utf8.ValidString(s) {
				return Tree[string]{}, refuse("gen.String", "the value is not valid UTF-8")
			}
			if err := misfit("gen.String", "rune count", utf8.RuneCountInString(s), min, max); err != nil {
				return Tree[string]{}, err
			}
			elems := make([]Tree[rune], 0, len(s))
			for i, c := range s {
				t, err := runes.TakeBack(c)
				if err != nil {
					return Tree[string]{}, within(err, "["+strconv.Itoa(i)+"]")
				}
				elems = append(elems, filterTree(t, utf8.ValidRune))
			}
			return mapTree(sliceTree(elems, min, nil), str), nil
		},
	}
}

func lengths(min, max int, who string) {
	if min < 0 || min > max {
		panic(who + ": length range " + span(min, max) + " is empty or negative")
	}
}

// misfit refuses a value with n parts, which what counts, when n is outside
// [min, max].
func misfit(who, what string, n, min, max int) error {
	if min <= n && n <= max {
		return nil
	}
	return refuse(who, what+" "+strconv.Itoa(n)+" is outside "+span(min, max))
}

func span(min, max int) string { return "[" + strconv.Itoa(min) + ", " + strconv.Itoa(max) + "]" }

// length draws a length in [min, max] and the bias its elements draw with,
// as fast-check's ArrayArbitrary does. A fixed length passes bias to every
// element. Otherwise one draw in bias passes it, and of those, one in bias
// also takes a length at most log2(max-min) above min. The rest draw their
// elements with no edge draws.
func length(r *rand.Rand, bias, min, max int) (n, each int) {
	top, each := max, bias
	switch {
	case bias == 0 || min == max:
	case r.IntN(bias) != 0:
		each = 0
	case r.IntN(bias) == 0:
		top = shortest(min, max)
	}
	return min + int(r.Uint64N(uint64(top-min)+1)), each
}

// shortest is the top of the lengths that a short draw takes from
// [min, max]: log2(max-min) above min, for a min below max.
func shortest(min, max int) int { return min + bits.Len(uint(max-min)) - 1 }

// drawn draws a length, then that many elements, in order.
func drawn[T any](r *rand.Rand, bias int, draw func(*rand.Rand, int) Tree[T], min, max int) []Tree[T] {
	n, each := length(r, bias, min, max)
	elems := make([]Tree[T], n)
	for i := range elems {
		elems[i] = draw(r, each)
	}
	return elems
}

// sliceTree is the tree of a non-nil slice of elems whose length may not
// fall below min. When fits is not nil, element i shrinks only to a value v
// for which fits(elems)(i, v) is true.
func sliceTree[T any](elems []Tree[T], min int, fits func([]Tree[T]) func(int, T) bool) Tree[[]T] {
	value, selves := gathered(elems)
	return Tree[[]T]{value: value, selves: selves, children: func(yield func(Tree[[]T]) bool) {
		for from, to := range spans(len(elems), min) {
			if !yield(sliceTree(slices.Delete(slices.Clone(elems), from, to), min, fits)) {
				return
			}
		}
		var ok func(int, T) bool
		if fits != nil {
			ok = fits(elems)
		}
		for i := range elems {
			for c := range elems[i].Shrinks() {
				if ok != nil && !ok(i, c.value) {
					continue
				}
				next := slices.Clone(elems)
				next[i] = c
				if !yield(sliceTree(next, min, fits)) {
					return
				}
			}
		}
	}}
}

// spans yields each span to delete from n elements that must keep at least
// min: the largest first, then those of half its length, down to one.
func spans(n, min int) iter.Seq2[int, int] {
	return func(yield func(from, to int) bool) {
		for size := n - min; size > 0; size /= 2 {
			for from := 0; from+size <= n; from += size {
				if !yield(from, from+size) {
					return
				}
			}
		}
	}
}

// gathered returns the values of elems and what Recursives drew inside them.
func gathered[T any](elems []Tree[T]) ([]T, iter.Seq[self]) {
	value := make([]T, len(elems))
	var in []iter.Seq[self]
	for i, e := range elems {
		value[i] = e.value
		if e.selves != nil {
			in = append(in, e.selves)
		}
	}
	return value, joined(in...)
}

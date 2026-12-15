package gen

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"unicode/utf8"
)

// Slice draws non-nil slices of elem with a length in [min, max], the
// length uniform. A slice shrinks by deleting spans, largest first, while
// its length stays at least min, then by shrinking each element in place.
// It takes back a slice of legal length whose elements elem takes back;
// nil only when min is 0, as nil. It panics when min is negative or above
// max.
func Slice[T any](elem Arbitrary[T], min, max int) Arbitrary[[]T] {
	must(elem, "gen.Slice: elem")
	lengths(min, max, "gen.Slice")
	return Arbitrary[[]T]{
		draw: func(r *rand.Rand) Tree[[]T] { return sliceTree(drawn(r, elem.Draw, min, max), min) },
		back: func(v []T) (Tree[[]T], error) {
			if len(v) < min || len(v) > max {
				return Tree[[]T]{}, refuse("gen.Slice", "length "+strconv.Itoa(len(v))+" is outside "+span(min, max))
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
			return sliceTree(elems, min), nil
		},
	}
}

// String draws strings of runes from runes with a rune count in [min, max],
// shrinking like Slice over the runes. A drawn rune that is not a Unicode
// scalar value panics as a grammar error; a shrink child that is not one is
// skipped. It takes back valid UTF-8 whose runes runes takes back; a path
// in its error is a byte offset. It panics when min is negative or above
// max.
func String(runes Arbitrary[rune], min, max int) Arbitrary[string] {
	must(runes, "gen.String: runes")
	lengths(min, max, "gen.String")
	scalar := func(r *rand.Rand) Tree[rune] {
		t := runes.Draw(r)
		if !utf8.ValidRune(t.value) {
			panic("gen.String: drew " + strconv.QuoteRune(t.value) + ", which is not a Unicode scalar value")
		}
		return kept(t, utf8.ValidRune)
	}
	str := func(rs []rune) string { return string(rs) }
	return Arbitrary[string]{
		draw: func(r *rand.Rand) Tree[string] { return mapTree(sliceTree(drawn(r, scalar, min, max), min), str) },
		back: func(s string) (Tree[string], error) {
			if !utf8.ValidString(s) {
				return Tree[string]{}, refuse("gen.String", "the value is not valid UTF-8")
			}
			if n := utf8.RuneCountInString(s); n < min || n > max {
				return Tree[string]{}, refuse("gen.String", "rune count "+strconv.Itoa(n)+" is outside "+span(min, max))
			}
			elems := make([]Tree[rune], 0, len(s))
			for i, c := range s {
				t, err := runes.TakeBack(c)
				if err != nil {
					return Tree[string]{}, within(err, "["+strconv.Itoa(i)+"]")
				}
				elems = append(elems, kept(t, utf8.ValidRune))
			}
			return mapTree(sliceTree(elems, min), str), nil
		},
	}
}

func lengths(min, max int, who string) {
	if min < 0 || min > max {
		panic(who + ": length range " + span(min, max) + " is empty or negative")
	}
}

func span(min, max int) string { return "[" + strconv.Itoa(min) + ", " + strconv.Itoa(max) + "]" }

// drawn draws a length in [min, max], then that many elements, in order.
func drawn[T any](r *rand.Rand, draw func(*rand.Rand) Tree[T], min, max int) []Tree[T] {
	elems := make([]Tree[T], min+int(r.Uint64N(uint64(max-min)+1)))
	for i := range elems {
		elems[i] = draw(r)
	}
	return elems
}

// sliceTree is the tree of a non-nil slice of elems whose length may not
// fall below min.
func sliceTree[T any](elems []Tree[T], min int) Tree[[]T] {
	value := make([]T, len(elems))
	for i, e := range elems {
		value[i] = e.value
	}
	return Tree[[]T]{value: value, kids: func(yield func(Tree[[]T]) bool) {
		n := len(elems)
		for size := n - min; size > 0; size /= 2 {
			for start := 0; start+size <= n; start += size {
				if !yield(sliceTree(slices.Delete(slices.Clone(elems), start, start+size), min)) {
					return
				}
			}
		}
		for i := range elems {
			for c := range elems[i].Shrinks() {
				next := slices.Clone(elems)
				next[i] = c
				if !yield(sliceTree(next, min)) {
					return
				}
			}
		}
	}}
}

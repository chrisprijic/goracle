package gen

import (
	"encoding/base64"
	"math/rand/v2"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Base64String draws the standard Base64 encoding of random bytes, padded
// with =, whose length is in [min, max]. That length is always a multiple of
// 4, so a min between two multiples counts as the next one and a max as the
// one before. The bytes draw and shrink as a Slice of them does. It takes
// back any encoding of a legal length, but not one with stray bits before
// the padding, which no encoder writes. It panics when min is negative or
// no multiple of 4 is in the range.
func Base64String(min, max int) Arbitrary[string] {
	lengths(min, max, "gen.Base64String")
	least, most := min/4+(min%4+3)/4, max/4 // groups of 4 characters, for up to 3 bytes each
	if least > most {
		panic("gen.Base64String: length range " + span(min, max) + " has no multiple of 4")
	}
	fewest := 3*least - 2
	if least == 0 {
		fewest = 0
	}
	return named("gen.Base64String", MapBack(Slice(Integer[byte](0, 255), fewest, 3*most), base64.StdEncoding.EncodeToString,
		func(s string) ([]byte, bool) {
			b, err := base64.StdEncoding.DecodeString(s)
			return b, err == nil
		}))
}

// named is a, but names who in place of its parts when a value is not one
// that it draws.
func named[T any](who string, a Arbitrary[T]) Arbitrary[T] {
	back := a.back
	a.back = func(v T) (Tree[T], error) {
		t, err := back(v)
		if _, refused := err.(*takeBackError); refused {
			return Tree[T]{}, refuse(who, "it does not draw the value ("+err.Error()+")")
		}
		return t, err
	}
	return a
}

// MixedCase draws the strings of a with the case of some letters changed,
// each with even odds. It makes a letter upper case, or lower case when it
// already is upper, one character at a time, so ß stays ß.
//
//	gen.MixedCase(gen.ConstantFrom("content-type", "accept"))
//
// It shrinks the string as a does, and then restores the case of letters
// until the fewest differ from what a drew. It takes back a string that a
// takes back as it is, in lower case or in upper case.
func MixedCase(a Arbitrary[string]) Arbitrary[string] {
	panicIfUnfit(a, "gen.MixedCase: a")
	return Arbitrary[string]{
		draw: func(r *rand.Rand, bias int) Tree[string] {
			t := a.draw(r, bias)
			changed := make([]bool, letters(t.value))
			for i := range changed {
				changed[i] = r.IntN(2) == 1
			}
			return caseTree(t, changed)
		},
		back: func(s string) (Tree[string], error) {
			var refusal error
			lower, upper := mapRunes(s, unicode.ToLower), mapRunes(s, unicode.ToUpper)
			for i, raw := range []string{s, lower, upper} {
				changed, ok := changes(raw, s)
				if !ok || i > 0 && raw == s { // a takes one string back once
					continue
				}
				t, err := a.back(raw)
				if err == nil {
					return caseTree(t, changed), nil
				}
				if _, refused := err.(*takeBackError); !refused {
					return Tree[string]{}, err
				}
				if refusal == nil {
					refusal = err
				}
			}
			return Tree[string]{}, refuse("gen.MixedCase", "a takes the value back neither as it is ("+refusal.Error()+") nor in lower or upper case")
		},
	}
}

// caseTree is the tree of raw's value with the case of some letters changed.
// changed has one entry for each of its letters, from the last to the first,
// so that a string that loses its start keeps the rest as it was.
func caseTree(raw Tree[string], changed []bool) Tree[string] {
	return Tree[string]{value: recase(raw.value, changed), selves: raw.selves, children: func(yield func(Tree[string]) bool) {
		for c := range raw.Shrinks() {
			if !yield(caseTree(c, resized(changed, letters(c.value)))) {
				return
			}
		}
		var on []int
		for i, c := range changed {
			if c {
				on = append(on, i)
			}
		}
		for from, to := range spans(len(on), 0) {
			fewer := slices.Clone(changed)
			for _, i := range on[from:to] {
				fewer[i] = false
			}
			if !yield(caseTree(raw, fewer)) {
				return
			}
		}
	}}
}

// otherCase is c in upper case, or in lower case when that is what it is, or
// c when it has neither.
func otherCase(c rune) rune {
	if u := unicode.ToUpper(c); u != c {
		return u
	}
	return unicode.ToLower(c)
}

// letters counts the characters of s that have another case.
func letters(s string) int {
	n := 0
	for _, c := range s {
		if otherCase(c) != c {
			n++
		}
	}
	return n
}

// recase is s with the case of its letters changed as caseTree says.
func recase(s string, changed []bool) string {
	k := len(changed)
	return mapRunes(s, func(c rune) rune {
		if other := otherCase(c); other != c {
			if k--; changed[k] {
				return other
			}
		}
		return c
	})
}

// mapRunes is strings.Map, but it keeps the bytes that are not UTF-8.
func mapRunes(s string, to func(rune) rune) string {
	var b strings.Builder
	for len(s) > 0 {
		c, size := utf8.DecodeRuneInString(s)
		if c == utf8.RuneError && size == 1 {
			b.WriteByte(s[0])
		} else {
			b.WriteRune(to(c))
		}
		s = s[size:]
	}
	return b.String()
}

// resized fits changed to n letters. It keeps as many changes as fit, so a
// failure that needs one survives the loss of the letter that had it.
func resized(changed []bool, n int) []bool {
	next := make([]bool, n)
	copy(next, changed)
	for i, k := n, 0; i < len(changed); i++ {
		if !changed[i] {
			continue
		}
		for k < n && next[k] {
			k++
		}
		if k < n {
			next[k] = true
		}
	}
	return next
}

// changes returns which letters of raw have another case in s, and whether s
// differs from raw in nothing else.
func changes(raw, s string) ([]bool, bool) {
	from, to := []rune(raw), []rune(s)
	if len(from) != len(to) {
		return nil, false
	}
	var changed []bool
	for i, c := range slices.Backward(from) {
		if otherCase(c) != c {
			changed = append(changed, to[i] != c)
		}
	}
	return changed, recase(raw, changed) == s
}

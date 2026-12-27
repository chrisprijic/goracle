package gen

import (
	"math/rand/v2"
	"unicode"
)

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

// PrintableRune draws characters that a person can read, for String: letters
// of many scripts, punctuation, symbols and emoji, such as "дß한→😀q". It
// draws from each group as often, so ASCII is one character in 23. None of
// them joins the one before it, so a string shows as many characters as it
// has runes. A character of several runes, such as a flag, is not one of
// them.
//
// It shrinks toward space and takes back any character that it draws.
func PrintableRune() Arbitrary[rune] {
	c := newClass(printable)
	at := func(index int) Tree[rune] {
		return mapTree(c.at(index), func(s string) rune { return []rune(s)[0] })
	}
	return Arbitrary[rune]{
		draw: func(r *rand.Rand, _ int) Tree[rune] {
			group := 2 * r.IntN(len(printable)/2)
			first, last := printable[group], printable[group+1]
			return at(c.index(first + r.Int32N(last-first+1)))
		},
		back: func(x rune) (Tree[rune], error) {
			if index := c.index(x); index >= 0 {
				return at(index), nil
			}
			return Tree[rune]{}, refuse("gen.PrintableRune", "the value is not one of its characters")
		},
	}
}

// printable holds the first and last character of each group. A change to it
// changes the values that saved paths name.
var printable = []rune{
	' ', '~',
	'¡', '¬', // Latin-1, which leaves out the soft hyphen
	'®', 'ÿ',
	'Ā', 'ɏ', // Latin with more accents
	'Α', 'Ρ', // Greek, which leaves out a gap
	'Σ', 'ώ',
	'Ѐ', 'ҁ', // Cyrillic
	'א', 'ת', // Hebrew
	'ء', 'غ', // Arabic
	'अ', 'ह', // Devanagari
	'ก', 'ะ', // Thai
	'‐', '‧', // punctuation
	'₠', '₿', // currencies
	'←', '⇿', // arrows
	'∀', '⋿', // mathematics
	'─', '▟', // box drawing
	'ぁ', 'ゖ', // Hiragana
	'ァ', 'ヺ', // Katakana
	'一', '鿿', // Chinese
	'가', '힣', // Korean
	'𝟎', '𝟿', // mathematical digits
	'🌀', '🌠', // emoji
	'😀', '🙏',
}

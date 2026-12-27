package gen_test

import (
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/chrisprijic/goracle/gen"
)

// joins reports whether a character can merge with the ones beside it into
// one that a reader sees.
func joins(r rune) bool {
	return unicode.IsMark(r) || !unicode.IsPrint(r) ||
		r >= 0x1100 && r <= 0x11FF || // the parts of a Korean syllable
		r >= 0x1F1E6 && r <= 0x1F1FF || // the halves of a flag
		r >= 0x1F3FB && r <= 0x1F3FF // the skin tones of an emoji
}

func TestPrintableRuneDrawsReadableCharactersOfManyScripts(t *testing.T) {
	runes := gen.PrintableRune()
	const draws = 23_000
	scripts := map[string]int{}
	for i, r := range gen.SampleSeed(runes, 1, draws) {
		if joins(r) {
			t.Fatalf("draw %d is %U, which does not stand alone", i, r)
		}
		mustBack(t, runes, r)
		if r <= '~' {
			scripts["ASCII"]++
		}
		for name, table := range unicode.Scripts {
			if name != "Common" && unicode.Is(table, r) {
				scripts[name]++
			}
		}
	}
	for _, name := range []string{"ASCII", "Greek", "Cyrillic", "Hebrew", "Arabic", "Devanagari", "Thai", "Han", "Hangul", "Hiragana", "Katakana"} {
		if n := scripts[name]; n < 800 || n > 2300 {
			t.Errorf("drew %d of %s in %d, want about one or two in 23", n, name, draws)
		}
	}
}

func TestPrintableRuneTakesBackExactlyWhatItDraws(t *testing.T) {
	runes := gen.PrintableRune()
	taken := 0
	for r := range rune(unicode.MaxRune + 1) {
		tree, err := runes.TakeBack(r)
		if err != nil {
			continue
		}
		if taken++; tree.Value() != r || joins(r) {
			t.Fatalf("%U comes back as %U", r, tree.Value())
		}
	}
	if taken < 30_000 {
		t.Errorf("takes back %d characters, want every one of its groups", taken)
	}
	for _, r := range []rune{-1, '\n', 0x7F, 0xA0, 0xAD, 0x301, 0x200D, 0xD800, 0x1F1E6, unicode.MaxRune + 1} {
		if _, err := runes.TakeBack(r); err == nil || err.Error() != "gen.PrintableRune: the value is not one of its characters" {
			t.Errorf("taking back %U gives the error %v", r, err)
		}
	}
}

func TestPrintableRuneShrinksTowardSpace(t *testing.T) {
	runes := gen.PrintableRune()
	for want, fails := range map[rune]func(rune) bool{
		' ': func(rune) bool { return true },
		'¡': func(r rune) bool { return r > unicode.MaxASCII },
		'一': func(r rune) bool { return unicode.Is(unicode.Han, r) },
	} {
		tree, seed := failing(t, runes, fails)
		if got, _ := shrink(tree, fails); got.Value() != want {
			t.Errorf("seed %d shrinks to %q, want %q", seed, got.Value(), want)
		}
	}
}

// A string of runes counts them, whatever their size in bytes.
func TestStringCountsRunes(t *testing.T) {
	texts := gen.String(gen.PrintableRune(), 2, 5)
	wide := 0
	for _, s := range gen.SampleSeed(texts, 1, 500) {
		if n := len([]rune(s)); n < 2 || n > 5 {
			t.Fatalf("%q has %d characters, want 2 to 5", s, n)
		}
		if len(s) > 5 {
			wide++
		}
		mustBack(t, texts, s)
	}
	if wide < 250 {
		t.Errorf("only %d of 500 strings have more than 5 bytes", wide)
	}
	if _, err := texts.TakeBack(strings.Repeat("한", 6)); err == nil {
		t.Error("takes back 6 characters")
	}
	if !slices.Contains(children(mustBack(t, texts, "한글자")), "글자") {
		t.Error("a string does not lose a whole character")
	}
}

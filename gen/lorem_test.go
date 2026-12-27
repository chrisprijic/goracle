package gen_test

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

func fits(pattern string, max int, sep string) func(string) error {
	re := regexp.MustCompile(pattern)
	return func(s string) error {
		if !re.MatchString(s) {
			return errors.New("it has another form")
		}
		if n := len(strings.Split(s, sep)); n > max {
			return fmt.Errorf("it has %d parts", n)
		}
		return nil
	}
}

func TestLoremDrawsWords(t *testing.T) {
	roundTrips(t, gen.Lorem(6), fits(`^[a-z]+( [a-z]+)*$`, 6, " "))
}

func TestLoremSentencesDrawsSentences(t *testing.T) {
	legal := fits(`^[A-Z][a-z]*(,? [a-z]+)*\.( [A-Z][a-z]*(,? [a-z]+)*\.)*$`, 3, ". ")
	roundTrips(t, gen.LoremSentences(3), func(s string) error {
		for _, sentence := range strings.Split(s, ". ") {
			if n := len(strings.Fields(sentence)); n > 12 {
				return fmt.Errorf("%q has %d words", sentence, n)
			}
		}
		return legal(s)
	})
}

func TestLoremDrawsAWordAsOftenAsTheTextHoldsIt(t *testing.T) {
	const draws = 30000
	word, seen := gen.Lorem(1), map[string]int{}
	for i := range draws {
		seen[word.Draw(stream(1, i), i).Value()]++
	}
	// Of the text's 298 words, "sed" is 4 and "sed," is 2 more.
	for w, times := range map[string]int{"non": 7, "nulla": 5, "sed": 6, "lorem": 4, "purus": 3, "magna": 2, "lacus": 1} {
		if want := draws * times / 298; seen[w] < want*7/10 || seen[w] > want*13/10 {
			t.Errorf("drew %q %d times, want about %d", w, seen[w], want)
		}
	}
	if len(seen) != 127 {
		t.Errorf("drew %d words, want every one of 127", len(seen))
	}
}

func TestLoremShrinksToFewerWords(t *testing.T) {
	for want, a := range map[int]gen.Arbitrary[string]{3: gen.Lorem(8), 4: gen.LoremSentences(8)} {
		fails := func(s string) bool { return len(strings.Fields(s)) >= want }
		tree, seed := failing(t, a, fails)
		if got, _ := shrink(tree, fails); len(strings.Fields(got.Value())) != want {
			t.Errorf("seed %d shrinks to %q, want %d words", seed, got.Value(), want)
		}
	}
	two := func(s string) bool { return strings.Count(s, ".") >= 2 }
	tree, seed := failing(t, gen.LoremSentences(8), two)
	if got, _ := shrink(tree, two); len(strings.Fields(got.Value())) != 2 {
		t.Errorf("seed %d shrinks to %q, want two sentences of one word", seed, got.Value())
	}
}

func TestLoremRefusesOtherText(t *testing.T) {
	refuses(t, gen.Lorem(2), "gen.Lorem", "", "lorem ipsum dolor", "Lorem", "amet,", "lorem  ipsum", "lorem ", "hello", "lorem ipsum.")
	refuses(t, gen.LoremSentences(2), "gen.LoremSentences", "", ".", "Lorem", "lorem.", "Lorem,.", "Lorem. ipsum.",
		"Lorem. Ipsum. Dolor.", "Lorem..", "Lorem.Ipsum.", "Lorem, ipsum.", "Hello.", "Non"+strings.Repeat(" non", 12)+".")
}

func TestLoremPanicsWithoutRoomForAWord(t *testing.T) {
	for want, build := range map[string]func(){
		"gen.Lorem: length range [1, 0] is empty or negative":           func() { gen.Lorem(0) },
		"gen.LoremSentences: length range [1, -1] is empty or negative": func() { gen.LoremSentences(-1) },
	} {
		if got := panics(build); got != want {
			t.Errorf("got panic %v, want %s", got, want)
		}
	}
}

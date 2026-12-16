package gen_test

import (
	"iter"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/chrisprijic/goracle/gen"
)

func TestSliceShrinksToTheSmallestFailingSlice(t *testing.T) {
	fails := func(v []int) bool { return slices.ContainsFunc(v, func(x int) bool { return x >= 5 }) }
	tree, _ := failing(t, gen.Slice(gen.Integer(0, 9), 0, 20), fails)
	if got, _ := shrink(tree, fails); !slices.Equal(got.Value(), []int{5}) {
		t.Fatalf("shrank %v to %v, want [5]", tree.Value(), got.Value())
	}
	pairs := gen.Slice(gen.Integer(0, 9), 2, 6)
	got, _ := shrink(mustBack(t, pairs, []int{9, 8, 7, 6, 5}), func([]int) bool { return true })
	if !slices.Equal(got.Value(), []int{0, 0}) {
		t.Fatalf("shrank below or above its minimum length to %v", got.Value())
	}
}

// A draw is never nil. Take-back keeps nil apart from empty, because they
// are different data.
func TestSliceKeepsNilApartFromEmpty(t *testing.T) {
	ints := gen.Slice(gen.Integer(0, 9), 0, 3)
	if v := mustBack(t, ints, nil).Value(); v != nil {
		t.Fatalf("nil took back as %#v", v)
	}
	if v := mustBack(t, ints, []int{}).Value(); v == nil || len(v) != 0 {
		t.Fatalf("empty took back as %#v", v)
	}
	for i := range 50 {
		if v := ints.Draw(stream(5, i), i).Value(); v == nil || len(v) > 3 {
			t.Fatalf("drew %#v", v)
		}
	}
	if _, err := gen.Slice(gen.Integer(0, 9), 1, 3).TakeBack(nil); err == nil || err.Error() != "gen.Slice: length 0 is outside [1, 3]" {
		t.Fatalf("nil with a minimum length of 1: %v", err)
	}
	if _, err := ints.TakeBack([]int{1, 12}); err == nil || err.Error() != "gen.Integer at [1]: 12 is outside [0, 9]" {
		t.Fatalf("an element out of range: %v", err)
	}
}

func TestStringDrawsAndShrinksRunes(t *testing.T) {
	s := gen.String(gen.Integer[rune]('a', 'z'), 1, 4)
	for i := range 50 {
		v := s.Draw(stream(6, i), i).Value()
		if n := utf8.RuneCountInString(v); n < 1 || n > 4 || strings.Trim(v, "abcdefghijklmnopqrstuvwxyz") != "" {
			t.Fatalf("drew %q", v)
		}
	}
	if got, _ := shrink(mustBack(t, s, "zzq"), func(v string) bool { return strings.Contains(v, "q") }); got.Value() != "q" {
		t.Fatalf("shrank to %q, want q", got.Value())
	}
	if _, err := s.TakeBack("a\xffb"); err == nil || !strings.Contains(err.Error(), "UTF-8") {
		t.Fatalf("invalid UTF-8: %v", err)
	}
	accented := gen.String(gen.Integer[rune]('a', 'é'), 0, 5)
	if _, err := accented.TakeBack("éZ"); err == nil || !strings.HasPrefix(err.Error(), "gen.Integer at [2]: ") {
		t.Fatalf("a rune outside the alphabet should be named by its byte offset: %v", err)
	}
}

// A rune grammar that draws a value outside Unicode is a grammar error at
// the draw. A shrink child outside Unicode is skipped.
func TestStringChecksScalarValues(t *testing.T) {
	bad := gen.String(gen.Constant(rune(-1)), 1, 1)
	if p := panics(func() { bad.Draw(stream(1, 0), 0) }); p == nil || !strings.Contains(p.(string), "scalar") {
		t.Fatalf("drawing rune -1: %v", p)
	}
	toward := gen.Custom(func(*rand.Rand) rune { return 0xE000 }, func(r rune) iter.Seq[rune] {
		return func(yield func(rune) bool) {
			if r == 0xE000 && yield(0xD900) {
				yield('a')
			}
		}
	}, func(rune) bool { return true })
	tree := gen.String(toward, 1, 1).Draw(stream(1, 0), 0)
	if got := children(tree); !slices.Equal(got, []string{"a"}) {
		t.Fatalf("children %q, want the surrogate skipped and \"a\" kept", got)
	}
}

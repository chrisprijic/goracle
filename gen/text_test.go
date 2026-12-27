package gen_test

import (
	"encoding/base64"
	"fmt"
	"iter"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// roundTrips draws from a, takes every value and its smaller ones back, and
// fails when one is not legal or does not come back as itself.
func roundTrips(t *testing.T, a gen.Arbitrary[string], legal func(string) error) {
	t.Helper()
	check := func(s string) gen.Tree[string] {
		t.Helper()
		if err := legal(s); err != nil {
			t.Fatalf("drew %q: %v", s, err)
		}
		back := mustBack(t, a, s)
		if back.Value() != s {
			t.Fatalf("%q comes back as %q", s, back.Value())
		}
		return back
	}
	for i := range 150 {
		tree := a.Draw(stream(1, i), i)
		for c := range check(tree.Value()).Shrinks() {
			if err := legal(c.Value()); err != nil {
				t.Fatalf("%q, taken back, shrinks to %q: %v", tree.Value(), c.Value(), err)
			}
		}
		for c := range tree.Shrinks() {
			check(c.Value())
		}
	}
}

func refuses(t *testing.T, a gen.Arbitrary[string], who string, values ...string) {
	t.Helper()
	for _, s := range values {
		if _, err := a.TakeBack(s); err == nil || !strings.HasPrefix(err.Error(), who+": ") {
			t.Errorf("taking back %q gives the error %v, want one from %s", s, err, who)
		}
	}
}

func TestBase64StringDrawsWhatAnEncoderWrites(t *testing.T) {
	strict := base64.StdEncoding.Strict()
	padded := map[int]bool{}
	roundTrips(t, gen.Base64String(3, 18), func(s string) error {
		if len(s) < 4 || len(s) > 16 {
			return fmt.Errorf("its length is %d", len(s))
		}
		padded[strings.Count(s, "=")] = true
		_, err := strict.DecodeString(s)
		return err
	})
	if len(padded) != 3 {
		t.Errorf("paddings drawn: %v, want 0, 1 and 2", padded)
	}
	refuses(t, gen.Base64String(3, 18), "gen.Base64String", "", "AB==", "AAAA\n", "AAA", "AA-_", strings.Repeat("A", 20))
}

func TestBase64StringRoundsItsLengths(t *testing.T) {
	for _, c := range []struct{ min, max, least, most int }{{0, 0, 0, 0}, {0, 3, 0, 0}, {0, 4, 0, 4}, {1, 4, 4, 4}, {4, 7, 4, 4}, {5, 13, 8, 12}} {
		a := gen.Base64String(c.min, c.max)
		least, most := 1000, 0
		for i := range 300 {
			n := len(a.Draw(stream(1, i), i).Value())
			least, most = min(least, n), max(most, n)
		}
		if least != c.least || most != c.most {
			t.Errorf("lengths [%d, %d] draw %d to %d, want %d to %d", c.min, c.max, least, most, c.least, c.most)
		}
	}
	for want, build := range map[string]func(){
		"gen.Base64String: length range [5, 7] has no multiple of 4":  func() { gen.Base64String(5, 7) },
		"gen.Base64String: length range [-1, 4] is empty or negative": func() { gen.Base64String(-1, 4) },
		"gen.MixedCase: a is the zero Arbitrary":                      func() { gen.MixedCase(gen.Arbitrary[string]{}) },
	} {
		if got := panics(build); got != want {
			t.Errorf("got panic %v, want %s", got, want)
		}
	}
}

func TestBase64StringShrinksToTheSimplestFailure(t *testing.T) {
	for want, fails := range map[string]func(string) bool{
		"AA==": func(s string) bool { return s != "" },
		"/A==": func(s string) bool { return strings.Contains(s, "/") },
	} {
		tree, _ := failing(t, gen.Base64String(0, 40), fails)
		if got, _ := shrink(tree, fails); got.Value() != want {
			t.Errorf("shrinks to %q, want %q", got.Value(), want)
		}
	}
}

func TestMixedCaseChangesNothingButCase(t *testing.T) {
	headers := gen.MixedCase(gen.ConstantFrom("content-type", "ETag", "größe №5"))
	seen := map[string]bool{}
	roundTrips(t, gen.MixedCase(gen.ConstantFrom("content-type", "größe №5")), func(s string) error {
		if low := strings.ToLower(s); low != "content-type" && low != "größe №5" {
			return fmt.Errorf("it is neither string")
		}
		return nil
	})
	for i := range 400 {
		if s := headers.Draw(stream(1, i), i).Value(); strings.EqualFold(s, "etag") {
			seen[s] = true
		}
	}
	if len(seen) != 16 {
		t.Errorf("ETag drawn in %d of its 16 cases", len(seen))
	}
}

// The strings of a need not be valid UTF-8. Their other bytes stay.
func TestMixedCaseKeepsInvalidBytes(t *testing.T) {
	raw := "a\xff\ufffdb"
	roundTrips(t, gen.MixedCase(gen.Constant(raw)), func(s string) error {
		if len(s) != len(raw) || s[1:5] != raw[1:5] {
			return fmt.Errorf("its middle changed")
		}
		return nil
	})
}

// A string without letters is the same in every case, so a judges it once.
func TestMixedCaseAsksOnlyOnceAboutOneString(t *testing.T) {
	asked := 0
	a := gen.Custom(func(*rand.Rand) string { return "1" }, func(string) iter.Seq[string] { return func(func(string) bool) {} },
		func(string) bool { asked++; return false })
	for s, want := range map[string]int{"12": 1, "ab": 2, "aB": 3} {
		asked = 0
		if _, err := gen.MixedCase(a).TakeBack(s); err == nil || asked != want {
			t.Errorf("taking back %q asks %d times and gives %v, want %d and an error", s, asked, err, want)
		}
	}
}

func TestMixedCaseShrinksTheStringThenTheCase(t *testing.T) {
	differs := func(s string) bool { return s != "content-type" }
	tree, _ := failing(t, gen.MixedCase(gen.Constant("content-type")), differs)
	small, _ := shrink(tree, differs)
	upper := strings.IndexFunc(small.Value(), func(c rune) bool { return c >= 'A' && c <= 'Z' })
	if upper < 0 || strings.ToUpper(small.Value()[upper:upper+1])+strings.ToLower(small.Value()[upper+1:]) != small.Value()[upper:] {
		t.Errorf("shrinks to %q, want one letter changed", small.Value())
	}

	letters := gen.MixedCase(gen.String(gen.Integer('a', 'z'), 0, 20))
	both := func(s string) bool { return strings.ToLower(s) != s && strings.ToUpper(s) != s }
	for seed := range uint64(100) {
		tree := letters.Draw(stream(seed, 0), 0)
		if !both(tree.Value()) {
			continue
		}
		if got, _ := shrink(tree, both); got.Value() != "aA" && got.Value() != "Aa" {
			t.Errorf("seed %d shrinks %q to %q", seed, tree.Value(), got.Value())
		}
	}
}

func TestMixedCaseTakesBackFromEitherCase(t *testing.T) {
	a := gen.MixedCase(gen.ConstantFrom("accept", "ETAG", "gZip"))
	for _, s := range []string{"accept", "ACCEPT", "aCCept", "etag", "eTAg", "gZip"} {
		if got := mustBack(t, a, s).Value(); got != s {
			t.Errorf("%q comes back as %q", s, got)
		}
	}
	refuses(t, a, "gen.MixedCase", "accep", "gziP", "")
	// The Kelvin sign is k in lower case, but no case of a drawn k.
	refuses(t, gen.MixedCase(gen.Constant("k")), "gen.MixedCase", "\u212a")
	if kids := children(mustBack(t, a, "Accept")); len(kids) != 1 || kids[0] != "accept" {
		t.Errorf("Accept shrinks to %q, want accept", kids)
	}
}

func TestMixedCaseShrinksToWhatRecursiveDrewInside(t *testing.T) {
	list := gen.Recursive(gen.Constant("x"), func(self gen.Arbitrary[string]) gen.Arbitrary[string] {
		return gen.MixedCase(gen.Map(self, func(s string) string { return "(" + s + ")" }))
	}, 1)
	tree, _ := failing(t, list, func(s string) bool { return len(s) == 3 })
	if kids := children(tree); len(kids) == 0 || kids[0] != "x" {
		t.Errorf("%s shrinks to %q, want x first", tree.Value(), kids)
	}
}

package gen_test

import (
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/chrisprijic/goracle/gen"
)

func matching(pattern string, max int) gen.Arbitrary[string] {
	return gen.StringMatching(regexp.MustCompile(pattern), max)
}

// patterns use every part of a regular expression that can be drawn.
var patterns = []string{
	`^$`, `^a$`, `a`, ``, `^`, `$`, `^a|b$`, `^a$|^b`, `^(a|b|)k$`, `(^|a)b(k|$)`, `(^)a($)`,
	`^a*b+k?$`, `^(ab?){2,3}$`, `^(a?){2}$`, `^a{2,}$`, `^(a*)*$`, `^(a|ab)(k|bk)*$`, `^(a+b*)+$`,
	`^[^a]$`, `^.$`, `^(?s:.)$`, `^\w\W?$`, `^[\x{80}-\x{FFFF}]a$`, `^[^\x00-\x7F]$`, `^\p{Greek}?$`,
	`^(?i)k$`, `(?i)^[a-k]b$`, `(?m)^a$`, `(?m)^`, `(?m)b$`, `(?m)^$`, `(?m)\Aa$`, `(?m)^a\z`, `(?m)^a$\z`,
}

func TestStringMatchingDrawsAndShrinksToMatches(t *testing.T) {
	for _, p := range patterns {
		re, a := regexp.MustCompile(p), matching(p, 6)
		for i := range 60 {
			tree, r := a.Draw(stream(1, i), i), stream(2, i)
			for {
				if v := tree.Value(); !re.MatchString(v) || utf8.RuneCountInString(v) > 6 {
					t.Fatalf("%s: draw %d or one of its shrinks is %q", p, i, v)
				}
				mustBack(t, a, tree.Value())
				kids := slices.Collect(tree.Shrinks())
				if len(kids) == 0 {
					break
				}
				tree = kids[r.IntN(len(kids))]
			}
		}
	}
}

// Go's regexp decides which strings match. The strings are all those of up
// to four runes of a, b, a line break, k and the Kelvin sign, which (?i)k
// matches too.
func TestStringMatchingTakesBackWhatMatches(t *testing.T) {
	texts, last := []string{""}, []string{""}
	for range 4 {
		var next []string
		for _, s := range last {
			for _, c := range []string{"a", "b", "\n", "k", "\u212A"} {
				next = append(next, s+c)
			}
		}
		texts, last = append(texts, next...), next
	}
	for _, p := range patterns {
		re, a := regexp.MustCompile(p), matching(p, 4)
		for _, s := range texts {
			tree, err := a.TakeBack(s)
			if (err == nil) != re.MatchString(s) {
				t.Fatalf("%s: take back %q: %v", p, s, err)
			}
			if err == nil && tree.Value() != s {
				t.Fatalf("%s: %q comes back as %q", p, s, tree.Value())
			}
		}
	}
}

// A drawn string that matches in only one way comes back with the same
// shrinks in the same order.
func TestStringMatchingTakesBackTheTreeItDrew(t *testing.T) {
	a := matching(`^(v|go)\d+(\.\d+){0,2}(-[a-z]+)?$`, 20)
	for i := range 500 {
		drawn := a.Draw(stream(3, i), i)
		if got, want := children(mustBack(t, a, drawn.Value())), children(drawn); !slices.Equal(got, want) {
			t.Fatalf("%q shrinks to %q once taken back, not %q", drawn.Value(), got, want)
		}
	}
}

// Backtracking through every split of these would never end.
func TestStringMatchingTakesBackALongStringSoon(t *testing.T) {
	long := strings.Repeat("a", 100)
	mustBack(t, matching(`^(a|aa)+$`, 100), long)
	if _, err := matching(`^((((a*)*)*)*)*b$`, 100).TakeBack(long); err == nil {
		t.Error("took back a string that does not match")
	}
}

// An empty repeat uses none of the room. If each could be followed by more,
// every level here would multiply the draws by up to 30.
func TestStringMatchingDrawsNestedRepeatsSoon(t *testing.T) {
	for _, p := range []string{`^((((((())*)*)*)*)*)*$`, `^(((((((a|)*)*)*)*)*)*)*$`, `^((((((a?)*)+)*){2,})*)*$`} {
		counts := spread(matching(p, 30))
		if p != `^((((((())*)*)*)*)*)*$` && len(counts) < 5 {
			t.Errorf("%s drew only %v", p, counts)
		}
	}
}

// An empty repeat would shrink away to the same string.
func TestStringMatchingDrawsNoEmptyRepeat(t *testing.T) {
	a := matching(`^(a?b?)*$`, 9)
	for i := range 500 {
		if tree := a.Draw(stream(1, i), i); slices.Contains(children(tree), tree.Value()) {
			t.Fatalf("%q shrinks to itself", tree.Value())
		}
	}
}

func TestStringMatchingDrawsLongGoIntegers(t *testing.T) {
	a := matching(`^[+-]?(0[xX][0-9a-fA-F]+|0[bB][01]+|0[oO]?[0-7]+|0|[1-9][0-9]*)$`, 20)
	long := 0
	for i := range 1000 {
		s := a.Draw(stream(1, i), i).Value()
		if _, ok := new(big.Int).SetString(s, 0); !ok {
			t.Errorf("drew %q", s)
		}
		if len(s) >= 8 {
			long++
		}
	}
	if long < 500 {
		t.Errorf("only %d of 1000 have 8 characters or more", long)
	}
}

// spread is what 3,000 draws hold: how often each string came up.
func spread(a gen.Arbitrary[string]) map[string]int {
	counts := map[string]int{}
	for i := range 3000 {
		counts[a.Draw(stream(1, i), i).Value()]++
	}
	return counts
}

func TestStringMatchingChoosesAlike(t *testing.T) {
	for _, c := range []struct {
		pattern string
		want    []string
	}{
		{`^(ab|bk|kab)$`, []string{"ab", "bk", "kab"}},
		{`^[ac-d]$`, []string{"a", "c", "d"}},
		{`^(?i)k$`, []string{"K", "k", "\u212A"}},
		{`^(a|b|kkkkkkk)$`, []string{"a", "b"}}, // the last has no room
	} {
		counts := spread(matching(c.pattern, 3))
		for _, s := range c.want {
			if share := 3000 / len(c.want); counts[s] < share-200 || counts[s] > share+200 {
				t.Errorf("%s: %q drawn %d times, not about %d", c.pattern, s, counts[s], share)
			}
		}
		if len(counts) != len(c.want) {
			t.Errorf("%s drew %v", c.pattern, counts)
		}
	}
}

func TestStringMatchingPrefersPrintableASCII(t *testing.T) {
	if counts := spread(matching(`^[^a]$`, 1)); len(counts) != 94 || counts[" "] == 0 || counts["~"] == 0 {
		t.Errorf("[^a] drew %d characters: %v", len(counts), counts)
	}
	for s := range spread(matching(`^[^ -~]$`, 1)) {
		if s >= " " && s <= "~" {
			t.Errorf("[^ -~] drew %q", s)
		}
	}
}

// Without anchors a match can have text on both sides, and with (?m) whole
// lines.
func TestStringMatchingDrawsTheTextAround(t *testing.T) {
	for _, c := range []struct{ pattern, form string }{
		{`abc`, `^[ -~]+abc[ -~]+$`},
		{`^abc`, `^abc[ -~]+$`},
		{`(?m)^abc$`, `^[ -~]+\nabc\n[ -~]+$`},
		{`(?m)^abc$`, `^abc$`},
	} {
		form := regexp.MustCompile(c.form)
		n := 0
		for s, count := range spread(matching(c.pattern, 12)) {
			if form.MatchString(s) {
				n += count
			}
		}
		if n < 300 {
			t.Errorf("%s drew only %d of 3000 like %s", c.pattern, n, c.form)
		}
	}
}

// Each part of a pattern gets a long match at times, not only the first.
func TestStringMatchingSharesTheRoom(t *testing.T) {
	first, second := 0, 0
	for s, n := range spread(matching(`^a*b*$`, 20)) {
		if as := strings.Count(s, "a"); as > 10 {
			first += n
		} else if len(s)-as > 10 {
			second += n
		}
	}
	if first < 700 || second < 700 {
		t.Errorf("a is long %d times, and b %d times", first, second)
	}
}

func TestStringMatchingShrinksInOrder(t *testing.T) {
	for _, c := range []struct{ pattern, value, want string }{
		{`^[a-c]{1,3}$`, "cab", `["b" "ab" "cb" "ca" "aab" "bab" "caa"]`},
		{`^(a|bb)-?c$`, "bb-c", `["bbc"]`},
		{`^\w$`, "b", `["0" "J" "T" "Y" "_" "a"]`},
		{`^([a-c]b|a)([a-c])$`, "ab", `["aa"]`},
		{`^[\x{D800}-\x{10FFFF}]$`, "\uE001", `["\ue000"]`},
		{`^.$`, "é", `[" " "\x16" "¯" "Ì" "Û" "â" "æ" "è"]`},
	} {
		if got := fmt.Sprintf("%q", children(mustBack(t, matching(c.pattern, 4), c.value))); got != c.want {
			t.Errorf("%s: %q shrinks to %s, not %s", c.pattern, c.value, got, c.want)
		}
	}
	for seed := range uint64(200) {
		tree := matching(`^\w+@\w+\.com$`, 20).Draw(stream(seed, 0), 0)
		if got, _ := shrink(tree, func(string) bool { return true }); got.Value() != "0@0.com" {
			t.Errorf("seed %d ends at %q", seed, got.Value())
		}
	}
}

func TestStringMatchingTakeBackSaysWhy(t *testing.T) {
	a := matching(`^a+$`, 3)
	for v, want := range map[string]string{
		"ab":    "gen.StringMatching: the value does not match ^a+$",
		"aaaa":  "gen.StringMatching: rune count 4 is outside [0, 3]",
		"a\xff": "gen.StringMatching: the value is not valid UTF-8",
	} {
		if _, err := a.TakeBack(v); err == nil || err.Error() != want {
			t.Errorf("take back %q: got %v, want %s", v, err, want)
		}
	}
}

func TestStringMatchingPanicsOnWhatItCannotDraw(t *testing.T) {
	const anchor = "gen.StringMatching: a ^ or $ inside %s is not at an end of it"
	for pattern, want := range map[string]string{
		`a^b`:                 anchor,
		`a$b`:                 anchor,
		`a(^b)`:               anchor,
		`(a$)b`:               anchor,
		`$^`:                  anchor,
		`(^a)+`:               anchor,
		`(?m)a\n^b`:           anchor,
		`(?m)a$\nb`:           anchor,
		`\bab`:                `gen.StringMatching: cannot draw \b or \B, which are in %s`,
		`a\Bb`:                `gen.StringMatching: cannot draw \b or \B, which are in %s`,
		`[^\x00-\x{10FFFF}]`:  "gen.StringMatching: a part of %s matches nothing",
		`a\x{D800}`:           "gen.StringMatching: a part of %s matches nothing",
		`[\x{D800}-\x{DFFF}]`: "gen.StringMatching: a part of %s matches nothing",
		`^a{3}(b|kk)$`:        "gen.StringMatching: max 3 is below 4, the fewest runes that match %s",
	} {
		if want := fmt.Sprintf(want, pattern); panics(func() { matching(pattern, 3) }) != want {
			t.Errorf("%s: got panic %v, want %s", pattern, panics(func() { matching(pattern, 3) }), want)
		}
	}
	if got := panics(func() { gen.StringMatching(nil, 3) }); got != "gen.StringMatching: nil re" {
		t.Errorf("got panic %v for nil", got)
	}
	posix := regexp.MustCompilePOSIX(`a**`)
	if got := panics(func() { gen.StringMatching(posix, 3) }); got != "gen.StringMatching: error parsing regexp: invalid nested repetition operator: `**`" {
		t.Errorf("got panic %v for a POSIX pattern", got)
	}
}

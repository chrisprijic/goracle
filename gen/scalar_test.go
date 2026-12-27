package gen_test

import (
	"errors"
	"iter"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
	"github.com/chrisprijic/goracle/internal/data"
)

// level panics if anything formats it through its String method.
type level int

func (level) String() string { panic("String ran") }

func TestIntegerShrinksTowardZeroWithinItsRange(t *testing.T) {
	fails := func(v int) bool { return v >= 37 }
	tree, _ := failing(t, gen.Integer(-1000, 1000), fails)
	if got, _ := shrink(tree, fails); got.Value() != 37 {
		t.Fatalf("shrank to %d, want 37", got.Value())
	}
	full := gen.Integer(math.MinInt, math.MaxInt)
	if got, _ := shrink(mustBack(t, full, math.MinInt), func(v int) bool { return v <= -1000 }); got.Value() != -1000 {
		t.Fatalf("MinInt shrank to %d, want -1000", got.Value())
	}
	if got := children(mustBack(t, full, math.MaxInt)); got[0] != 0 || got[1] != math.MaxInt/2+1 {
		t.Fatalf("MaxInt children start %v, want 0 then halfway", got[:2])
	}
	if got := children(mustBack(t, gen.Integer[uint64](0, math.MaxUint64), math.MaxUint64)); got[0] != 0 {
		t.Fatalf("MaxUint64 first child %d, want 0", got[0])
	}
	if got, _ := shrink(mustBack(t, gen.Integer[int8](-128, 127), -128), func(v int8) bool { return v < -100 }); got.Value() != -101 {
		t.Fatalf("int8 shrank to %d, want -101", got.Value())
	}
	if got := children(mustBack(t, gen.Integer(10, 20), 15)); got[0] != 10 {
		t.Fatalf("a range above zero shrinks to %d, want 10", got[0])
	}
	if got := children(mustBack(t, gen.Integer(-20, -10), -15)); got[0] != -10 {
		t.Fatalf("a range below zero shrinks to %d, want -10", got[0])
	}
	if got := children(mustBack(t, gen.Integer(-5, 5), 0)); len(got) != 0 {
		t.Fatalf("zero has children %v", got)
	}
}

// A child carries the last value tried before it, which passed, so its own
// children close the gap to that value instead of starting again from zero,
// as fast-check's shrinkInteger does. A full-width threshold took 1,036
// judgments when every child started again.
func TestIntegerShrinksAfterDraw(t *testing.T) {
	judged := 0
	fails := func(v uint64) bool { judged++; return v >= 1<<63 }
	tree, _ := failing(t, gen.Integer[uint64](0, math.MaxUint64), fails)
	judged = 0
	if got, _ := shrink(tree, fails); got.Value() != 1<<63 || judged > 100 {
		t.Fatalf("shrank to %d after %d judgments", got.Value(), judged)
	}
	// 4 shrinks to 0, 2 and 3. Then 3, one step from its bound 2, tries 2
	// once more without a bound, which shrinks again from zero.
	three, _ := replay(mustBack(t, gen.Integer(0, 10), 4), []int{2})
	if got := children(three); !slices.Equal(got, []int{2}) {
		t.Fatalf("3 bounded by 2 shrinks to %v, want [2]", got)
	}
	two, _ := replay(three, []int{0})
	if got := children(two); !slices.Equal(got, []int{0, 1}) {
		t.Fatalf("the retried bound shrinks to %v, want [0 1]", got)
	}
}

func TestIntegerDrawsTheWholeRange(t *testing.T) {
	seen := map[int8]bool{}
	small := gen.Integer[int8](-128, 127)
	for i := range 5000 {
		seen[small.Draw(stream(1, i), i).Value()] = true
	}
	if len(seen) != 256 {
		t.Fatalf("5000 draws of int8 saw %d values", len(seen))
	}
	var high, low bool
	wide := gen.Integer[uint64](0, math.MaxUint64)
	signedWide := gen.Integer[int64](math.MinInt64, math.MaxInt64)
	var neg, pos bool
	for i := range 64 {
		u := wide.Draw(stream(2, i), i).Value()
		high, low = high || u >= 1<<63, low || u < 1<<63
		s := signedWide.Draw(stream(2, i), i).Value()
		neg, pos = neg || s < 0, pos || s >= 0
	}
	if !high || !low || !neg || !pos {
		t.Fatal("full-width draws stay in one half of the range")
	}
	for i := range 100 {
		if v := gen.Integer[uintptr](3, 3).Draw(stream(3, i), i).Value(); v != 3 {
			t.Fatalf("a one-value range drew %d", v)
		}
	}
}

// Draws lean toward the edges of their range as fast-check's do. Over 1,000
// campaigns of 100 draws on fixed seeds, the share of campaigns that draw
// each bound stays within 5 points of the share fast-check 4.10.2 gives
// over 100,000 campaigns of fc.sample, which draws as fc.check does. The
// slice case is fc.array with size "max", which draws every length up to
// maxLength as Slice does. Uniform draws reach 0 of the integer in 0.01
// percent of campaigns, and length 0 in 63 percent.
func TestDrawsLeanTowardTheEdges(t *testing.T) {
	ints, lists := gen.Integer(0, 1_000_000), gen.Slice(gen.Bool(), 0, 100)
	cases := []struct {
		name         string
		draw         func(seed uint64, i int) int
		max          int
		atMin, atMax float64
	}{
		{"Integer(0, 1000000)", func(s uint64, i int) int { return ints.Draw(stream(s, i), i).Value() }, 1_000_000, 0.6909, 0.4397},
		{"the length of Slice(Bool(), 0, 100)", func(s uint64, i int) int { return len(lists.Draw(stream(s, i), i).Value()) }, 100, 0.9309, 0.5823},
	}
	for _, c := range cases {
		var atMin, atMax int
		var again func() int // draws again the first draw of 0
		for seed := range uint64(1000) {
			var low, high bool
			for i := range 100 {
				v := c.draw(seed, i)
				if v == 0 && again == nil {
					again = func() int { return c.draw(seed, i) }
				}
				low, high = low || v == 0, high || v == c.max
			}
			if low {
				atMin++
			}
			if high {
				atMax++
			}
		}
		for _, s := range []struct {
			bound string
			got   int
			want  float64
		}{{"0", atMin, c.atMin}, {"its max", atMax, c.atMax}} {
			if got := float64(s.got) / 1000; math.Abs(got-s.want) > 0.05 {
				t.Errorf("%s drew %s in %.1f%% of campaigns, fast-check in %.1f%%", c.name, s.bound, 100*got, 100*s.want)
			}
		}
		if again != nil && again() != 0 {
			t.Errorf("%s: a draw of 0 drew %d when drawn again", c.name, again())
		}
	}
}

func TestIntegerTakesBackOnlyItsRange(t *testing.T) {
	_, err := gen.Integer(5, 9).TakeBack(4)
	if err == nil || err.Error() != "gen.Integer: 4 is outside [5, 9]" {
		t.Fatalf("got %v", err)
	}
	if _, err := gen.Integer[level](0, 3).TakeBack(7); err == nil || !strings.Contains(err.Error(), "7 is outside [0, 3]") {
		t.Fatalf("got %v", err)
	}
	mustBack(t, gen.Integer[uint8](0, 255), 255)
}

// Membership is data equality: NaN equals NaN, -0 differs from 0, and nil
// differs from empty.
func TestConstantsTakeBackDataEqualValues(t *testing.T) {
	if got := children(mustBack(t, gen.Bool(), true)); !slices.Equal(got, []bool{false}) {
		t.Fatalf("true shrinks to %v", got)
	}
	if got := children(mustBack(t, gen.Bool(), false)); len(got) != 0 {
		t.Fatalf("false shrinks to %v", got)
	}
	mustBack(t, gen.Constant(math.NaN()), math.NaN())
	if _, err := gen.Constant(0.0).TakeBack(math.Copysign(0, -1)); err == nil || !strings.Contains(err.Error(), "gen.Constant") {
		t.Fatalf("-0 against the constant 0: %v", err)
	}
	if _, err := gen.Constant([]int(nil)).TakeBack([]int{}); err == nil {
		t.Fatal("an empty slice taken back as the constant nil")
	}
	if _, err := gen.Constant((*int)(nil)).TakeBack(new(int)); err == nil {
		t.Fatal("a pointer to zero taken back as the constant nil pointer")
	}
	shared := map[string]int{"a": 1}
	mustBack(t, gen.Constant(shared), map[string]int{"a": 1})
	words := gen.ConstantFrom("a", "b", "c", "d")
	if got := children(mustBack(t, words, "d")); !slices.Equal(got, []string{"a"}) {
		t.Fatalf("d shrinks to %v, want [a]", got)
	}
	if _, err := words.TakeBack("z"); err == nil || !strings.Contains(err.Error(), "gen.ConstantFrom") {
		t.Fatalf("non-member: %v", err)
	}
}

type chain struct{ Next *chain }

// The codec's limit is not a verdict on membership: take-back returns it.
func TestTakeBackReturnsTheCodecLimit(t *testing.T) {
	var deep *chain
	for range 20_000 {
		deep = &chain{Next: deep}
	}
	_, err := gen.Constant(deep).TakeBack(deep)
	if !errors.Is(err, data.ErrLimit) {
		t.Fatalf("got %v", err)
	}
}

func TestCustomShrinksByValueAndTakesBackByMembership(t *testing.T) {
	halves := gen.Custom(
		func(r *rand.Rand) int { return r.IntN(64) },
		func(v int) iter.Seq[int] {
			return func(yield func(int) bool) {
				if v > 0 {
					yield(v / 2)
				}
			}
		},
		func(v int) bool { return v >= 0 && v < 64 },
	)
	got, path := shrink(mustBack(t, halves, 40), func(v int) bool { return v >= 5 })
	if got.Value() != 5 || !slices.Equal(path, []int{0, 0, 0}) {
		t.Fatalf("shrank to %d by %v", got.Value(), path)
	}
	if _, err := halves.TakeBack(64); err == nil || !strings.Contains(err.Error(), "gen.Custom") {
		t.Fatalf("non-member: %v", err)
	}
}

// Registration detects an invalid arbitrary with reflect's IsZero, so every
// constructor must refuse an invalid part instead of building something
// that is neither zero nor usable.
func TestOnlyTheZeroArbitraryIsInvalid(t *testing.T) {
	if !reflect.ValueOf(gen.Arbitrary[int]{}).IsZero() || reflect.ValueOf(gen.Integer(0, 1)).IsZero() {
		t.Fatal("IsZero does not tell the zero Arbitrary from a built one")
	}
	for name, build := range map[string]func(){
		"Integer min above max": func() { gen.Integer(2, 1) },
		"ConstantFrom empty":    func() { gen.ConstantFrom[int]() },
		"Custom nil":            func() { gen.Custom[int](nil, nil, nil) },
		"Float NaN":             func() { gen.Float(math.NaN(), 1) },
		"Float 0 above -0":      func() { gen.Float(0, math.Copysign(0, -1)) },
	} {
		if panics(build) == nil {
			t.Errorf("%s did not panic", name)
		}
	}
}

func TestVariadicArgumentsAreCopied(t *testing.T) {
	vs := []int{11}
	c := gen.ConstantFrom(vs...)
	vs[0] = 22
	if got := c.Draw(stream(1, 0), 0).Value(); got != 11 {
		t.Fatalf("ConstantFrom drew %d after its argument slice changed", got)
	}
}

func TestCharacterSets(t *testing.T) {
	for _, c := range []struct {
		name     string
		set      gen.Arbitrary[rune]
		in, out  []rune // the first of in is where the others shrink to
		distinct int    // the fewest different characters of 3,000 draws
	}{
		{"ASCII", gen.ASCII(), []rune{0, '\n', 'a', 127}, []rune{-1, 128}, 128},
		{"PrintableASCII", gen.PrintableASCII(), []rune{' ', 'a', '~'}, []rune{'\n', 127}, 95},
		{"Rune", gen.Rune(), []rune{0, 'a', 0xD7FF, 0xE000, 0x10FFFF}, []rune{-1, 0xD800, 0xDFFF, 0x110000}, 2000},
	} {
		seen := map[rune]bool{}
		for i := range 3000 {
			v := c.set.Draw(stream(1, i), i).Value()
			seen[v] = true
			mustBack(t, c.set, v)
		}
		if len(seen) < c.distinct {
			t.Errorf("%s drew only %d characters", c.name, len(seen))
		}
		for _, v := range c.in {
			if tree, _ := shrink(mustBack(t, c.set, v), func(rune) bool { return true }); tree.Value() != c.in[0] {
				t.Errorf("%s: %#x shrinks to %#x", c.name, v, tree.Value())
			}
		}
		for _, v := range c.out {
			if _, err := c.set.TakeBack(v); err == nil {
				t.Errorf("%s took back %#x", c.name, v)
			}
		}
	}
}

package gen_test

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

func TestWeightSetsTheShareOfABranch(t *testing.T) {
	letters := gen.OneOf(gen.Weight(6, gen.Constant("a")), gen.Constant("b"), gen.Weight(3, gen.Constant("c")))
	const draws = 10_000
	got := map[string]int{}
	for i := range draws {
		got[letters.Draw(stream(1, i), i).Value()]++
	}
	for letter, tenths := range map[string]int{"a": 6, "b": 1, "c": 3} {
		if want := draws / 10 * tenths; got[letter] < want-200 || got[letter] > want+200 {
			t.Errorf("%s drawn %d times, not about %d", letter, got[letter], want)
		}
	}
	mustBack(t, letters, "c")
}

// A cancellation ends an order early. When every other step comes up more
// often, more orders get to the return.
func TestWeightSetsHowOftenCommandsTryAPart(t *testing.T) {
	returned := func(weight int) int {
		var parts [6]gen.Arbitrary[step]
		for i, s := range []step{"note", "pay", "ship", "deliver", "return", "cancel"} {
			parts[i] = gen.Constant(s)
			if s != "cancel" {
				parts[i] = gen.Weight(weight, parts[i])
			}
		}
		order := gen.Commands("cart", 20, parts[0], parts[1], parts[2], parts[3], parts[4], parts[5])
		n := 0
		for i := range 1000 {
			steps := order.Draw(stream(1, i), i).Value()
			if !legal(steps, "cart") {
				t.Fatalf("draw %d is %v", i, steps)
			}
			if slices.Contains(steps, movement(step("return"))) {
				n++
			}
		}
		return n
	}
	if even, weighted := returned(1), returned(5); weighted < 2*even {
		t.Errorf("%d of 1000 orders reach a return with weights, %d without", weighted, even)
	}
}

// A weight of 1 is the same as none, down to the value of every draw.
func TestWeightOfOneChangesNoDraw(t *testing.T) {
	low, high := gen.Integer(0, 9), gen.Integer(10, 99)
	deposits, withdrawals := gen.StructOf[deposit](gen.Integer(1, 100)), gen.StructOf[withdraw](gen.Integer(1, 100))
	for i := range 200 {
		plain := fmt.Sprint(gen.OneOf(low, high).Draw(stream(1, i), i).Value(),
			gen.Commands(0, 9, deposits, withdrawals).Draw(stream(1, i), i).Value())
		one := fmt.Sprint(gen.OneOf(gen.Weight(1, low), high).Draw(stream(1, i), i).Value(),
			gen.Commands(0, 9, deposits, gen.Weight(1, withdrawals)).Draw(stream(1, i), i).Value())
		if plain != one {
			t.Fatalf("draw %d is %s, but %s without weights", i, one, plain)
		}
	}
}

// Anything but OneOf and Commands would ignore a weight, so it panics.
func TestWeightPanicsWhereItMeansNothing(t *testing.T) {
	heavy, digits := gen.Weight(2, gen.Integer(0, 9)), gen.Integer(0, 9)
	runes := gen.Weight(2, gen.Integer('a', 'z'))
	same := func(n int) int { return n }
	const unused = " has a weight, which only OneOf and Commands use"
	for _, c := range []struct {
		build func()
		want  string
	}{
		{func() { gen.Slice(heavy, 0, 5) }, "gen.Slice: elem" + unused},
		{func() { gen.String(runes, 0, 5) }, "gen.String: runes" + unused},
		{func() { gen.UniqueSlice(heavy, same, 0, 5) }, "gen.UniqueSlice: elem" + unused},
		{func() { gen.MapOf(heavy, digits, 0, 5) }, "gen.MapOf: keys" + unused},
		{func() { gen.MapOf(digits, heavy, 0, 5) }, "gen.MapOf: values" + unused},
		{func() { gen.Ptr(heavy) }, "gen.Ptr: elem" + unused},
		{func() { gen.Filter(heavy, func(int) bool { return true }) }, "gen.Filter: a" + unused},
		{func() { gen.Map(heavy, same) }, "gen.Map: a" + unused},
		{func() { gen.MapBack(heavy, same, func(n int) (int, bool) { return n, true }) }, "gen.MapBack: a" + unused},
		{func() { gen.Chain(heavy, func(int) gen.Arbitrary[int] { return digits }) }, "gen.Chain: a" + unused},
		{func() { gen.Field(func(d *deposit) *int { return &d.Amount }, heavy) }, "gen.Field: a" + unused},
		{func() { gen.StructOf[deposit](heavy) }, "gen.StructOf: part 0" + unused},
		{func() {
			gen.Recursive(heavy, func(self gen.Arbitrary[int]) gen.Arbitrary[int] { return self }, 1)
		}, "gen.Recursive: base" + unused},
		{func() {
			gen.Recursive(digits, func(self gen.Arbitrary[int]) gen.Arbitrary[int] { return gen.Weight(2, self) }, 1)
		}, "gen.Recursive: extend's result" + unused},
		{func() { gen.NoShrink(heavy) }, "gen.NoShrink: a" + unused},
		{func() { gen.LimitShrink(heavy, 1) }, "gen.LimitShrink: a" + unused},
		{func() { gen.NoBias(heavy) }, "gen.NoBias: a" + unused},
		{func() { gen.Clone(heavy, 2) }, "gen.Clone: a" + unused},
		{func() {
			gen.Build(func(d *gen.Draws) int { return gen.Draw(d, heavy) }).Draw(stream(1, 0), 0)
		}, "gen.Draw: a" + unused},
		{func() { gen.Derive[int](heavy) }, "gen.Derive: the rule for int" + unused},
		{func() { gen.Override[deposit]("Amount", heavy) }, "gen.Override: a" + unused},
		{func() { gen.Weight(3, heavy) }, "gen.Weight: a" + unused},
		{func() { gen.Weight(0, digits) }, "gen.Weight: weight 0 is below 1"},
		{func() { gen.Weight(2, gen.Arbitrary[int]{}) }, "gen.Weight: a is the zero Arbitrary"},
		{func() { gen.OneOf(gen.Weight(math.MaxInt, digits), digits) }, "gen.OneOf: the weights add up to more than an int holds"},
		{func() {
			gen.Commands(0, 5, gen.Weight(math.MaxInt, gen.Constant(deposit{1})), gen.Constant(deposit{2}))
		}, "gen.Commands: the weights add up to more than an int holds"},
	} {
		if got := panics(c.build); got != c.want {
			t.Errorf("got panic %v, want %s", got, c.want)
		}
	}
}

package gen_test

import (
	"math"
	"testing"

	"github.com/chrisprijic/goracle/gen"
	"github.com/chrisprijic/goracle/internal/data"
)

var negZero = math.Copysign(0, -1)

// below orders floats as Float's range does, with -0 below 0.
func below(a, b float64) bool {
	return a < b || a == 0 && b == 0 && math.Signbit(a) && !math.Signbit(b)
}

// Draws stay in the range and reach its bounds and zeros. -0 is in a range
// only when min is negative or -0, an infinity only at an infinite bound,
// and NaN never.
func TestFloatDrawsOnlyItsRange(t *testing.T) {
	inf := math.Inf(1)
	for _, c := range []struct {
		draw   func(seed uint64, i int) float64
		lo, hi float64
		reach  []float64
	}{
		{draws(gen.Float(0.0, 1)), 0, 1, []float64{0, 1}},
		{draws(gen.Float(-1, negZero)), -1, negZero, []float64{-1, negZero}},
		{draws(gen.Float(negZero, 0)), negZero, 0, []float64{negZero, 0}},
		{draws(gen.Float(1e300, inf)), 1e300, inf, []float64{1e300, math.MaxFloat64, inf}},
		{draws(gen.Float(-inf, inf)), -inf, inf, []float64{-inf, negZero, 0, inf}},
		{draws(gen.Float(float32(-inf), float32(inf))), -inf, inf, []float64{-inf, -math.MaxFloat32, negZero, 0, inf}},
		{draws(gen.Float[float32](-0.1, 0.1)), float64(float32(-0.1)), float64(float32(0.1)), []float64{negZero, 0}},
	} {
		reached := map[string]bool{}
		for i := range 2000 {
			v := c.draw(1, i)
			if math.IsNaN(v) || below(v, c.lo) || below(c.hi, v) {
				t.Fatalf("[%g, %g] drew %g", c.lo, c.hi, v)
			}
			reached[encode(v)] = true
		}
		for _, v := range c.reach {
			if !reached[encode(v)] {
				t.Errorf("[%g, %g] never drew %g in 2000 draws", c.lo, c.hi, v)
			}
		}
	}
}

func draws[T float32 | float64](a gen.Arbitrary[T]) func(uint64, int) float64 {
	return func(seed uint64, i int) float64 { return float64(a.Draw(stream(seed, i), i).Value()) }
}

// Shrinking prefers a short whole number to a long fraction, and a fraction
// with few binary digits to one with many. fast-check 4.10.2's double,
// which shrinks the value's index toward 0, ends at the bound itself or at
// the smallest positive double: 37.3 for x >= 37.3, 5e-324 for x != 0, for
// 0 < x < 1, for a fraction and for 0 < x < 1e-300, and
// 10000000000.000002 for |x| > 1e10.
func TestFloatShrinksToSimpleValues(t *testing.T) {
	full := gen.Float(math.Inf(-1), math.Inf(1))
	for _, c := range []struct {
		name  string
		a     gen.Arbitrary[float64]
		fails func(float64) bool
		want  float64 // up to sign
	}{
		{"x >= 37.3", full, func(x float64) bool { return x >= 37.3 }, 38},
		{"x != 0", full, func(x float64) bool { return x != 0 }, 1},
		{"0 < x < 1", full, func(x float64) bool { return x > 0 && x < 1 }, 0.5},
		{"a fraction", full, func(x float64) bool { return x != math.Trunc(x) && !math.IsInf(x, 0) }, 0.5},
		{"|x| > 1e10", full, func(x float64) bool { return math.Abs(x) > 1e10 }, 10_000_000_001},
		{"0 < x < 1e-300", full, func(x float64) bool { return x > 0 && x < 1e-300 }, math.Ldexp(1, -997)},
		{"x*x overflows", full, func(x float64) bool { return math.IsInf(x*x, 0) }, math.Ldexp(1, 512)},
		{"the sign bit", gen.Float(-1.0, 1), math.Signbit, negZero},
		{"x > 12.3 in [10.25, 20]", gen.Float(10.25, 20), func(x float64) bool { return x > 12.3 }, 13},
		{"anything in [0.1, 0.2]", gen.Float(0.1, 0.2), func(float64) bool { return true }, 0.125},
	} {
		tree, _ := failing(t, c.a, c.fails)
		judged := 0
		got, _ := shrink(tree, func(x float64) bool { judged++; return c.fails(x) })
		if v := got.Value(); math.Abs(v) != math.Abs(c.want) || math.Signbit(c.want) && !math.Signbit(v) || judged > 100 {
			t.Errorf("%s: %g shrank to %g after %d judgments, want %g", c.name, tree.Value(), v, judged, c.want)
		}
	}
	single := gen.Float(float32(math.Inf(-1)), float32(math.Inf(1)))
	fails := func(x float32) bool { return x >= 37.3 }
	tree, _ := failing(t, single, fails)
	if got, _ := shrink(tree, fails); got.Value() != 38 {
		t.Errorf("float32 %g shrank to %g, want 38", tree.Value(), got.Value())
	}
}

// A value taken back has the tree it was drawn with. Float refuses NaN and
// a value outside its range, where -0 is outside a range that starts at 0.
func TestFloatTakesBackItsRange(t *testing.T) {
	wide, single := gen.Float(-1e6, math.Inf(1)), gen.Float(float32(-1), 1)
	for i := range 200 {
		drawn := wide.Draw(stream(2, i), i)
		back := mustBack(t, wide, drawn.Value())
		if !data.Equal(back.Value(), drawn.Value()) || !data.Equal(children(back), children(drawn)) {
			t.Fatalf("%g took back as %g with other children", drawn.Value(), back.Value())
		}
		small := single.Draw(stream(2, i), i)
		if !data.Equal(children(mustBack(t, single, small.Value())), children(small)) {
			t.Fatalf("float32 %g took back with other children", small.Value())
		}
	}
	for _, c := range []struct {
		a    gen.Arbitrary[float64]
		v    float64
		want string
	}{
		{gen.Float(0.0, 1), math.NaN(), "gen.Float: NaN is outside [0, 1]"},
		{gen.Float(0.0, 1), negZero, "gen.Float: -0 is outside [0, 1]"},
		{gen.Float(0.0, 1), math.Nextafter(1, 2), "gen.Float: 1.0000000000000002 is outside [0, 1]"},
		{gen.Float(-1e6, 1e6), math.Inf(1), "gen.Float: +Inf is outside [-1e+06, 1e+06]"},
	} {
		if _, err := c.a.TakeBack(c.v); err == nil || err.Error() != c.want {
			t.Errorf("take back %g: got %v, want %s", c.v, err, c.want)
		}
	}
	mustBack(t, gen.Float(math.Inf(-1), 0), math.Inf(-1))
	mustBack(t, gen.OneOf(gen.Float(0.0, 1), gen.Constant(math.NaN())), math.NaN())
}

// Float draws over the values the type represents as fast-check's double
// and float do. Over 1,000 campaigns of 100 draws on fixed seeds, the share
// of campaigns that draw each kind of value stays within 5 points of the
// share fast-check 4.10.2 gives over 100,000 campaigns of fc.sample, with
// noNaN set. About 1 draw in 100 of the float64 falls between 0.001 and
// 1,000,000.
func TestFloatDrawsSpreadAsFastCheck(t *testing.T) {
	kinds := []struct {
		name string
		is   func(x, max, normal, huge float64) bool
	}{
		{"0", func(x, _, _, _ float64) bool { return x == 0 }},
		{"-0", func(x, _, _, _ float64) bool { return x == 0 && math.Signbit(x) }},
		{"an infinity", func(x, _, _, _ float64) bool { return math.IsInf(x, 0) }},
		{"the largest finite magnitude", func(x, max, _, _ float64) bool { return math.Abs(x) == max }},
		{"a subnormal", func(x, _, normal, _ float64) bool { return x != 0 && math.Abs(x) < normal }},
		{"a magnitude in [0.001, 1000000]", func(x, _, _, _ float64) bool { return math.Abs(x) >= 1e-3 && math.Abs(x) <= 1e6 }},
		{"a huge finite magnitude", func(x, _, _, huge float64) bool { return !math.IsInf(x, 0) && math.Abs(x) > huge }},
	}
	inf := math.Inf(1)
	for _, c := range []struct {
		name              string
		draw              func(uint64, int) float64
		max, normal, huge float64
		want              []float64
	}{
		{"Float(-Inf, +Inf)", draws(gen.Float(-inf, inf)), math.MaxFloat64, 0x1p-1022, 1e300,
			[]float64{0.6949, 0.4453, 0.4400, 0.4395, 1, 0.6170, 1}},
		{"float32 Float(-Inf, +Inf)", draws(gen.Float(float32(-inf), float32(inf))), math.MaxFloat32, 0x1p-126, 1e30,
			[]float64{0.5349, 0.3161, 0.3116, 0.3097, 1, 0.9996, 1}},
	} {
		hits := make([]int, len(kinds))
		for seed := range uint64(1000) {
			seen := make([]bool, len(kinds))
			for i := range 100 {
				x := c.draw(seed, i)
				for k, kind := range kinds {
					seen[k] = seen[k] || kind.is(x, c.max, c.normal, c.huge)
				}
			}
			for k := range kinds {
				if seen[k] {
					hits[k]++
				}
			}
		}
		for k, kind := range kinds {
			if got := float64(hits[k]) / 1000; math.Abs(got-c.want[k]) > 0.05 {
				t.Errorf("%s drew %s in %.1f%% of campaigns, fast-check in %.1f%%", c.name, kind.name, 100*got, 100*c.want[k])
			}
		}
	}
}

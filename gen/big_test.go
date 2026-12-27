package gen_test

import (
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/gen"
)

func number(digits string) *big.Int {
	n, ok := new(big.Int).SetString(digits, 10)
	if !ok {
		panic(digits + " is not a number")
	}
	return n
}

// outline prints a tree down to a depth.
func outline[T any](tree gen.Tree[T], depth int) string {
	s := fmt.Sprint(tree.Value())
	if depth > 0 {
		for c := range tree.Shrinks() {
			s += " (" + outline(c, depth-1) + ")"
		}
	}
	return s
}

func TestBigIntShrinksAsIntegerDoes(t *testing.T) {
	for _, bounds := range [][2]int64{{-50, 200}, {7, 90}, {-90, -7}, {0, 30}, {5, 5}} {
		small, large := gen.Integer(bounds[0], bounds[1]), gen.BigInt(big.NewInt(bounds[0]), big.NewInt(bounds[1]))
		for v := bounds[0]; v <= bounds[1]; v += 1 + (bounds[1]-bounds[0])/20 {
			if got, want := outline(mustBack(t, large, big.NewInt(v)), 4), outline(mustBack(t, small, v), 4); got != want {
				t.Fatalf("%d in %v shrinks as %s, want %s", v, bounds, got, want)
			}
		}
	}
}

func TestBigIntDrawsItsWholeRange(t *testing.T) {
	low, high := number("-1000000000000000000000000000000"), number("2000000000000000000000000000000")
	third := number("1000000000000000000000000000000")
	thirds, near := [3]int{}, saw{}
	a := gen.BigInt(low, high)
	const draws = 6000
	for i := range draws {
		even := gen.NoBias(a).Draw(stream(1, i), i).Value()
		if even.Cmp(low) < 0 || even.Cmp(high) > 0 {
			t.Fatalf("drew %v", even)
		}
		thirds[new(big.Int).Div(new(big.Int).Sub(even, low), third).Int64()]++
		v := a.Draw(stream(1, i), 0).Value()
		for _, edge := range []*big.Int{low, high, new(big.Int)} {
			if new(big.Int).Sub(v, edge).CmpAbs(big.NewInt(31)) <= 0 {
				near.note(edge.String(), true)
				near.note("just below 0", edge.Sign() == 0 && v.Sign() < 0)
			}
		}
	}
	for i, n := range thirds {
		if n < draws/3-200 || n > draws/3+200 {
			t.Errorf("third %d of the range came up %d times of %d", i, n, draws)
		}
	}
	for edge, share := range map[string]int{"0": 3, low.String(): 12, high.String(): 12} {
		if want := draws / share; near[edge] < want*4/5 || near[edge] > want*6/5 {
			t.Errorf("%d draws near %s, want about %d", near[edge], edge, want)
		}
	}
	if below := near["just below 0"]; below < near["0"]/3 || below > near["0"]*2/3 {
		t.Errorf("%d of the %d draws near 0 are below it, want about half", below, near["0"])
	}
	for _, v := range []int64{-3, 0, 3} { // every value of a short range
		seen := saw{}
		for i := range 200 {
			seen.note(gen.BigInt(big.NewInt(v-1), big.NewInt(v+1)).Draw(stream(1, i), i).Value().String(), true)
		}
		if len(seen) != 3 {
			t.Errorf("[%d, %d] draws %v", v-1, v+1, seen)
		}
	}
}

func TestBigIntDrawsNearTheBoundNearestZeroMoreOften(t *testing.T) {
	low, high := number("1000000000000000000000"), number("9000000000000000000000")
	for _, c := range []struct{ min, max, near *big.Int }{{low, high, low}, {new(big.Int).Neg(high), new(big.Int).Neg(low), new(big.Int).Neg(low)}} {
		near, far := 0, 0
		for i := range 3000 {
			v := gen.BigInt(c.min, c.max).Draw(stream(1, i), 0).Value()
			if gap := new(big.Int).Sub(v, c.near); gap.CmpAbs(big.NewInt(22)) <= 0 {
				near++
			} else if new(big.Int).Sub(v, c.min).CmpAbs(big.NewInt(22)) <= 0 || new(big.Int).Sub(v, c.max).CmpAbs(big.NewInt(22)) <= 0 {
				far++
			}
		}
		if near < 800 || near > 1200 || far < 400 || far > 600 {
			t.Errorf("[%v, %v]: %d draws near %v and %d at the other end, want about 1000 and 500", c.min, c.max, near, c.near, far)
		}
	}
}

func TestBigIntFindsTheSmallestFailure(t *testing.T) {
	limit := number("1000000000000000000000000000000")
	a := gen.BigInt(new(big.Int).Neg(limit), new(big.Int).Mul(limit, limit))
	above := func(v *big.Int) bool { return v.Cmp(limit) > 0 }
	tree, _ := failing(t, a, above)
	if got, _ := shrink(tree, above); got.Value().String() != "1000000000000000000000000000001" {
		t.Errorf("shrinks to %v", got.Value())
	}
}

// A test that changes a number it was given, or a bound, changes no other.
func TestBigIntValuesAreCopies(t *testing.T) {
	low, high := big.NewInt(-100), big.NewInt(100)
	a := gen.BigInt(low, high)
	want := outline(mustBack(t, a, big.NewInt(80)), 3)
	given := big.NewInt(80)
	tree := mustBack(t, a, given)
	for _, n := range []*big.Int{low, high, given, tree.Value()} {
		n.SetInt64(-7)
	}
	for c := range tree.Shrinks() {
		c.Value().SetInt64(-7)
	}
	if got := outline(mustBack(t, a, big.NewInt(80)), 3); got != want {
		t.Errorf("80 shrinks as %s, want %s", got, want)
	}
	if got := outline(tree, 3); got != strings.Replace(want, "80", "-7", 1) {
		t.Errorf("the value that was changed shrinks as %s, want %s", got, want)
	}
}

func TestDateDrawsTimesInRange(t *testing.T) {
	newYork := time.FixedZone("EST", -5*60*60)
	low, high := time.Date(1969, 7, 20, 20, 17, 40, 999, newYork), time.Date(2031, 1, 2, 3, 4, 5, 6, time.UTC)
	dates := gen.Date(low, high)
	seen := saw{}
	for i := range 2000 {
		tree := dates.Draw(stream(1, i), i)
		d := tree.Value()
		if d.Before(low) || d.After(high) || d.Location() != time.UTC {
			t.Fatalf("drew %v", d)
		}
		if got := mustBack(t, dates, d); got.Value() != d || outline(got, 1) != outline(tree, 1) {
			t.Fatalf("%v comes back as %v", d, got.Value())
		}
		for what, edge := range map[string]time.Time{"min": low, "max": high, "1970": time.Unix(0, 0)} {
			seen.note(what, d.Sub(edge).Abs() < 20)
		}
		seen.note("nanoseconds", d.Nanosecond()%1000 != 0)
	}
	if len(seen) != 4 {
		t.Errorf("drew only %v", seen)
	}
}

func TestDateReachesFarTimes(t *testing.T) {
	first, last := time.Time{}, time.Date(200_000_000_000, 12, 31, 23, 59, 59, 999999999, time.UTC)
	dates := gen.Date(first, last)
	for _, d := range []time.Time{first, last} {
		if got := mustBack(t, dates, d).Value(); got != d {
			t.Errorf("%v comes back as %v", d, got)
		}
	}
	if got := gen.Date(first, first).Draw(stream(1, 0), 0).Value(); !got.IsZero() {
		t.Errorf("drew %v, want the zero time", got)
	}
}

func TestDateShrinksToward1970(t *testing.T) {
	year := func(y int) time.Time { return time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC) }
	for _, c := range []struct {
		min, max time.Time
		fails    func(time.Time) bool
		want     time.Time
	}{
		{year(1000), year(9999), func(time.Time) bool { return true }, year(1970)},
		{year(1000), year(9999), func(d time.Time) bool { return d.Year() > 2000 }, year(2001)},
		{year(1000), year(9999), func(d time.Time) bool { return d.Year() < 1970 }, year(1970).Add(-1)},
		{year(2024), year(2025), func(time.Time) bool { return true }, year(2024)},
		{year(1800), year(1900), func(time.Time) bool { return true }, year(1900)},
	} {
		tree, _ := failing(t, gen.Date(c.min, c.max), c.fails)
		if got, _ := shrink(tree, c.fails); got.Value() != c.want {
			t.Errorf("shrinks to %v, want %v", got.Value(), c.want)
		}
	}
}

func TestBigIntAndDateRefuse(t *testing.T) {
	five, nine := big.NewInt(5), big.NewInt(9)
	noon := time.Date(2024, 5, 6, 12, 0, 0, 0, time.UTC)
	later := noon.Add(1)
	numbers, dates := gen.BigInt(five, nine), gen.Date(noon, later)
	const zone = "gen.Date: the time is not in UTC; use its UTC method"
	back := func(v *big.Int) error { _, err := numbers.TakeBack(v); return err }
	date := func(d time.Time) error { _, err := dates.TakeBack(d); return err }
	for _, c := range []struct {
		got  any
		want string
	}{
		{back(nil), "gen.BigInt: the value is nil"},
		{back(big.NewInt(4)), "gen.BigInt: 4 is outside [5, 9]"},
		{back(big.NewInt(10)), "gen.BigInt: 10 is outside [5, 9]"},
		{date(noon.Add(-1)), "gen.Date: 2024-05-06T11:59:59.999999999Z is outside [2024-05-06T12:00:00Z, 2024-05-06T12:00:00.000000001Z]"},
		{date(noon.Add(2)), "gen.Date: 2024-05-06T12:00:00.000000002Z is outside [2024-05-06T12:00:00Z, 2024-05-06T12:00:00.000000001Z]"},
		{date(noon.In(time.FixedZone("CET", 3600))), zone},
		{date(time.Now()), zone},
		{panics(func() { gen.BigInt(nine, five) }), "gen.BigInt: min 9 is above max 5"},
		{panics(func() { gen.BigInt(nil, five) }), "gen.BigInt: nil bound"},
		{panics(func() { gen.BigInt(five, nil) }), "gen.BigInt: nil bound"},
		{panics(func() { gen.Date(later, noon) }), "gen.Date: min 2024-05-06T12:00:00.000000001Z is after max 2024-05-06T12:00:00Z"},
	} {
		if fmt.Sprint(c.got) != c.want {
			t.Errorf("got %v, want %s", c.got, c.want)
		}
	}
}

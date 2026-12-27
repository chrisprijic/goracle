package gen_test

import (
	"fmt"
	"iter"
	"math"
	"math/big"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

var nested = gen.Slice(gen.Slice(gen.Ptr(gen.Integer(0, 99)), 0, 3), 0, 3)

func TestCloneDrawsEqualCopiesThatShrinkTogether(t *testing.T) {
	same := func(v [][][]*int) {
		t.Helper()
		if len(v) != 3 || !reflect.DeepEqual(v[0], v[1]) || !reflect.DeepEqual(v[0], v[2]) {
			t.Fatalf("the copies are %v", v)
		}
	}
	clones := gen.Clone(nested, 3)
	for i := range 100 {
		tree := clones.Draw(stream(1, i), i)
		same(tree.Value())
		var one [][][]*int
		for c := range mustBack(t, nested, tree.Value()[0]).Shrinks() {
			one = append(one, c.Value())
		}
		for _, from := range []gen.Tree[[][][]*int]{tree, mustBack(t, clones, tree.Value())} {
			k := 0
			for c := range from.Shrinks() {
				same(c.Value())
				if k == len(one) || !reflect.DeepEqual(c.Value()[0], one[k]) {
					t.Fatalf("shrink %d is %v, not the one of a single value", k, c.Value()[0])
				}
				k++
			}
			if k != len(one) {
				t.Fatalf("%d shrinks, want the %d of a single value", k, len(one))
			}
		}
	}
}

func TestCloneShrinksToTheSmallestFailure(t *testing.T) {
	clones := gen.Clone(gen.Slice(gen.Integer(0, 99), 0, 6), 2)
	fails := func(v [][]int) bool { return len(v[0]) >= 2 && v[1][1] >= 10 }
	tree, seed := failing(t, clones, fails)
	if got, _ := shrink(tree, fails); fmt.Sprint(got.Value()) != "[[0 10] [0 10]]" {
		t.Errorf("seed %d shrinks to %v", seed, got.Value())
	}
}

func TestCloneGivesEachCopyItsOwnMemory(t *testing.T) {
	clones := gen.Clone(gen.Slice(gen.Integer(1, 99), 1, 6), 2)
	check := func(v [][]int) {
		t.Helper()
		before := slices.Clone(v[1])
		clear(v[0])
		if !slices.Equal(v[1], before) {
			t.Fatalf("a change to one copy changed the other to %v", v[1])
		}
	}
	for i := range 20 {
		tree := clones.Draw(stream(1, i), i)
		for c := range tree.Shrinks() {
			check(c.Value())
		}
		check(tree.Value())
	}
	custom := gen.Custom(func(*rand.Rand) []int { return nil }, func([]int) iter.Seq[[]int] { return func(func([]int) bool) {} }, func([]int) bool { return true })
	given := []int{1, 2}
	check(mustBack(t, gen.Clone(custom, 2), [][]int{given, given}).Value())
}

func TestCloneInsideRecursiveShrinksToTheValueInside(t *testing.T) {
	pairs := gen.Recursive(gen.Constant[any]("x"), func(self gen.Arbitrary[any]) gen.Arbitrary[[]any] { return gen.Clone(self, 2) }, 3)
	fails := func(v any) bool { _, ok := v.([]any); return ok }
	tree, seed := failing(t, pairs, func(v any) bool { return strings.Count(fmt.Sprint(v), "x") == 8 })
	if got, _ := shrink(tree, fails); fmt.Sprint(got.Value()) != "[x x]" {
		t.Errorf("seed %d shrinks to %v, want [x x]", seed, got.Value())
	}
}

func TestCloneTakesBackOnlyEqualCopies(t *testing.T) {
	clones := gen.Clone(gen.Integer(0, 9), 2)
	for want, v := range map[string][]int{
		"gen.Clone: length 0 is not 2":             nil,
		"gen.Clone: length 3 is not 2":             {1, 1, 1},
		"gen.Clone: values 0 and 1 differ":         {1, 2},
		"gen.Integer at [0]: 10 is outside [0, 9]": {10, 10},
	} {
		if _, err := clones.TakeBack(v); err == nil || err.Error() != want {
			t.Errorf("taking back %v gives the error %v, want %s", v, err, want)
		}
	}
	none := gen.Clone(gen.Integer(0, 9), 0)
	if v := none.Draw(stream(1, 0), 0).Value(); v == nil || len(v) != 0 {
		t.Errorf("no copies are %#v", v)
	}
	if v := mustBack(t, none, nil).Value(); v != nil {
		t.Errorf("nil comes back as %#v", v)
	}
}

// equalInputs holds two values that are the same data and yet not alike: NaNs
// with other bits, and one pointer twice against two pointers.
type equalInputs struct {
	Rate float64
	A, B *int
}

func TestCloneTakesBackEqualValuesThatShrinkApart(t *testing.T) {
	odd := gen.Custom(func(*rand.Rand) equalInputs { return equalInputs{} }, func(v equalInputs) iter.Seq[equalInputs] {
		return func(yield func(equalInputs) bool) {
			if v.A == nil {
				return
			}
			if v.A != v.B && !yield(equalInputs{Rate: 1}) {
				return
			}
			yield(equalInputs{Rate: float64(math.Float64bits(v.Rate) % 8)})
		}
	}, func(equalInputs) bool { return true })
	n, m := 5, 5
	first := equalInputs{math.Float64frombits(0x7ff8000000000001), &n, &n}
	second := equalInputs{math.Float64frombits(0x7ff8000000000002), &n, &m}
	for _, v := range [][]equalInputs{{first, second}, {second, first}} {
		for c := range mustBack(t, gen.Clone(odd, 2), v).Shrinks() {
			if got := c.Value(); got[0] != got[1] {
				t.Errorf("shrinks to %v", got)
			}
		}
	}
	if _, err := gen.Clone(gen.Constant(big.NewInt(1)), 1).TakeBack([]*big.Int{big.NewInt(1)}); err == nil || !strings.HasPrefix(err.Error(), "gen.Clone: the value is not data") {
		t.Errorf("a value that is not data gives the error %v", err)
	}
}

func TestClonePanicsOnABadCall(t *testing.T) {
	if got := panics(func() { gen.Clone(gen.Bool(), -1) }); got != "gen.Clone: n -1 is negative" {
		t.Errorf("got panic %v", got)
	}
}

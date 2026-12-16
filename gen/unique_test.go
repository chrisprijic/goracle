package gen_test

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
	"github.com/chrisprijic/goracle/internal/data"
)

func self[T any](v T) T { return v }

func distinctInts(v []int) bool {
	return len(slices.Compact(slices.Sorted(slices.Values(v)))) == len(v)
}

// A small domain draws: 8 or even 10 distinct values out of 10 never fail.
// An element with too few distinct keys for min panics with the reason.
func TestUniqueSliceDrawsDistinctKeys(t *testing.T) {
	for _, c := range []struct {
		a        gen.Arbitrary[[]int]
		min, max int
	}{
		{gen.UniqueSlice(gen.Integer(0, 9), self[int], 8, 8), 8, 8},
		{gen.UniqueSlice(gen.Integer(0, 9), self[int], 10, 10), 10, 10},
		{gen.UniqueSlice(gen.Integer(0, 9), self[int], 0, 20), 0, 10},
	} {
		for seed := range uint64(5) {
			for i := range 1000 {
				v := c.a.Draw(stream(seed, i), i).Value()
				if v == nil || len(v) < c.min || len(v) > c.max || !distinctInts(v) {
					t.Fatalf("[%d, %d] drew %v", c.min, c.max, v)
				}
			}
		}
	}
	byLength := gen.UniqueSlice(gen.Slice(gen.Integer(0, 3), 0, 3), func(v []int) int { return len(v) }, 0, 6)
	for i := range 1000 {
		lens := map[int]bool{}
		for _, v := range byLength.Draw(stream(6, i), i).Value() {
			if lens[len(v)] {
				t.Fatalf("two elements of length %d", len(v))
			}
			lens[len(v)] = true
		}
	}
	few := gen.UniqueSlice(gen.Bool(), self[bool], 3, 3)
	if msg := panics(func() { few.Draw(stream(1, 0), 0) }); msg == nil || !strings.Contains(msg.(string), "too few distinct keys") {
		t.Fatalf("3 distinct bools: got panic %v", msg)
	}
}

// Every value a shrink judges keeps its keys distinct. fast-check 4.10.2's
// uniqueArray, on the same fault over 1,000 seeds, ends at [0,1,5] in 45
// percent of them with a median of 28 judgments. Over the same number of
// campaigns UniqueSlice ends there in 45 percent with a median of 29.
func TestUniqueSliceShrinksKeepingKeysDistinct(t *testing.T) {
	fails := func(v []int) bool { return len(v) >= 3 && slices.ContainsFunc(v, func(x int) bool { return x >= 5 }) }
	tree, _ := failing(t, gen.UniqueSlice(gen.Integer(0, 9), self[int], 0, 10), fails)
	got, _ := shrink(tree, func(v []int) bool {
		if !distinctInts(v) {
			t.Fatalf("judged %v", v)
		}
		return fails(v)
	})
	if v := slices.Sorted(slices.Values(got.Value())); !slices.Equal(v, []int{0, 1, 5}) {
		t.Fatalf("%v shrank to %v, want 0, 1 and 5", tree.Value(), got.Value())
	}
}

func TestUniqueSliceTakesBackDistinctKeys(t *testing.T) {
	ints := gen.UniqueSlice(gen.Integer(0, 9), self[int], 0, 5)
	for i := range 200 {
		drawn := ints.Draw(stream(3, i), i)
		back := mustBack(t, ints, drawn.Value())
		if !data.Equal(back.Value(), drawn.Value()) || !data.Equal(children(back), children(drawn)) {
			t.Fatalf("%v took back as %v with other children", drawn.Value(), back.Value())
		}
	}
	if v := mustBack(t, ints, nil).Value(); v != nil {
		t.Fatalf("nil took back as %#v", v)
	}
	for _, c := range []struct {
		v    []int
		want string
	}{
		{[]int{4, 1, 4}, "gen.UniqueSlice: elements 0 and 2 have the same key"},
		{[]int{1, 12}, "gen.Integer at [1]: 12 is outside [0, 9]"},
		{[]int{0, 1, 2, 3, 4, 5}, "gen.UniqueSlice: length 6 is outside [0, 5]"},
	} {
		if _, err := ints.TakeBack(c.v); err == nil || err.Error() != c.want {
			t.Errorf("take back %v: got %v, want %s", c.v, err, c.want)
		}
	}
	// key sees only elements that the element grammar takes back.
	first := gen.UniqueSlice(gen.Slice(gen.Integer(0, 9), 1, 3), func(v []int) int { return v[0] }, 0, 5)
	if _, err := first.TakeBack([][]int{{}}); err == nil {
		t.Error("took back an element that is too short")
	}
	// Two pointers to equal data take back as one.
	a, b := new(int), new(int)
	same := gen.UniqueSlice(gen.ConstantFrom(a, b), func(p *int) *int { return p }, 0, 2)
	if _, err := same.TakeBack([]*int{a, b}); err == nil {
		t.Error("took back two elements that would shrink to one key")
	}
}

func TestMapOfDrawsItsRange(t *testing.T) {
	small := gen.MapOf(gen.Integer(0, 9), gen.Integer(-5, 5), 2, 20)
	all := gen.MapOf(gen.Integer(0, 9), gen.Bool(), 10, 10)
	set := gen.MapOf(gen.Integer(0, 99), gen.Constant(struct{}{}), 0, 10)
	for i := range 2000 {
		m := small.Draw(stream(4, i), i).Value()
		if len(m) < 2 || len(m) > 10 {
			t.Fatalf("drew %v", m)
		}
		for k, v := range m {
			if k < 0 || k > 9 || v < -5 || v > 5 {
				t.Fatalf("drew %v", m)
			}
		}
		if m := all.Draw(stream(4, i), i).Value(); len(m) != 10 {
			t.Fatalf("10 keys of 10 drew %v", m)
		}
		if s := set.Draw(stream(4, i), i).Value(); s == nil || len(s) > 10 {
			t.Fatalf("set drew %v", s)
		}
	}
}

// A map shrinks and takes back in an order of its own, never Go's, so
// taking one back twice gives the same tree. fast-check 4.10.2's map, on
// the same fault over 1,000 seeds, ends at {5: 3} in 59 percent of them
// with a median of 17 judgments, and MapOf in 60 percent with 16.
func TestMapOfTakesBackAndShrinksInKeyOrder(t *testing.T) {
	maps := gen.MapOf(gen.Integer(0, 9), gen.Integer(0, 9), 0, 10)
	for i := range 200 {
		drawn := maps.Draw(stream(5, i), i)
		first, second := mustBack(t, maps, drawn.Value()), mustBack(t, maps, drawn.Value())
		if !data.Equal(first.Value(), drawn.Value()) || !data.Equal(children(first), children(second)) {
			t.Fatalf("%v took back as %v, or as two trees", drawn.Value(), first.Value())
		}
	}
	fails := func(m map[int]int) bool {
		for k, v := range m {
			if k >= 5 && v%2 == 1 {
				return true
			}
		}
		return false
	}
	tree, _ := failing(t, maps, fails)
	if got, _ := shrink(tree, fails); len(got.Value()) != 1 || got.Value()[5]%2 != 1 {
		t.Fatalf("%v shrank to %v, want key 5 with an odd value", tree.Value(), got.Value())
	}
	twoNaN := map[float64]int{math.NaN(): 1}
	twoNaN[math.NaN()] = 2
	type ref struct{ c chan int }
	for _, c := range []struct {
		take func() error
		want string
	}{
		{func() error { _, err := maps.TakeBack(map[int]int{3: 12}); return err }, "gen.Integer at [3]: 12 is outside [0, 9]"},
		{func() error { _, err := maps.TakeBack(map[int]int{12: 3}); return err }, "gen.Integer at [12]: 12 is outside [0, 9]"},
		{func() error {
			_, err := gen.MapOf(gen.Integer(0, 9), gen.Integer(0, 9), 1, 3).TakeBack(nil)
			return err
		}, "gen.MapOf: size 0 is outside [1, 3]"},
		{func() error {
			_, err := gen.MapOf(gen.Float(math.Inf(-1), math.Inf(1)), gen.Integer(0, 9), 0, 3).TakeBack(twoNaN)
			return err
		}, `gen.MapOf: two keys encode as "NaN", so the map has no fixed order`},
		{func() error {
			_, err := gen.MapOf(gen.Constant(ref{}), gen.Integer(0, 9), 0, 3).TakeBack(map[ref]int{{make(chan int)}: 1})
			return err
		}, "gen.MapOf: a key is not data, so the map has no fixed order"},
	} {
		if err := c.take(); err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("got %v, want %s", err, c.want)
		}
	}
	if v := mustBack(t, maps, nil).Value(); v != nil {
		t.Fatalf("nil took back as %#v", v)
	}
	if v := mustBack(t, maps, map[int]int{}).Value(); v == nil {
		t.Fatal("an empty map took back as nil")
	}
}

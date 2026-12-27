package gen_test

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
	"github.com/chrisprijic/goracle/internal/data"
)

func sum(xs []int) int {
	s := 0
	for _, x := range xs {
		s += x
	}
	return s
}

type bag struct {
	Items []int
	Total int
}

func toBag(xs []int) bag { return bag{xs, sum(xs)} }

func TestOneOfShrinksWithinTheBranchThatDrew(t *testing.T) {
	a := gen.OneOf(gen.Integer(100, 200), gen.Integer(-50, -10))
	for _, c := range children(mustBack(t, a, 150)) {
		if c < 100 {
			t.Fatalf("child %d left the branch", c)
		}
	}
	if got := mustBack(t, a, -20).Value(); got != -20 {
		t.Fatalf("second branch took back %d", got)
	}
	_, err := a.TakeBack(0)
	if err == nil || !strings.Contains(err.Error(), "gen.OneOf") || !strings.Contains(err.Error(), "branch 1: gen.Integer: 0 is outside [-50, -10]") {
		t.Fatalf("got %v", err)
	}
}

func TestPtrDrawsNilOneTimeInSixAndShrinksToNil(t *testing.T) {
	p := gen.Ptr(gen.Integer(0, 9))
	seven := 7
	got := children(mustBack(t, p, &seven))
	if got[0] != nil || *got[1] != 0 {
		t.Fatalf("children start %v %v, want nil then 0", got[0], got[1])
	}
	if mustBack(t, p, nil).Value() != nil {
		t.Fatal("nil took back as a pointer")
	}
	ten := 10
	if _, err := p.TakeBack(&ten); err == nil {
		t.Fatal("an out-of-range target was taken back")
	}
	nils := 0
	for i := range 6000 {
		if p.Draw(stream(4, i), i).Value() == nil {
			nils++
		}
	}
	if nils < 840 || nils > 1160 {
		t.Fatalf("Ptr drew nil %d times in 6000, want about 1000", nils)
	}
}

func TestFilterShrinksOnlyToKeptValues(t *testing.T) {
	even := gen.Filter(gen.Integer(0, 100), func(v int) bool { return v%2 == 0 })
	if got, _ := shrink(mustBack(t, even, 64), func(v int) bool { return v >= 7 }); got.Value() != 8 {
		t.Fatalf("shrank to %d, want 8", got.Value())
	}
	if _, err := even.TakeBack(3); err == nil || !strings.Contains(err.Error(), "gen.Filter") {
		t.Fatalf("a rejected value: %v", err)
	}
	never := gen.Filter(gen.Integer(0, 9), func(int) bool { return false })
	if panics(func() { never.Draw(stream(0, 0), 0) }) == nil {
		t.Fatal("a filter that keeps nothing did not panic")
	}
}

// Upstream needs an unmapper to shrink a mapped history. Here the drawn
// tree carries the shrinks, so Map without an inverse shrinks too, and
// only take-back needs MapBack.
func TestMapShrinksThroughTheDrawnTree(t *testing.T) {
	bags := gen.Map(gen.Slice(gen.Integer(0, 9), 0, 10), toBag)
	fails := func(b bag) bool { return b.Total >= 10 }
	tree, _ := failing(t, bags, fails)
	got, _ := shrink(tree, fails)
	if b := got.Value(); b.Total != 10 || b.Total != sum(b.Items) {
		t.Fatalf("shrank to %+v, want a consistent bag totalling 10", b)
	}
	_, err := gen.Slice(bags, 0, 3).TakeBack([]bag{{[]int{4}, 4}})
	if err == nil || err.Error() != "gen.Map at [0]: it has no inverse; use gen.MapBack" {
		t.Fatalf("got %v", err)
	}
	flat := gen.Map(gen.Integer(0, 1000), func(int) int { return 42 })
	if got, _ := shrink(flat.Draw(stream(3, 0), 0), func(int) bool { return true }); got.Value() != 42 || len(children(got)) != 0 {
		t.Fatalf("a constant map ended at %d with children", got.Value())
	}
}

func TestMapBackTakesBackWhatItsInverseMapsBack(t *testing.T) {
	bags := gen.MapBack(gen.Slice(gen.Integer(0, 9), 0, 10), toBag, func(b bag) ([]int, bool) { return b.Items, true })
	got, _ := shrink(mustBack(t, bags, bag{[]int{7, 8, 9}, 24}), func(b bag) bool { return b.Total >= 10 })
	if got.Value().Total != 10 {
		t.Fatalf("shrank to %+v, want total 10", got.Value())
	}
	if _, err := bags.TakeBack(bag{[]int{7}, 99}); err == nil || !strings.Contains(err.Error(), "does not map back") {
		t.Fatalf("an inconsistent bag: %v", err)
	}
	_, err := bags.TakeBack(bag{[]int{12}, 12})
	if err == nil || !strings.HasPrefix(err.Error(), "gen.MapBack: ") || !strings.Contains(err.Error(), "gen.Integer at [0]: 12 is outside [0, 9]") {
		t.Fatalf("a bag outside the element range: %v", err)
	}
	floats := gen.MapBack(gen.Integer(0, 1), func(i int) float64 { return float64(i) },
		func(f float64) (int, bool) { return int(f), f == 0 || f == 1 })
	if _, err := floats.TakeBack(math.Copysign(0, -1)); err == nil {
		t.Fatal("-0 was taken back as 0")
	}
	nan := gen.MapBack(gen.Integer(0, 0), func(int) float64 { return math.NaN() },
		func(float64) (int, bool) { return 0, true })
	mustBack(t, nan, math.NaN())
}

func TestChainShrinksBothParts(t *testing.T) {
	rows := gen.Chain(gen.Integer(1, 8), func(n int) gen.Arbitrary[[]int] { return gen.Slice(gen.Integer(0, 100), n, n) })
	fails := func(v []int) bool { return slices.ContainsFunc(v, func(x int) bool { return x >= 50 }) }
	tree, seed := failing(t, rows, fails)
	got, path := shrink(tree, fails)
	// Shrinking the source redraws the dependent, which may then pass, so
	// the length need not reach 1.
	v := slices.Sorted(slices.Values(got.Value()))
	if len(v) >= len(tree.Value()) || !slices.Equal(v, append(make([]int, len(v)-1), 50)) {
		t.Fatalf("shrank %v to %v, want fewer elements, all 0 but one 50", tree.Value(), got.Value())
	}
	again, ok := replay(rows.Draw(stream(seed, 0), 0), path)
	if !ok || !slices.Equal(again.Value(), got.Value()) {
		t.Fatalf("replaying %v gave %v, want %v", path, again.Value(), got.Value())
	}
	if _, err := rows.TakeBack([]int{50}); err == nil || !strings.HasPrefix(err.Error(), "gen.Chain: ") {
		t.Fatalf("got %v", err)
	}
	broken := gen.Chain(gen.Integer(0, 1), func(int) gen.Arbitrary[int] { return gen.Arbitrary[int]{} })
	if panics(func() { broken.Draw(stream(0, 0), 0) }) == nil {
		t.Fatal("next returning the zero Arbitrary did not panic")
	}
}

type order struct {
	Lines []string
	Rush  *bool
	Count int
}

// Chain in a function that calls itself draws steps until one of them ends
// the sequence.
func TestChainRepeatsUntilAStepEnds(t *testing.T) {
	var from func(v []int) gen.Arbitrary[[]int]
	from = func(v []int) gen.Arbitrary[[]int] {
		if len(v) > 0 && v[len(v)-1] >= 20 {
			return gen.Constant(v)
		}
		return gen.Chain(gen.Integer(1, 9), func(step int) gen.Arbitrary[[]int] {
			return from(append(slices.Clone(v), sum(v[max(0, len(v)-1):])+step))
		})
	}
	for i := range 200 {
		v := from(nil).Draw(stream(1, i), i).Value()
		if !slices.IsSorted(v) || v[len(v)-1] < 20 || len(v) > 1 && v[len(v)-2] >= 20 {
			t.Fatalf("draw %d is %v", i, v)
		}
	}
}

// A path names one value: the same seed draws the same tree, Shrinks
// yields the same children on every call, and a walk that leaves the tree
// fails instead of returning the parent.
func TestAReplayedPathReproducesTheValue(t *testing.T) {
	orders := gen.Struct(
		gen.Field(func(o *order) *[]string { return &o.Lines }, gen.Slice(gen.String(gen.Integer[rune]('a', 'f'), 0, 4), 0, 5)),
		gen.Field(func(o *order) **bool { return &o.Rush }, gen.Ptr(gen.Bool())),
		gen.Field(func(o *order) *int { return &o.Count }, gen.Chain(gen.Integer(0, 3), func(n int) gen.Arbitrary[int] { return gen.Integer(n, 100) })),
	)
	fails := func(o order) bool { return o.Count > 20 && len(o.Lines) > 1 }
	tree, seed := failing(t, orders, fails)
	got, path := shrink(tree, fails)
	again, ok := replay(orders.Draw(stream(seed, 0), 0), path)
	if !ok || !data.Equal(again.Value(), got.Value()) {
		t.Fatalf("path %v replayed %+v, want %+v", path, again.Value(), got.Value())
	}
	first, second := children(tree), children(tree)
	if len(first) == 0 || !data.Equal(first, second) {
		t.Fatal("Shrinks yielded different children on two calls")
	}
	if _, ok := replay(tree, append(slices.Clone(path), 1_000_000)); ok {
		t.Fatal("a missing child replayed")
	}
}

func TestCombinatorsRejectInvalidParts(t *testing.T) {
	var zero gen.Arbitrary[int]
	for name, build := range map[string]func(){
		"OneOf empty":       func() { gen.OneOf[int]() },
		"OneOf zero":        func() { gen.OneOf(gen.Integer(0, 1), zero) },
		"Ptr zero":          func() { gen.Ptr(zero) },
		"Filter zero":       func() { gen.Filter(zero, func(int) bool { return true }) },
		"Filter nil":        func() { gen.Filter(gen.Integer(0, 1), nil) },
		"Map zero":          func() { gen.Map(zero, func(int) int { return 0 }) },
		"Map nil":           func() { gen.Map[int, int](gen.Integer(0, 1), nil) },
		"MapBack nil":       func() { gen.MapBack[int, int](gen.Integer(0, 1), nil, nil) },
		"Chain nil":         func() { gen.Chain[int, int](gen.Integer(0, 1), nil) },
		"Slice zero":        func() { gen.Slice(zero, 0, 1) },
		"Slice range":       func() { gen.Slice(gen.Integer(0, 1), 2, 1) },
		"Slice negative":    func() { gen.Slice(gen.Integer(0, 1), -1, 1) },
		"String range":      func() { gen.String(gen.Integer[rune]('a', 'b'), 3, 2) },
		"UniqueSlice nil":   func() { gen.UniqueSlice[int, int](gen.Integer(0, 1), nil, 0, 1) },
		"UniqueSlice range": func() { gen.UniqueSlice(gen.Integer(0, 1), func(v int) int { return v }, 2, 1) },
		"MapOf zero":        func() { gen.MapOf(gen.Integer(0, 1), zero, 0, 1) },
		"MapOf range":       func() { gen.MapOf(gen.Integer(0, 1), gen.Integer(0, 1), -1, 1) },
		"Field zero":        func() { gen.Field(func(o *order) *int { return &o.Count }, zero) },
		"Field nil get":     func() { gen.Field[order, int](nil, gen.Integer(0, 1)) },
		"Struct zero":       func() { gen.Struct(gen.StructField[order]{}) },
	} {
		if panics(build) == nil {
			t.Errorf("%s did not panic", name)
		}
	}
	arbs := []gen.Arbitrary[int]{gen.Constant(1)}
	o := gen.OneOf(arbs...)
	arbs[0] = gen.Constant(2)
	if got := o.Draw(stream(1, 0), 0).Value(); got != 1 {
		t.Fatalf("OneOf drew %d after its argument slice changed", got)
	}
}

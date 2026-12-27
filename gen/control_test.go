package gen_test

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

func TestNoShrinkDrawsTheSameValuesAndKeepsThemWhole(t *testing.T) {
	numbers := gen.Slice(gen.Integer(0, 1000), 0, 20)
	whole := gen.NoShrink(numbers)
	for i := range 200 {
		tree := whole.Draw(stream(1, i), i)
		if want := numbers.Draw(stream(1, i), i).Value(); !slices.Equal(tree.Value(), want) {
			t.Fatalf("draw %d is %v, but %v without NoShrink", i, tree.Value(), want)
		}
		if kids := children(tree); len(kids) != 0 {
			t.Fatalf("%v shrinks to %v", tree.Value(), kids)
		}
	}
	if kids := children(mustBack(t, whole, []int{3, 900})); len(kids) != 0 {
		t.Errorf("a value taken back shrinks to %v", kids)
	}
	if _, err := whole.TakeBack([]int{1001}); err == nil {
		t.Error("it took back a value outside a")
	}
}

// A part that does not shrink leaves the parts around it free to.
func TestNoShrinkHoldsOnlyItsOwnPart(t *testing.T) {
	type job struct {
		Seed uint64
		Size int
	}
	jobs := gen.StructOf[job](gen.NoShrink(gen.Integer[uint64](0, 1<<63)), gen.Integer(0, 1000))
	tree, _ := shrink(mustBack(t, jobs, job{12345, 900}), func(j job) bool { return j.Size >= 7 })
	if want := (job{12345, 7}); tree.Value() != want {
		t.Errorf("it shrinks to %v, want %v", tree.Value(), want)
	}
}

// tries walks to a local minimum and counts the values it was offered.
func tries[T any](tree gen.Tree[T], fails func(T) bool) (last T, n int) {
	tree, _ = shrink(tree, func(v T) bool { n++; return fails(v) })
	return tree.Value(), n
}

func TestLimitShrinkBoundsTheWholeWalk(t *testing.T) {
	numbers := gen.Integer(0, 1_000_000)
	fails := func(n int) bool { return n >= 777 }
	start := mustBack(t, numbers, 1_000_000)
	_, all := tries(start, fails)
	for max := range all + 5 {
		_, n := tries(mustBack(t, gen.LimitShrink(numbers, max), 1_000_000), fails)
		if want := min(max, all); n != want {
			t.Fatalf("with a limit of %d the walk saw %d values, want %d", max, n, want)
		}
	}
}

// Looking at the smaller values twice does not spend the limit twice.
func TestLimitShrinkOffersTheSameValuesAgain(t *testing.T) {
	tree := mustBack(t, gen.LimitShrink(gen.Integer(0, 1000), 4), 900)
	if first, again := children(tree), children(tree); len(first) != 4 || !slices.Equal(first, again) {
		t.Errorf("it offers %v, and then %v", first, again)
	}
}

// Whatever it offers has the same path as without the limit.
func TestLimitShrinkKeepsPaths(t *testing.T) {
	words := gen.Slice(gen.Integer(0, 99), 0, 9)
	for i := range 100 {
		free, limited := words.Draw(stream(1, i), i), gen.LimitShrink(words, 12).Draw(stream(1, i), i)
		fails := func(v []int) bool { return len(v) > 1 }
		got, path := shrink(limited, fails)
		same, ok := replay(free, path)
		if !ok || !reflect.DeepEqual(got.Value(), same.Value()) {
			t.Fatalf("draw %d: path %v leads to %v, but %v without the limit", i, path, got.Value(), same.Value())
		}
	}
}

// A Recursive finds the smaller values inside its own, but not through a part
// that must not shrink, or may only shrink so far.
func TestShrinkControlsHideWhatRecursiveDrewInside(t *testing.T) {
	nested := func(limit func(gen.Arbitrary[operation]) gen.Arbitrary[operation]) gen.Arbitrary[any] {
		return gen.Recursive(gen.Integer(0, 9), func(self gen.Arbitrary[any]) gen.Arbitrary[operation] {
			return limit(gen.StructOf[operation](self, gen.ConstantFrom('+', '-'), self))
		}, 2)
	}
	sum := operation{operation{1, '-', 2}, '+', 3}
	whole := nested(gen.NoShrink[operation])
	if kids := children(mustBack(t, whole, any(sum))); len(kids) != 0 {
		t.Errorf("%v shrinks to %v", sum, kids)
	}
	few := nested(func(a gen.Arbitrary[operation]) gen.Arbitrary[operation] { return gen.LimitShrink(a, 2) })
	if kids := children(mustBack(t, few, any(sum))); len(kids) != 2 {
		t.Errorf("%v shrinks to %v, want 2 values", sum, kids)
	}
}

func TestNoBiasDrawsAlikeAtEveryIndex(t *testing.T) {
	parcels := gen.StructOf[struct {
		Sizes  []int
		Name   string
		Weight float64
	}](gen.Slice(gen.Integer(0, 1_000_000), 0, 20), gen.String(gen.PrintableASCII(), 0, 20), gen.Float(0.0, 1e9))
	even := gen.NoBias(parcels)
	differs := false
	for seed := range uint64(100) {
		first := fmt.Sprint(even.Draw(stream(seed, 0), 0).Value())
		if later := fmt.Sprint(even.Draw(stream(seed, 0), 9999).Value()); later != first {
			t.Fatalf("seed %d draws %s first and %s later", seed, first, later)
		}
		differs = differs || first != fmt.Sprint(parcels.Draw(stream(seed, 0), 0).Value())
	}
	if !differs {
		t.Error("no draw differs from one with edge draws")
	}
	number := gen.NoBias(gen.Integer(0, 100))
	if got, want := children(mustBack(t, number, 40)), children(mustBack(t, gen.Integer(0, 100), 40)); !slices.Equal(got, want) {
		t.Errorf("40 shrinks to %v, want %v", got, want)
	}
}

func TestControlsPanicOnAnInvalidPart(t *testing.T) {
	var zero gen.Arbitrary[int]
	for want, build := range map[string]func(){
		"gen.NoShrink: a is the zero Arbitrary":    func() { gen.NoShrink(zero) },
		"gen.NoBias: a is the zero Arbitrary":      func() { gen.NoBias(zero) },
		"gen.LimitShrink: a is the zero Arbitrary": func() { gen.LimitShrink(zero, 1) },
		"gen.LimitShrink: max -1 is negative":      func() { gen.LimitShrink(gen.Bool(), -1) },
	} {
		if got := panics(build); got != want {
			t.Errorf("got panic %v, want %s", got, want)
		}
	}
}

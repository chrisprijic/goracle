package gen_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

var ten = []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}

// tally counts what 6,000 draws of a print as.
func tally(a gen.Arbitrary[[]string]) map[string]int {
	counts := map[string]int{}
	for i := range 6000 {
		counts[fmt.Sprint(a.Draw(stream(1, i), i).Value())]++
	}
	return counts
}

func TestSubsetDrawsEverySubsetInOrder(t *testing.T) {
	counts := tally(gen.Subset([]string{"a", "b", "c"}, 1, 2))
	for _, want := range []string{"[a]", "[b]", "[c]", "[a b]", "[a c]", "[b c]"} {
		if counts[want] < 600 {
			t.Errorf("%s drawn %d times", want, counts[want])
		}
		delete(counts, want)
	}
	if len(counts) > 0 {
		t.Errorf("also drew %v", counts)
	}
}

func TestShuffleDrawsEveryOrderAlike(t *testing.T) {
	counts := tally(gen.Shuffle([]string{"a", "b", "c"}, 3, 3))
	for _, want := range []string{"[a b c]", "[a c b]", "[b a c]", "[b c a]", "[c a b]", "[c b a]"} {
		if counts[want] < 850 || counts[want] > 1150 {
			t.Errorf("%s drawn %d times, not about 1000", want, counts[want])
		}
		delete(counts, want)
	}
	if len(counts) > 0 {
		t.Errorf("also drew %v", counts)
	}
}

// ends shrinks the first failing draw of each of 200 seeds and counts where
// shrinking ends.
func ends(t *testing.T, a gen.Arbitrary[[]int], fails func([]int) bool) map[string]int {
	t.Helper()
	counts := map[string]int{}
	for seed := range uint64(200) {
		for i := 0; ; i++ {
			if i == 1000 {
				t.Fatalf("no draw of seed %d fails", seed)
			}
			if tree := a.Draw(stream(seed, i), i); fails(tree.Value()) {
				got, _ := shrink(tree, fails)
				counts[fmt.Sprint(got.Value())]++
				break
			}
		}
	}
	return counts
}

func TestSubsetShrinksToTheElementsThatMatter(t *testing.T) {
	both := func(v []int) bool { return slices.Contains(v, 3) && slices.Contains(v, 7) }
	if got := ends(t, gen.Subset(ten, 0, 10), both); got["[3 7]"] != 200 {
		t.Errorf("subsets shrank to %v", got)
	}
	swapped := func(v []int) bool { return both(v) && slices.Index(v, 7) < slices.Index(v, 3) }
	if got := ends(t, gen.Shuffle(ten, 0, 10), swapped); got["[7 3]"] != 200 {
		t.Errorf("shuffles shrank to %v", got)
	}
}

// The fault is that 7 comes before 3. Shrinking ends with 7 right before 3
// and everything else going up.
func TestShuffleShrinksAPermutationTowardTheOrderGiven(t *testing.T) {
	swapped := func(v []int) bool { return slices.Index(v, 7) < slices.Index(v, 3) }
	for seed := range uint64(200) {
		tree := gen.Shuffle(ten, 10, 10).Draw(stream(seed, 0), 0)
		if !swapped(tree.Value()) {
			continue
		}
		got, _ := shrink(tree, swapped)
		v := got.Value()
		if at := slices.Index(v, 7) + 1; v[at] != 3 || !slices.IsSorted(v[:at]) || !slices.IsSorted(v[at:]) {
			t.Errorf("seed %d: %v shrank to %v", seed, tree.Value(), v)
		}
	}
}

func TestSubsetAndShuffleShrinkInOrder(t *testing.T) {
	letters := []string{"a", "b", "c"}
	for _, c := range []struct {
		name string
		from gen.Arbitrary[[]string]
		v    []string
		want string
	}{
		{"subset", gen.Subset(letters, 1, 3), letters, "[[c] [b c] [a c] [a b]]"},
		{"shuffle", gen.Shuffle(letters, 2, 3), []string{"c", "a", "b"}, "[[a b] [c b] [c a] [a b c] [a c b]]"},
		{"permutation in order", gen.Shuffle(letters, 3, 3), letters, "[]"},
	} {
		if got := fmt.Sprint(children(mustBack(t, c.from, c.v))); got != c.want {
			t.Errorf("%s: %v shrinks to %s, not %s", c.name, c.v, got, c.want)
		}
	}
}

// Every draw can be taken back, and the tree rebuilt from it shrinks to the
// same values in the same order.
func TestSubsetAndShuffleTakeBackEveryDraw(t *testing.T) {
	for name, a := range map[string]gen.Arbitrary[[]int]{"Subset": gen.Subset(ten, 0, 10), "Shuffle": gen.Shuffle(ten, 3, 9)} {
		for i := range 500 {
			drawn := a.Draw(stream(3, i), i)
			if drawn.Value() == nil {
				t.Fatalf("%s: draw %d is nil", name, i)
			}
			got, want := children(mustBack(t, a, drawn.Value())), children(drawn)
			if !slices.EqualFunc(got, want, slices.Equal[[]int]) {
				t.Fatalf("%s: %v shrinks to %v once taken back, not %v", name, drawn.Value(), got, want)
			}
		}
	}
	if v := mustBack(t, gen.Subset(ten, 0, 3), nil).Value(); v != nil {
		t.Errorf("nil comes back as %v", v)
	}
}

func TestSubsetAndShuffleTakeBackSaysWhereAndWhy(t *testing.T) {
	repeats := []string{"a", "b", "a"}
	mustBack(t, gen.Subset(repeats, 0, 3), []string{"a", "a"})
	mustBack(t, gen.Shuffle(repeats, 0, 3), []string{"a", "a", "b"})
	for _, c := range []struct {
		from gen.Arbitrary[[]string]
		v    []string
		want string
	}{
		{gen.Subset(repeats, 0, 3), []string{"b", "a", "a"}, "gen.Subset at [2]: no value left to choose is equal to it"},
		{gen.Shuffle(repeats, 0, 3), []string{"b", "b"}, "gen.Shuffle at [1]: no value left to choose is equal to it"},
		{gen.Shuffle(repeats, 0, 3), []string{"d"}, "gen.Shuffle at [0]: no value left to choose is equal to it"},
		{gen.Subset(repeats, 1, 2), nil, "gen.Subset: length 0 is outside [1, 2]"},
		{gen.Subset(repeats, 1, 2), repeats, "gen.Subset: length 3 is outside [1, 2]"},
	} {
		if _, err := c.from.TakeBack(c.v); err == nil || err.Error() != c.want {
			t.Errorf("take back %v: got %v, want %s", c.v, err, c.want)
		}
	}
}

func TestSubsetAndShuffleCopyTheirValues(t *testing.T) {
	values := []int{1, 2}
	a := gen.Subset(values, 2, 2)
	values[0] = 9
	if got := a.Draw(stream(1, 0), 0).Value(); !slices.Equal(got, []int{1, 2}) {
		t.Errorf("drew %v after the values changed", got)
	}
	if got := gen.Subset([]int{}, 0, 0).Draw(stream(1, 0), 0).Value(); got == nil || len(got) > 0 {
		t.Errorf("no values draw %#v", got)
	}
}

func TestSubsetAndShuffleRejectInvalidLengths(t *testing.T) {
	for _, c := range []struct {
		build func()
		want  string
	}{
		{func() { gen.Subset(ten, 0, 11) }, "gen.Subset: length range [0, 11] needs more than the 10 values given"},
		{func() { gen.Shuffle(ten, 3, 2) }, "gen.Shuffle: length range [3, 2] is empty or negative"},
		{func() { gen.Shuffle(ten, -1, 2) }, "gen.Shuffle: length range [-1, 2] is empty or negative"},
	} {
		if got := panics(c.build); got != c.want {
			t.Errorf("got panic %v, want %s", got, c.want)
		}
	}
}

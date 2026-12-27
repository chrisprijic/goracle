package gen_test

import (
	"cmp"
	"fmt"
	"iter"
	"math"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

func take[T any](s iter.Seq[T], n int) []T {
	var out []T
	for v := range s {
		if out = append(out, v); len(out) == n {
			break
		}
	}
	return out
}

func words(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprint("word ", i)
	}
	return out
}

func TestFuncAnswersByItsArgument(t *testing.T) {
	type question struct {
		Name string
		Tags []string
		Seen map[string]int
	}
	ask := func() question { return question{"a", []string{"b"}, map[string]int{"x": 1, "y": 2}} }
	varied := 0
	for i := range 200 {
		f := gen.Func[question](gen.Integer(0, 9)).Draw(stream(1, i), i).Value()
		first := f(ask())
		if first < 0 || first > 9 {
			t.Fatalf("draw %d returns %d", i, first)
		}
		for range 5 {
			if again := f(ask()); again != first {
				t.Fatalf("draw %d returns %d and then %d", i, first, again)
			}
		}
		other := ask()
		other.Seen["y"] = 3
		if f(other) != first {
			varied++
		}
	}
	if varied < 50 {
		t.Errorf("only %d of 200 functions tell two arguments apart", varied)
	}
}

// Whether two arguments get the same answer is a coin toss each time, also
// for arguments that hardly differ.
func TestFuncSpreadsItsAnswers(t *testing.T) {
	args := words(20)
	same, total := 0, 0
	for i := range 2000 {
		f := gen.Func[string](gen.Integer[uint64](0, math.MaxUint64)).Draw(stream(1, i), 0).Value()
		answers := map[uint64]int{}
		for _, a := range args {
			answers[f(a)]++
		}
		if len(answers) == 2 { // two values to return
			for _, n := range answers {
				same += n * (n - 1) / 2
			}
			total += len(args) * (len(args) - 1) / 2
		}
	}
	if share := float64(same) / float64(total); total < 1000 || share < 0.45 || share > 0.6 {
		t.Errorf("two arguments share one of two answers %.2f of the time in %d pairs, want about half", share, total)
	}
}

func TestFuncShrinksToOneAnswer(t *testing.T) {
	predicates := gen.Func[int](gen.Bool())
	keeps := func(f func(int) bool) bool { return f(7) }
	tree, seed := failing(t, predicates, keeps)
	small, path := shrink(tree, keeps)
	for x := range 100 {
		if !small.Value()(x) {
			t.Fatalf("the function returns false for %d", x)
		}
	}
	again, ok := replay(predicates.Draw(stream(seed, 0), 0), path)
	if !ok || !again.Value()(3) {
		t.Error("its path leads to another function")
	}
	prices := gen.Func[string](gen.Integer(0, 1000))
	dear := func(f func(string) int) bool { return f("tea") > 100 }
	costly, _ := failing(t, prices, dear)
	if got, _ := shrink(costly, dear); got.Value()("tea") != 101 || got.Value()("milk") != 101 {
		t.Errorf("tea costs %d and milk %d, want 101", got.Value()("tea"), got.Value()("milk"))
	}
}

func TestCompareFuncOrdersValues(t *testing.T) {
	args := words(9)
	tied, usual := 0, 0
	for i := range 300 {
		compare := gen.CompareFunc[string]().Draw(stream(1, i), i).Value()
		less := gen.CompareBooleanFunc[string]().Draw(stream(1, i), i).Value()
		for _, a := range args {
			if compare(a, a) != 0 {
				t.Fatalf("draw %d: %s is not equal to itself", i, a)
			}
			for _, b := range args {
				if compare(a, b) != -compare(b, a) {
					t.Fatalf("draw %d: %s and %s change places", i, a, b)
				}
				if less(a, b) != (compare(a, b) < 0) {
					t.Fatalf("draw %d: the boolean function orders %s and %s its own way", i, a, b)
				}
				for _, c := range args {
					if compare(a, b) <= 0 && compare(b, c) <= 0 && compare(a, c) > 0 {
						t.Fatalf("draw %d: %s, %s and %s go round in a circle", i, a, b, c)
					}
				}
			}
		}
		if compare(args[0], args[1]) == 0 {
			tied++
		}
		if compare(args[0], args[1]) < 0 {
			usual++
		}
		sorted := slices.Clone(args)
		slices.SortStableFunc(sorted, compare)
		again := slices.Clone(args)
		sort.SliceStable(again, func(i, j int) bool { return less(again[i], again[j]) })
		if !slices.Equal(sorted, again) {
			t.Fatalf("draw %d sorts as %v and %v", i, sorted, again)
		}
	}
	if tied < 5 || usual < 90 || usual > 210 {
		t.Errorf("in 300 orders, two words tie %d times and keep their order %d times", tied, usual)
	}
}

func TestInfiniteStreamStartsAgain(t *testing.T) {
	numbers := gen.InfiniteStream(gen.Integer(0, 1_000_000))
	different := map[string]bool{}
	edges := 0
	for i := range 100 {
		s := numbers.Draw(stream(1, i), i).Value()
		first := take(s, 50)
		if again := take(s, 70); !slices.Equal(again[:50], first) {
			t.Fatalf("draw %d yields %v and then %v", i, first, again)
		}
		if slices.Max(first) > 1_000_000 || slices.Min(first) < 0 {
			t.Fatalf("draw %d yields %v", i, first)
		}
		slices.Sort(first)
		if len(slices.Compact(first)) < 20 {
			t.Errorf("draw %d repeats itself: %v", i, first)
		}
		if first[0] <= 20 {
			edges++
		}
		different[fmt.Sprint(first)] = true
		if kids := children(numbers.Draw(stream(1, i), i)); len(kids) != 0 {
			t.Fatalf("draw %d shrinks", i)
		}
	}
	if len(different) != 100 || edges < 20 || edges > 60 {
		t.Errorf("%d of 100 streams differ, and %d have edge draws", len(different), edges)
	}
}

func TestInfiniteStreamDrawsOnlyWhatIsRead(t *testing.T) {
	drawn := 0
	counted := gen.Map(gen.Bool(), func(b bool) bool { drawn++; return b })
	take(gen.InfiniteStream(counted).Draw(stream(1, 0), 0).Value(), 3)
	if drawn != 3 {
		t.Errorf("%d values drawn for 3 read", drawn)
	}
}

func TestFuncsAndStreamsRefuse(t *testing.T) {
	_, notFunc := gen.Func[int](gen.Bool()).TakeBack(func(int) bool { return true })
	_, notOrder := gen.CompareFunc[int]().TakeBack(cmp.Compare[int])
	_, notLess := gen.CompareBooleanFunc[int]().TakeBack(cmp.Less[int])
	_, notSeq := gen.InfiniteStream(gen.Bool()).TakeBack(func(func(bool) bool) {})
	argument := panics(func() { gen.Func[chan int](gen.Bool()).Draw(stream(1, 0), 0).Value()(make(chan int)) })
	compared := panics(func() { gen.CompareFunc[func()]().Draw(stream(1, 0), 0).Value()(func() {}, nil) })
	for _, c := range []struct {
		got  any
		want string
	}{
		{notFunc, "gen.Func: a func is not data"},
		{notOrder, "gen.CompareFunc: a func is not data"},
		{notLess, "gen.CompareBooleanFunc: a func is not data"},
		{notSeq, "gen.InfiniteStream: a sequence is not data"},
		{argument, "gen.Func: the argument holds a func, a channel or itself"},
		{compared, "gen.CompareFunc: the argument holds a func, a channel or itself"},
		{panics(func() { gen.Func[int](gen.Arbitrary[int]{}) }), "gen.Func: out is the zero Arbitrary"},
		{panics(func() { gen.InfiniteStream(gen.Arbitrary[int]{}) }), "gen.InfiniteStream: a is the zero Arbitrary"},
	} {
		if got := fmt.Sprint(c.got); !strings.HasPrefix(got, c.want) {
			t.Errorf("got %s, want %s", got, c.want)
		}
	}
}

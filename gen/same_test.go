package gen_test

import (
	html "html/template"
	"math"
	"slices"
	"testing"
	text "text/template"
	"time"

	"github.com/chrisprijic/goracle/gen"
)

// equal is what gen itself takes for the same value.
func equal[T any](a, b T) bool {
	_, err := gen.Constant(a).TakeBack(b)
	return err == nil
}

type chain struct{ Next *chain }

// ring returns a chain of n links whose last points at its first.
func ring(n int) *chain {
	first := &chain{}
	last := first
	for range n - 1 {
		last = &chain{Next: last}
	}
	first.Next = last
	return first
}

func line(n int) (c *chain) {
	for range n {
		c = &chain{Next: c}
	}
	return c
}

type secret struct {
	Shown  any
	hidden any
}

// Two values are the same when they have one type and look the same to a
// reader who cannot see addresses.
func TestTakeBackTellsValuesApart(t *testing.T) {
	negative := math.Copysign(0, -1)
	first, second := func() any { type local int; return local(1) }(), func() any { type local int; return local(1) }()
	moment := time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC)
	c := make(chan int)
	overlap := func() []any { s := []any{math.NaN(), nil}; s[1] = s[:1]; return s }
	knot := func(n int) map[string]any { m := map[string]any{"n": n}; m["me"] = m; return m }
	var none *int
	noneYet, nilPointer := &none, (**int)(nil)
	groups := [][]any{
		{nil}, {true}, {false}, {1}, {2}, {int8(1)}, {uint(1)}, {1.0}, {0.0}, {negative}, {float32(0.1)}, {0.1},
		{math.NaN(), math.NaN()}, {math.Inf(1)}, {math.Inf(-1)}, {"NaN"}, {"1"}, {""}, {"\xff"}, {"\xfe"}, {"\ufffd"},
		{complex(1, 2)}, {complex(2, 1)}, {complex64(complex(1, 2))}, {complex(1, math.NaN()), complex(1, math.NaN())},
		{[]int(nil)}, {[]int{}, []int{}}, {[]int{0}, []int{0}}, {[1]int{}}, {[]int8{0}}, {[]int{1, 2}}, {[]int{12}}, {[]int{2, 1}},
		{[]string{"a", "b"}}, {[]string{`a","b`}},
		{map[string]int(nil)}, {map[string]int{}, map[string]int{}}, {map[string]int{"a": 1, "b": 2}, map[string]int{"b": 2, "a": 1}},
		{map[string]int{"a": 2, "b": 1}}, {map[float64]int{math.NaN(): 1}, map[float64]int{math.NaN(): 1}},
		{(*int)(nil)}, {new(int), new(int)}, {noneYet, new(*int)}, {nilPointer}, {&noneYet}, {&nilPointer},
		{[]any{1}}, {[]any{int8(1)}}, {[]any{1.0}}, {[]any{first}, []any{first}}, {[]any{second}}, {map[any]int{first: 1}}, {map[any]int{second: 1}},
		{map[*int]int{new(int): 1, new(int): 2, new(int): 3}, map[*int]int{new(int): 3, new(int): 2, new(int): 1}}, {map[*int]int{new(int): 1, new(int): 2, new(int): 4}},
		{map[any]int{first: 1, second: 1}, map[any]int{second: 1, first: 1}},
		{map[any]int{(*html.Template)(nil): 1, (*text.Template)(nil): 1}, map[any]int{(*text.Template)(nil): 1, (*html.Template)(nil): 1}},
		{map[any]int{(*html.Template)(nil): 1, (*text.Template)(nil): 2}}, {any([1]time.Month{1})},
		{secret{1, 2}, secret{1, 2}}, {secret{2, 1}}, {secret{1, nil}}, {secret{nil, 1}}, {secret{0.0, 0.0}}, {secret{0.0, negative}},
		{moment, moment}, {moment.Add(1)},
		{line(3), line(3)}, {line(4)}, {ring(3), ring(3)}, {knot(1), knot(1)}, {knot(2)}, {overlap(), overlap()},
		{c, c}, {make(chan int)}, {secret{nil, c}, secret{nil, c}},
	}
	for i, as := range groups {
		for j, bs := range groups {
			for _, a := range as {
				for _, b := range bs {
					if got := equal(a, b); got != (i == j) {
						t.Errorf("%T %.40v and %T %.40v: the same is %v", a, a, b, b, got)
					}
				}
			}
		}
	}
}

// A value too deep to walk would fill the stack, which ends the process. It
// is refused instead, also behind a func.
func TestTakeBackRefusesTooDeepValues(t *testing.T) {
	if !equal(line(20_000), line(20_000)) || equal(line(20_000), line(20_001)) {
		t.Error("two long chains compare by something other than their length")
	}
	if long := make([]int, 60_000); !equal(long, slices.Clone(long)) {
		t.Error("a long slice counts as a deep one")
	}
	deep := line(5_000_000)
	if equal(deep, deep) || equal(line(1), deep) || equal[any]([]any{func() {}, deep}, []any{func() {}, deep}) || equal(ring(3), deep) || equal(deep, ring(3)) {
		t.Error("took back a value that is too deep")
	}
	_, err := gen.MapOf(gen.Constant(deep), gen.Bool(), 0, 1).TakeBack(map[*chain]bool{deep: true})
	if want := "gen.MapOf: a key is nested deeper than 50000 levels, so the map has no fixed order"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
	if got, want := panics(func() { gen.Func[*chain](gen.Bool()).Draw(stream(1, 0), 0).Value()(deep) }), "gen.Func: the argument is nested deeper than 50000 levels"; got != want {
		t.Errorf("got %v, want %s", got, want)
	}
}

// CompareFunc places a value by the text it is written as, and so does a map
// taken back. This order at one seed changes when that text does, and then
// saved seeds and paths would name other values.
func TestWrittenTextStaysTheSame(t *testing.T) {
	type key = struct { // without a name, which would hold the module path
		hidden int
		Name   string
		Size   *int8
		On     bool
	}
	eight := int8(8)
	values := []any{
		nil, true, 12, int8(12), uint16(12), 1.5, float32(0.1), math.NaN(), math.Inf(-1), complex(1, -2), "a<b", "\xff",
		[]int{}, []int{1, 2}, [2]bool{true}, map[string]int{"b": 1, "a": 2}, &eight, new(*int), any(key{3, "k", &eight, true}),
		[]any{1, "x", key{}, nil}, time.Unix(0, 0).UTC(),
	}
	order := gen.CompareFunc[any]().Draw(stream(1, 0), 0).Value()
	at := make([]int, len(values))
	for i := range at {
		at[i] = i
	}
	slices.SortFunc(at, func(i, j int) int { return order(values[i], values[j]) })
	want := []int{13, 9, 8, 0, 7, 3, 17, 4, 19, 12, 6, 14, 18, 11, 20, 16, 5, 1, 2, 15, 10}
	if !slices.Equal(at, want) {
		t.Fatalf("the values sort as %v, want %v", at, want)
	}
}

// A func tells an int from an int8 when its argument is an interface.
func TestFuncTellsTheTypeInsideAnInterface(t *testing.T) {
	for i := range 100 {
		if f := gen.Func[any](gen.Integer(0, 1000)).Draw(stream(1, i), i).Value(); f(1) != f(int8(1)) {
			return
		}
	}
	t.Fatal("no func of 100 answers 1 and int8(1) differently")
}

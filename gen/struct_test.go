package gen_test

import (
	"math"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

type totals struct {
	Count int
	Pair  [2]int
}

type basket struct {
	Lines  []int
	Rush   bool
	Totals totals
	Weight float64
	Owner  *totals
	note   string
}

var (
	lines  = func(b *basket) *[]int { return &b.Lines }
	rush   = func(b *basket) *bool { return &b.Rush }
	count  = func(b *basket) *int { return &b.Totals.Count }
	second = func(b *basket) *int { return &b.Totals.Pair[1] }
)

// Each field keeps its own drawn tree, so a nested shrink continues at
// every later depth, and fields shrink one at a time in order.
func TestStructShrinksFieldByFieldAndKeepsContext(t *testing.T) {
	baskets := gen.Struct(
		gen.Field(lines, gen.Map(gen.Slice(gen.Integer(0, 9), 0, 6), func(xs []int) []int { return xs })),
		gen.Field(rush, gen.Bool()),
	)
	fails := func(b basket) bool { return b.Rush && slices.Contains(b.Lines, 9) }
	tree, _ := failing(t, baskets, fails)
	got, path := shrink(tree, fails)
	if !slices.Equal(got.Value().Lines, []int{9}) || !got.Value().Rush {
		t.Fatalf("shrank to %+v by %v", got.Value(), path)
	}
	if len(path) < 2 {
		t.Fatalf("path %v did not shrink the mapped field more than once", path)
	}
}

// Take-back names the field in Go syntax, and a field no Field binds must
// be zero, as a draw leaves it.
func TestStructTakeBackNamesTheField(t *testing.T) {
	baskets := gen.Struct(
		gen.Field(lines, gen.Slice(gen.Integer(0, 9), 0, 3)),
		gen.Field(count, gen.Integer(0, 5)),
		gen.Field(second, gen.Integer(0, 5)),
	)
	mustBack(t, baskets, basket{Lines: []int{1}, Totals: totals{Count: 2, Pair: [2]int{0, 3}}})
	for _, c := range []struct {
		value basket
		want  string
	}{
		{basket{Lines: []int{1, 12}}, "gen.Integer at Lines[1]: 12 is outside [0, 9]"},
		{basket{Totals: totals{Count: 9}}, "gen.Integer at Totals.Count: 9 is outside [0, 5]"},
		{basket{Totals: totals{Pair: [2]int{0, 6}}}, "gen.Integer at Totals.Pair[1]: 6 is outside [0, 5]"},
		{basket{Rush: true}, "gen.Struct at Rush: no Field binds it and it is not zero"},
		{basket{Totals: totals{Pair: [2]int{1, 0}}}, "gen.Struct at Totals.Pair[0]: no Field binds it and it is not zero"},
		{basket{Weight: math.Copysign(0, -1)}, "gen.Struct at Weight: no Field binds it and it is not zero"},
		{basket{Owner: &totals{}}, "gen.Struct at Owner: no Field binds it and it is not zero"},
		{basket{note: "x"}, "gen.Struct at note: no Field binds it and it is not zero"},
	} {
		if _, err := baskets.TakeBack(c.value); err == nil || err.Error() != c.want {
			t.Errorf("take back %+v: got %v, want %s", c.value, err, c.want)
		}
	}
}

type marked struct {
	Count int
	Mark  struct{}
}

type twoMarks struct {
	First, Second struct{}
	Count         int
}

// crowd has 65,537 zero-sized places at one address.
type crowd struct {
	Seats [2][2][2][2][2][2][2][2][2][2][2][2][2][2][2][2]struct{}
	Last  struct{}
}

// Field calls get once, on a zero value, so a getter that picks its field
// by the value cannot move the field later. A zero-sized field is found by
// its type, even where the field before it ends.
func TestFieldResolvesGetOnce(t *testing.T) {
	type pick struct{ A, B int }
	picked := gen.Struct(gen.Field(func(p *pick) *int {
		if p.A == 0 {
			return &p.A
		}
		return &p.B
	}, gen.Integer(0, 1)))
	if _, err := picked.TakeBack(pick{A: 9}); err == nil || err.Error() != "gen.Integer at A: 9 is outside [0, 1]" {
		t.Fatalf("a getter that moves took back {A:9}: %v", err)
	}
	marks := gen.Struct(
		gen.Field(func(m *marked) *int { return &m.Count }, gen.Integer(0, 3)),
		gen.Field(func(m *marked) *struct{} { return &m.Mark }, gen.Constant(struct{}{})),
	)
	mustBack(t, marks, marked{Count: 2})
}

func TestFieldMustPointIntoItsArgument(t *testing.T) {
	for name, build := range map[string]func(){
		"outside":       func() { gen.Field(func(*basket) *int { return new(int) }, gen.Integer(0, 1)) },
		"through a nil": func() { gen.Field(func(b *basket) *int { return &b.Owner.Count }, gen.Integer(0, 1)) },
		"overlap": func() {
			gen.Struct(gen.Field(count, gen.Integer(0, 1)), gen.Field(func(b *basket) *totals { return &b.Totals }, gen.Constant(totals{})))
		},
		"twice": func() { gen.Struct(gen.Field(rush, gen.Bool()), gen.Field(rush, gen.Bool())) },
		"ambiguous": func() {
			gen.Field(func(m *twoMarks) *struct{} { return &m.Second }, gen.Constant(struct{}{}))
		},
	} {
		// Recovering from a nil read can end the process on some Windows
		// machines (go.dev/issue/81238).
		if runtime.GOOS == "windows" && name == "through a nil" {
			continue
		}
		if msg := panics(build); msg == nil || !strings.HasPrefix(msg.(string), "gen.") {
			t.Errorf("%s: got panic %v", name, msg)
		}
	}
}

// Two places sharing an address are enough to refuse a getter, so Field
// does not visit every zero-sized place of a large type to refuse it.
func TestAmbiguousFieldStopsAtTwoPlaces(t *testing.T) {
	var msg any
	allocs := testing.AllocsPerRun(1, func() {
		msg = panics(func() { gen.Field(func(c *crowd) *struct{} { return &c.Last }, gen.Constant(struct{}{})) })
	})
	if want := "gen.Field: Seats[0][0][0][0][0][0][0][0][0][0][0][0][0][0][0][0] and Seats[0][0][0][0][0][0][0][0][0][0][0][0][0][0][0][1] are zero-sized"; msg == nil || !strings.HasPrefix(msg.(string), want) {
		t.Fatalf("got panic %v", msg)
	}
	if allocs > 1000 {
		t.Fatalf("refusing the getter allocated %.0f times", allocs)
	}
}

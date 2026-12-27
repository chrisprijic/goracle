package gen_test

import (
	"fmt"
	"runtime"
	"slices"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// evaluate works out a calculator input. faulty reads a-(b-c) as (a-b)-c.
func evaluate(in any, faulty bool) int {
	o, ok := in.(operation)
	if !ok {
		return in.(int)
	}
	left := evaluate(o.Left, faulty)
	if o.Op == '+' {
		return left + evaluate(o.Right, faulty)
	}
	if r, ok := o.Right.(operation); ok && r.Op == '-' && faulty {
		return left - evaluate(r.Left, faulty) - evaluate(r.Right, faulty)
	}
	return left - evaluate(o.Right, faulty)
}

// A failing input is mostly parts that do not matter, around and inside the
// ones that do. Shrinking drops both and always ends at the smallest input
// that shows the fault. The path it took replays.
func TestRecursiveShrinksAPlantedFaultToTheSmallestInput(t *testing.T) {
	inputs := calculator(6)
	fails := func(in any) bool { return evaluate(in, true) != evaluate(in, false) }
	largest := 0
	for seed := range uint64(200) {
		for i := 0; ; i++ {
			tree := inputs.Draw(stream(seed, i), i)
			if !fails(tree.Value()) {
				continue
			}
			largest = max(largest, len(fmt.Sprint(tree.Value())))
			got, path := shrink(tree, fails)
			if text := fmt.Sprint(got.Value()); text != "(0 - (0 - 1))" {
				t.Errorf("seed %d, draw %d shrank to %s", seed, i, text)
			}
			if again, ok := replay(inputs.Draw(stream(seed, i), i), path); !ok || fmt.Sprint(again.Value()) != fmt.Sprint(got.Value()) {
				t.Errorf("seed %d, draw %d: path %v does not replay", seed, i, path)
			}
			break
		}
	}
	if largest < 100 {
		t.Errorf("the largest failing draw has only %d characters", largest)
	}
}

// A value shrinks first to the values self drew directly inside it, in
// order, and only through them to anything deeper.
func TestRecursiveShrinksToDirectSubtreesFirst(t *testing.T) {
	inner := operation{4, '+', 5}
	tree := mustBack(t, calculator(3), any(operation{operation{inner, '-', 2}, '+', 7}))
	got := children(tree)
	if len(got) < 3 || got[0] != any(operation{inner, '-', 2}) || got[1] != any(7) {
		t.Fatalf("shrinks start with %v", got)
	}
	if slices.Contains(got, any(inner)) {
		t.Errorf("shrinks skip a level to %v", inner)
	}
}

type node struct {
	Value int
	Kids  []node
}

func depthOf(n node) int {
	deepest := 0
	for _, k := range n.Kids {
		deepest = max(deepest, 1+depthOf(k))
	}
	return deepest
}

func sizeOf(n node) int {
	total := 1
	for _, k := range n.Kids {
		total += sizeOf(k)
	}
	return total
}

func nodes(depth, kids int) gen.Arbitrary[node] {
	value := gen.Field(func(n *node) *int { return &n.Value }, gen.Integer(0, 9))
	return gen.Recursive(gen.Struct(value), func(self gen.Arbitrary[node]) gen.Arbitrary[node] {
		return gen.Struct(value, gen.Field(func(n *node) *[]node { return &n.Kids }, gen.Slice(self, 1, kids)))
	}, depth)
}

// Draws reach every depth up to the limit and none beyond it. Trees whose
// nodes have up to ten children stay far from the 11,111 nodes that depth 4
// allows.
func TestRecursiveReachesEveryDepthWithoutExploding(t *testing.T) {
	trees := nodes(4, 10)
	const draws = 5000
	var at [5]int
	total := 0
	for i := range draws {
		n := trees.Draw(stream(1, i), i).Value()
		if d := depthOf(n); d > 4 {
			t.Fatalf("draw %d is %d deep", i, d)
		} else {
			at[d]++
		}
		total += sizeOf(n)
	}
	for d, n := range at {
		if n < draws/50 {
			t.Errorf("%d of %d draws are %d deep", n, draws, d)
		}
	}
	if mean := total / draws; mean > 100 {
		t.Errorf("a tree has %d nodes on average", mean)
	}
	for i := range 100 {
		if n := nodes(0, 10).Draw(stream(1, i), i).Value(); n.Kids != nil {
			t.Fatalf("depth 0 drew %v", n)
		}
	}
}

// Every draw can be taken back, and the tree rebuilt from it shrinks to the
// same values in the same order.
func TestRecursiveTakesBackEveryDraw(t *testing.T) {
	inputs := calculator(4)
	for i := range 1000 {
		drawn := inputs.Draw(stream(3, i), i)
		if got, want := children(mustBack(t, inputs, drawn.Value())), children(drawn); !slices.Equal(got, want) {
			t.Fatalf("draw %d, %v: shrinks to %v once taken back, not %v", i, drawn.Value(), got, want)
		}
	}
}

func TestRecursiveTakeBackSaysWhereAndWhy(t *testing.T) {
	inputs := calculator(2)
	sum := func(left, right any) any { return operation{left, '+', right} }
	for _, c := range []struct {
		value any
		want  string
	}{
		{sum(1, operation{2, '*', 3}), "gen.ConstantFrom at Right.Op: the value is none of the 2 constants"},
		{sum(12, 1), "gen.Integer at Left: 12 is outside [0, 9]"},
		{12, "gen.Integer: 12 is outside [0, 9]"},
		{sum(1, "2"), "gen.Recursive at Right: the value is string, neither int nor gen_test.operation"},
		{nil, "gen.Recursive: the value is <nil>, neither int nor gen_test.operation"},
		{sum(sum(sum(1, 2), 3), 4), "gen.Recursive at Left.Left: the value is at the depth limit of 2, where only base can take it back, and base does not (gen.Recursive: the value is gen_test.operation, not int)"},
	} {
		if _, err := inputs.TakeBack(c.value); err == nil || err.Error() != c.want {
			t.Errorf("take back %v: got %v, want %s", c.value, err, c.want)
		}
	}
	// base and extend draw one type here, so either may be at fault.
	leaf, parent := node{Value: 12}, node{Kids: []node{{Kids: []node{{}}}}}
	for _, c := range []struct {
		value node
		want  string
	}{
		{leaf, "gen.Recursive: neither base (gen.Integer at Value: 12 is outside [0, 9]) nor extend (gen.Integer at Value: 12 is outside [0, 9]) takes the value back"},
		{parent, "gen.Recursive: neither base (gen.Struct at Kids: no Field binds it and it is not zero) nor extend (gen.Recursive at Kids[0]: the value is at the depth limit of 1, where only base can take it back, and base does not (gen.Struct at Kids: no Field binds it and it is not zero)) takes the value back"},
	} {
		if _, err := nodes(1, 3).TakeBack(c.value); err == nil || err.Error() != c.want {
			t.Errorf("take back %v: got %v, want %s", c.value, err, c.want)
		}
	}
}

// link is a list, whose empty form is nil.
type link struct {
	Value int
	Next  *link
}

func linkLength(l *link) int {
	if l == nil {
		return 0
	}
	return 1 + linkLength(l.Next)
}

// holding is a command that holds any value.
type holding struct{ Value any }

func (holding) Check(int) bool { return true }
func (holding) Next(n int) int { return n }

// Whatever holds self, a value shrinks to each value self drew inside it.
func TestRecursiveFindsSubtreesInsideEveryCombinator(t *testing.T) {
	type wrapped = gen.Arbitrary[any]
	for name, extend := range map[string]func(self wrapped) wrapped{
		"Slice": func(self wrapped) wrapped {
			return gen.Map(gen.Slice(self, 2, 2), func(v []any) any { return v })
		},
		"UniqueSlice": func(self wrapped) wrapped {
			return gen.Map(gen.UniqueSlice(self, func(v any) string { return fmt.Sprint(v) }, 1, 2), func(v []any) any { return v })
		},
		"MapOf": func(self wrapped) wrapped {
			return gen.Map(gen.MapOf(gen.Integer(0, 9), self, 1, 2), func(v map[int]any) any { return v })
		},
		"Ptr": func(self wrapped) wrapped {
			return gen.Map(gen.Ptr(self), func(v *any) any {
				if v == nil {
					return 0
				}
				return []any{*v}
			})
		},
		"OneOf": func(self wrapped) wrapped {
			return gen.OneOf(gen.Map(self, func(v any) any { return []any{v} }), gen.Constant[any](0))
		},
		"MapBack": func(self wrapped) wrapped {
			return gen.MapBack(self, func(v any) any { return []any{v} }, func(v any) (any, bool) { return v.([]any)[0], true })
		},
		"Filter": func(self wrapped) wrapped {
			return gen.Filter(gen.Map(self, func(v any) any { return []any{v} }), func(any) bool { return true })
		},
		"Commands": func(self wrapped) wrapped {
			return gen.Map(gen.Commands[holding](0, 1, gen.StructOf[holding](self)), func(v []holding) any {
				if len(v) == 0 {
					return 0
				}
				return v
			})
		},
		"Chain from self": func(self wrapped) wrapped {
			return gen.Chain(self, func(v any) wrapped { return gen.Constant[any]([]any{v}) })
		},
		"Chain to self": func(self wrapped) wrapped {
			return gen.Chain(gen.Bool(), func(bool) wrapped { return gen.Map(self, func(v any) any { return []any{v} }) })
		},
	} {
		// self draws only 7. OneOf, Ptr and Commands may draw a bare 0 instead.
		values := gen.Recursive(gen.Constant(7), extend, 1)
		tree, _ := failing(t, values, func(v any) bool { return v != any(7) && v != any(0) })
		if first := children(tree); len(first) == 0 || first[0] != any(7) {
			t.Errorf("%s: %v shrinks to %v, not first to the 7 inside it", name, tree.Value(), first)
		}
	}
	links := gen.Recursive(gen.Constant[*link](nil), func(self gen.Arbitrary[*link]) gen.Arbitrary[*link] {
		return gen.Ptr(gen.StructOf[link](gen.Integer(0, 9), self))
	}, 8)
	long := func(l *link) bool { return linkLength(l) >= 3 }
	tree, _ := failing(t, links, long)
	if got, _ := shrink(tree, long); linkLength(got.Value()) != 3 {
		t.Errorf("a list shrank to length %d, not 3", linkLength(got.Value()))
	}
}

type block struct{ Lines []any } // of int or call
type call struct{ Body block }

// Two kinds of value may hold each other, one drawn inside the extend of the
// other. The outer kind shrinks to a smaller one of its own even through the
// inner kind.
func TestRecursiveKindsMayHoldEachOther(t *testing.T) {
	blockOf := func(line gen.Arbitrary[any]) gen.Arbitrary[block] {
		return gen.StructOf[block](gen.Slice(line, 0, 3))
	}
	blocks := gen.Recursive(gen.Constant(block{}), func(self gen.Arbitrary[block]) gen.Arbitrary[block] {
		lines := gen.Recursive(gen.Integer(0, 9), func(gen.Arbitrary[any]) gen.Arbitrary[call] {
			return gen.StructOf[call](self)
		}, 1)
		return blockOf(lines)
	}, 3)
	inner := block{[]any{5}}
	outer := block{[]any{1, call{inner}}}
	first := fmt.Sprint(children(mustBack(t, blocks, outer))[0])
	if first != fmt.Sprint(inner) {
		t.Errorf("%v shrinks first to %s, not to the block inside its call", outer, first)
	}
}

// A value that holds many of another Recursive's shrinks at the cost of one
// that holds plain values.
func TestRecursiveInsideAnotherShrinksCheaply(t *testing.T) {
	type tagged struct {
		Tag  int
		Kids []tagged
	}
	wide := func(depth int) tagged {
		var grow func(int) tagged
		grow = func(depth int) (v tagged) {
			for range 6 * min(depth, 1) {
				v.Kids = append(v.Kids, grow(depth-1))
			}
			return v
		}
		return grow(depth)
	}(3)
	cost := func(tag gen.Arbitrary[int]) uint64 {
		trees := gen.Recursive(gen.StructOf[tagged](tag, gen.Constant[[]tagged](nil)), func(self gen.Arbitrary[tagged]) gen.Arbitrary[tagged] {
			return gen.StructOf[tagged](tag, gen.Slice(self, 0, 6))
		}, 3)
		tree := mustBack(t, trees, wide)
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		children(tree)
		runtime.ReadMemStats(&after)
		return after.TotalAlloc - before.TotalAlloc
	}
	digits := gen.Integer(0, 9)
	plain := cost(digits)
	nested := cost(gen.Recursive(digits, func(self gen.Arbitrary[int]) gen.Arbitrary[int] { return self }, 0))
	if nested > 3*plain {
		t.Errorf("shrinks allocate %d bytes with a Recursive inside, %d without", nested, plain)
	}
}

func TestRecursiveRejectsInvalidParts(t *testing.T) {
	digits := gen.Integer(0, 9)
	same := func(self gen.Arbitrary[int]) gen.Arbitrary[int] { return self }
	for _, c := range []struct {
		build func()
		want  string
	}{
		{func() { gen.Recursive(gen.Arbitrary[int]{}, same, 1) }, "gen.Recursive: base is the zero Arbitrary"},
		{func() { gen.Recursive[int, int, int](digits, nil, 1) }, "gen.Recursive: nil extend"},
		{func() { gen.Recursive(digits, same, -1) }, "gen.Recursive: depth -1 is negative"},
		{func() { gen.Recursive(gen.Bool(), same, 0) }, "gen.Recursive: base draws bool, but self draws int"},
		{func() {
			gen.Recursive(digits, func(gen.Arbitrary[int]) gen.Arbitrary[operation] { return gen.Constant(operation{}) }, 0)
		}, "gen.Recursive: extend draws gen_test.operation, but self draws int"},
		{func() {
			gen.Recursive(digits, func(gen.Arbitrary[int]) gen.Arbitrary[int] { return gen.Arbitrary[int]{} }, 1)
		}, "gen.Recursive: extend's result is the zero Arbitrary"},
	} {
		if got := panics(c.build); got != c.want {
			t.Errorf("got panic %v, want %s", got, c.want)
		}
	}
}

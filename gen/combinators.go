package gen

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"

	"github.com/chrisprijic/goracle/internal/data"
)

// OneOf draws from one of a copy of arbs, and shrinks within the branch that
// drew. Every branch is as likely as another, unless Weight says otherwise.
// It takes a value back through the first branch that can. It panics when
// arbs is empty or a branch is invalid.
func OneOf[T any](arbs ...Arbitrary[T]) Arbitrary[T] {
	if len(arbs) == 0 {
		panic("gen.OneOf: no branches")
	}
	arbs = slices.Clone(arbs)
	shares := make([]int, len(arbs))
	for i, a := range arbs {
		shares[i], a.weight = a.share(), 0
		panicIfUnfit(a, "gen.OneOf: branch "+strconv.Itoa(i))
	}
	panicIfHuge(shares, "gen.OneOf")
	return Arbitrary[T]{
		draw: func(r *rand.Rand, bias int) Tree[T] { return arbs[choose(r, shares)].draw(r, bias) },
		back: func(x T) (Tree[T], error) { return backThroughFirst(arbs, x, "gen.OneOf", "branch") },
	}
}

// backThroughFirst takes x back through the first of arbs that can. When
// none can, the error gives each one's reason, calling it a noun.
func backThroughFirst[T any](arbs []Arbitrary[T], x T, who, noun string) (Tree[T], error) {
	reasons := make([]string, len(arbs))
	for i, a := range arbs {
		t, err := a.TakeBack(x)
		if err == nil {
			return t, nil
		}
		if _, ok := err.(*takeBackError); !ok {
			return Tree[T]{}, err
		}
		reasons[i] = noun + " " + strconv.Itoa(i) + ": " + err.Error()
	}
	return Tree[T]{}, refuse(who, "no "+noun+" takes the value back ("+strings.Join(reasons, "; ")+")")
}

// Ptr draws nil one time in six and otherwise a pointer to a fresh value of
// elem, as fast-check's option does. A pointer shrinks to nil first, then through elem. It takes back nil and
// a pointer whose target elem takes back. Around an elem that can draw nil,
// such as another Ptr, it draws non-nil pointers to nil, which are not
// data: a history holding one is replayed by path but never saved.
func Ptr[T any](elem Arbitrary[T]) Arbitrary[*T] {
	panicIfUnfit(elem, "gen.Ptr: elem")
	var node func(Tree[T]) Tree[*T]
	node = func(t Tree[T]) Tree[*T] {
		v := t.value
		return Tree[*T]{value: &v, selves: t.selves, children: func(yield func(Tree[*T]) bool) {
			if !yield(leaf[*T](nil)) {
				return
			}
			for c := range t.Shrinks() {
				if !yield(node(c)) {
					return
				}
			}
		}}
	}
	return Arbitrary[*T]{
		draw: func(r *rand.Rand, bias int) Tree[*T] {
			if r.IntN(6) == 0 {
				return leaf[*T](nil)
			}
			return node(elem.draw(r, bias))
		},
		back: func(p *T) (Tree[*T], error) {
			if p == nil {
				return leaf[*T](nil), nil
			}
			t, err := elem.TakeBack(*p)
			if err != nil {
				return Tree[*T]{}, err
			}
			return node(t), nil
		},
	}
}

// Filter draws values of a for which keep is true and shrinks only to such
// values. Draw panics after 100 rejections in a row: legality belongs in the
// grammar or in Resolve. It takes back a value keep accepts and a takes back.
func Filter[T any](a Arbitrary[T], keep func(T) bool) Arbitrary[T] {
	panicIfUnfit(a, "gen.Filter: a")
	if keep == nil {
		panic("gen.Filter: nil keep")
	}
	return Arbitrary[T]{
		draw: func(r *rand.Rand, bias int) Tree[T] {
			for range 100 {
				if t := a.draw(r, bias); keep(t.value) {
					return filterTree(t, keep)
				}
			}
			panic("gen.Filter: 100 draws in a row were rejected")
		},
		back: func(v T) (Tree[T], error) {
			if !keep(v) {
				return Tree[T]{}, refuse("gen.Filter", "keep rejects the value")
			}
			t, err := a.TakeBack(v)
			if err != nil {
				return Tree[T]{}, err
			}
			return filterTree(t, keep), nil
		},
	}
}

// Map draws to(a's value) and shrinks through the drawn tree. It cannot take
// a value back, so a source with fixed or constructed histories uses MapBack.
func Map[A, B any](a Arbitrary[A], to func(A) B) Arbitrary[B] {
	panicIfUnfit(a, "gen.Map: a")
	if to == nil {
		panic("gen.Map: nil to")
	}
	return Arbitrary[B]{
		draw: func(r *rand.Rand, bias int) Tree[B] { return mapTree(a.draw(r, bias), to) },
		back: func(B) (Tree[B], error) {
			return Tree[B]{}, refuse("gen.Map", "it has no inverse; use gen.MapBack")
		},
	}
}

// MapBack is Map with an inverse, fast-check's map with an unmapper. It
// draws and shrinks as Map does. It takes back b when from(b) returns a
// value that a takes back and that to maps to a value data-equal to b.
func MapBack[A, B any](a Arbitrary[A], to func(A) B, from func(B) (A, bool)) Arbitrary[B] {
	panicIfUnfit(a, "gen.MapBack: a")
	if to == nil || from == nil {
		panic("gen.MapBack: nil function")
	}
	return Arbitrary[B]{
		draw: func(r *rand.Rand, bias int) Tree[B] { return mapTree(a.draw(r, bias), to) },
		back: func(b B) (Tree[B], error) {
			x, ok := from(b)
			if !ok {
				return Tree[B]{}, refuse("gen.MapBack", "its inverse rejects the value")
			}
			t, err := a.TakeBack(x)
			if _, inner := err.(*takeBackError); inner {
				// The inner path locates the inverse's result, not b.
				return Tree[B]{}, refuse("gen.MapBack", "the arbitrary it maps cannot take back what its inverse returned ("+err.Error()+")")
			}
			if err != nil {
				return Tree[B]{}, err
			}
			m := mapTree(t, to)
			eq, err := data.EqualChecked(m.value, b)
			if err != nil {
				return Tree[B]{}, err
			}
			if !eq {
				return Tree[B]{}, refuse("gen.MapBack", "its inverse does not map back to the same value")
			}
			return m, nil
		},
	}
}

// Chain draws a value of a, then a value of next(that value) from a stream
// seeded by the draw. It shrinks the first value, redrawing the second from
// the same seed as a draw of the same index, then the second value. It
// cannot take a value back. It panics when next returns the zero
// Arbitrary.
func Chain[A, B any](a Arbitrary[A], next func(A) Arbitrary[B]) Arbitrary[B] {
	panicIfUnfit(a, "gen.Chain: a")
	if next == nil {
		panic("gen.Chain: nil next")
	}
	var node func(ta Tree[A], seed uint64, bias int) Tree[B]
	node = func(ta Tree[A], seed uint64, bias int) Tree[B] {
		b := next(ta.value)
		panicIfUnfit(b, "gen.Chain: next's result")
		// stream(seed, 0), the seeding convention of every goracle stream.
		tb := b.draw(rand.New(rand.NewPCG(seed, 0)), bias)
		return Tree[B]{value: tb.value, selves: joined(ta.selves, tb.selves), children: func(yield func(Tree[B]) bool) {
			for ca := range ta.Shrinks() {
				if !yield(node(ca, seed, bias)) {
					return
				}
			}
			for cb := range tb.Shrinks() {
				if !yield(cb) {
					return
				}
			}
		}}
	}
	return Arbitrary[B]{
		draw: func(r *rand.Rand, bias int) Tree[B] {
			ta := a.draw(r, bias)
			return node(ta, r.Uint64(), bias)
		},
		back: func(B) (Tree[B], error) {
			return Tree[B]{}, refuse("gen.Chain", "a dependent draw has no inverse")
		},
	}
}

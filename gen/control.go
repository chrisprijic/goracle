package gen

import (
	"math/rand/v2"
	"strconv"
)

// NoShrink draws as a does, but its values do not shrink, not even to the
// smaller ones a Recursive drew inside them. It takes back what a takes
// back. Use it for a part whose exact value never explains a failure, such
// as a random seed. To shorten a slow shrink, set the property's Timeout,
// which still reports the smallest failure found.
func NoShrink[T any](a Arbitrary[T]) Arbitrary[T] {
	panicIfUnfit(a, "gen.NoShrink: a")
	return retree(a, func(t Tree[T]) Tree[T] { return leaf(t.value) })
}

// LimitShrink draws as a does, but offers at most max smaller values while
// one drawn value shrinks. The offers count along the whole path: after a
// shrink to the third child of a value, max-3 are left. The first offers
// are those of a, but none to the smaller values a Recursive around it
// would find inside. It takes back what a takes back. It panics when max is
// negative.
func LimitShrink[T any](a Arbitrary[T], max int) Arbitrary[T] {
	panicIfUnfit(a, "gen.LimitShrink: a")
	if max < 0 {
		panic("gen.LimitShrink: max " + strconv.Itoa(max) + " is negative")
	}
	return retree(a, func(t Tree[T]) Tree[T] { return limitTree(t, max) })
}

// limitTree keeps the first left children of t. A caller that descends to a
// child has seen the ones before it, so they count against the child too.
func limitTree[T any](t Tree[T], left int) Tree[T] {
	return Tree[T]{value: t.value, children: func(yield func(Tree[T]) bool) {
		left := left
		if left == 0 {
			return
		}
		for c := range t.Shrinks() {
			left--
			if !yield(limitTree(c, left)) || left == 0 {
				return
			}
		}
	}}
}

// retree is a with to applied to each of its trees.
func retree[T any](a Arbitrary[T], to func(Tree[T]) Tree[T]) Arbitrary[T] {
	return Arbitrary[T]{
		draw: func(r *rand.Rand, bias int) Tree[T] { return to(a.draw(r, bias)) },
		back: func(v T) (Tree[T], error) {
			t, err := a.back(v)
			if err != nil {
				return Tree[T]{}, err
			}
			return to(t), nil
		},
	}
}

// NoBias draws from a with no edge draws, so every index of a stream draws
// alike. It shrinks and takes back as a does.
func NoBias[T any](a Arbitrary[T]) Arbitrary[T] {
	panicIfUnfit(a, "gen.NoBias: a")
	return Arbitrary[T]{
		draw: func(r *rand.Rand, _ int) Tree[T] { return a.draw(r, 0) },
		back: a.back,
	}
}

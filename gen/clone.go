package gen

import (
	"iter"
	"math/rand/v2"
	"strconv"

	"github.com/chrisprijic/goracle/internal/data"
)

// Clone draws a value of a and returns n equal copies of it, which shrink
// together. The value is drawn anew for each copy, so a function that
// changes a slice, a map or what a pointer points to in one copy does not
// change it in another, unless a itself shares it, as Constant does.
//
// It takes back n equal values that a takes back. The smaller copies of those
// may share memory, which matters only to a history that is not data: the
// runner copies any other before each run. It panics when n is negative.
func Clone[T any](a Arbitrary[T], n int) Arbitrary[[]T] {
	panicIfUnfit(a, "gen.Clone: a")
	if n < 0 {
		panic("gen.Clone: n " + strconv.Itoa(n) + " is negative")
	}
	return Arbitrary[[]T]{
		draw: func(r *rand.Rand, bias int) Tree[[]T] {
			seed, copies := r.Uint64(), make([]Tree[T], n)
			for i := range copies {
				copies[i] = a.draw(rand.New(rand.NewPCG(seed, 0)), bias)
			}
			return cloneTree(copies)
		},
		back: func(v []T) (Tree[[]T], error) {
			if len(v) != n {
				return Tree[[]T]{}, refuse("gen.Clone", "length "+strconv.Itoa(len(v))+" is not "+strconv.Itoa(n))
			}
			if n == 0 {
				return leaf(v), nil
			}
			copies := make([]Tree[T], n)
			for i, x := range v {
				eq, err := data.EqualChecked(v[0], x)
				if err != nil {
					return Tree[[]T]{}, err
				}
				if !eq {
					return Tree[[]T]{}, refuse("gen.Clone", "values 0 and "+strconv.Itoa(i)+" differ")
				}
				if _, err := a.back(x); err != nil {
					return Tree[[]T]{}, within(err, "["+strconv.Itoa(i)+"]")
				}
				// Equal values can still shrink apart, such as two NaNs with other
				// bits, so every tree is that of the first.
				if copies[i], err = a.back(v[0]); err != nil {
					return Tree[[]T]{}, err
				}
			}
			t := cloneTree(copies)
			t.value = v
			return t, nil
		},
	}
}

// cloneTree is the tree of the values of copies, which are equal trees.
func cloneTree[T any](copies []Tree[T]) Tree[[]T] {
	if len(copies) == 0 {
		return leaf([]T{})
	}
	value, _ := gathered(copies)
	return Tree[[]T]{value: value, selves: copies[0].selves, children: func(yield func(Tree[[]T]) bool) {
		others := make([]func() (Tree[T], bool), len(copies)-1)
		for i := range others {
			next, stop := iter.Pull(copies[i+1].Shrinks())
			defer stop()
			others[i] = next
		}
		for first := range copies[0].Shrinks() {
			smaller := []Tree[T]{first}
			for _, next := range others {
				same, _ := next()
				smaller = append(smaller, same)
			}
			if !yield(cloneTree(smaller)) {
				return
			}
		}
	}}
}

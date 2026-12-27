package gen

import (
	"math/rand/v2"
	"slices"
	"strconv"

	"github.com/chrisprijic/goracle/internal/data"
)

// Subset draws non-nil slices of between min and max of values, in the order
// values has them, as fast-check's subarray does. It uses each of values
// once at most, so values with repeats can draw repeats. Every length is as
// likely as another, except that some draws take a short one.
//
// A subset shrinks by deleting spans, largest first, while its length stays
// at least min. It takes back a slice of legal length that values holds in
// that order, comparing them as data, and nil only when min is 0, as nil. It
// panics when min is negative or above max, or max is above the number of
// values.
func Subset[T any](values []T, min, max int) Arbitrary[[]T] {
	return choice(values, min, max, false, "gen.Subset")
}

// Shuffle draws as Subset does, but in random order, as fast-check's
// shuffledSubarray does. With min and max both len(values) it draws
// permutations:
//
//	gen.Shuffle([]string{"created", "paid", "shipped"}, 3, 3)
//
// It shrinks as Subset does, and then by putting spans back into the order
// of values, largest first, down to two neighbors. So list values in the
// order that is easiest to read. fast-check leaves the order as drawn.
//
// It takes back a slice of legal length that values holds in any order.
func Shuffle[T any](values []T, min, max int) Arbitrary[[]T] {
	return choice(values, min, max, true, "gen.Shuffle")
}

func choice[T any](values []T, least, most int, shuffled bool, who string) Arbitrary[[]T] {
	lengths(least, most, who)
	if most > len(values) {
		panic(who + ": length range " + span(least, most) + " needs more than the " + strconv.Itoa(len(values)) + " values given")
	}
	values = slices.Clone(values)
	return Arbitrary[[]T]{
		draw: func(r *rand.Rand, bias int) Tree[[]T] {
			top := most
			if bias > 0 && least < most && r.IntN(bias) == 0 {
				top = shortest(least, most)
			}
			n := least + r.IntN(top-least+1)
			at := r.Perm(len(values))[:n]
			if !shuffled {
				slices.Sort(at)
			}
			return choiceTree(values, at, least, shuffled)
		},
		back: func(v []T) (Tree[[]T], error) {
			if len(v) < least || len(v) > most {
				return Tree[[]T]{}, refuse(who, "length "+strconv.Itoa(len(v))+" is outside "+span(least, most))
			}
			if v == nil {
				return leaf[[]T](nil), nil
			}
			at, used, from := make([]int, len(v)), make([]bool, len(values)), 0
			for i, x := range v {
				k, err := unused(values, used, from, x)
				if err != nil {
					return Tree[[]T]{}, err
				}
				if k < 0 {
					return Tree[[]T]{}, within(refuse(who, "no value left to choose is equal to it"), "["+strconv.Itoa(i)+"]")
				}
				at[i], used[k] = k, true
				if !shuffled {
					from = k
				}
			}
			return choiceTree(values, at, least, shuffled), nil
		},
	}
}

// unused returns the first index at or after from that is not used and whose
// value is data-equal to x, or -1.
func unused[T any](values []T, used []bool, from int, x T) (int, error) {
	for k := from; k < len(values); k++ {
		if used[k] {
			continue
		}
		if eq, err := data.EqualChecked(x, values[k]); err != nil || eq {
			return k, err
		}
	}
	return -1, nil
}

// choiceTree is the tree of the values at the indexes at.
func choiceTree[T any](values []T, at []int, least int, shuffled bool) Tree[[]T] {
	value := make([]T, len(at))
	for i, k := range at {
		value[i] = values[k]
	}
	return Tree[[]T]{value: value, children: func(yield func(Tree[[]T]) bool) {
		for from, to := range spans(len(at), least) {
			if !yield(choiceTree(values, slices.Delete(slices.Clone(at), from, to), least, shuffled)) {
				return
			}
		}
		if !shuffled {
			return
		}
		// Each span overlaps half of the next, down to every two neighbors.
		for size := len(at); size > 1; size = (size + 1) / 2 {
			for from, to := 0, 0; to < len(at); from += size / 2 {
				to = min(from+size, len(at))
				if slices.IsSorted(at[from:to]) {
					continue
				}
				next := slices.Clone(at)
				slices.Sort(next[from:to])
				if !yield(choiceTree(values, next, least, shuffled)) {
					return
				}
			}
		}
	}}
}

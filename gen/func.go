package gen

import (
	"cmp"
	"hash/fnv"
	"iter"
	"math"
	"math/rand/v2"
)

// Func draws functions that return values of out. Name the type of the
// argument, and Go infers the rest:
//
//	gen.Func[string](gen.Bool()) // draws a func(string) bool
//
// A function returns the same value for equal arguments. It has up to 12
// values to return and picks one by the argument, so many arguments share
// one. To take more than one argument, make In a struct.
//
// It shrinks to fewer values, so to a function that always returns the
// same, and then shrinks each value.
//
// A func is not data, so a history that holds one is replayed by its path
// but never saved, a report does not show what it returns, and it cannot be
// taken back. For that, draw a MapOf of answers, and build the function in
// the Driver. The function panics when its argument holds a func, a channel or
// itself, or is nested deeper than 50,000 levels.
func Func[In, Out any](out Arbitrary[Out]) Arbitrary[func(In) Out] {
	panicIfUnfit(out, "gen.Func: out")
	outs := Slice(out, 1, 12)
	return Arbitrary[func(In) Out]{
		draw: func(r *rand.Rand, bias int) Tree[func(In) Out] {
			answers := outs.draw(r, bias)
			seed := r.Uint64()
			return mapTree(answers, func(answers []Out) func(In) Out {
				return func(x In) Out { return answers[slot(seed, x, uint64(len(answers)), "gen.Func")] }
			})
		},
		back: func(func(In) Out) (Tree[func(In) Out], error) {
			return Tree[func(In) Out]{}, refuse("gen.Func", "a func is not data")
		},
	}
}

// CompareFunc draws functions that order values of T, for slices.SortFunc and
// its like. Each is negative when a comes before b, positive when it comes
// after b, and 0 when they share a place, as unequal values sometimes do. So
// it finds code that relies on the usual order of T, or on no ties.
//
//	gen.CompareFunc[string]()
//
// It does not shrink. What Func says about data holds here too.
func CompareFunc[T any]() Arbitrary[func(a, b T) int] {
	return Arbitrary[func(a, b T) int]{
		draw: func(r *rand.Rand, bias int) Tree[func(a, b T) int] {
			// Few places give many ties. An edge draw takes very few.
			places := Integer[uint64](1, math.MaxUint32).draw(r, bias).value
			seed := r.Uint64()
			return leaf(func(a, b T) int {
				return cmp.Compare(slot(seed, a, places, "gen.CompareFunc"), slot(seed, b, places, "gen.CompareFunc"))
			})
		},
		back: func(func(a, b T) int) (Tree[func(a, b T) int], error) {
			return Tree[func(a, b T) int]{}, refuse("gen.CompareFunc", "a func is not data")
		},
	}
}

// CompareBooleanFunc draws what CompareFunc does, but as functions that
// report whether a comes before b, for sort.Slice and its like.
func CompareBooleanFunc[T any]() Arbitrary[func(a, b T) bool] {
	order := CompareFunc[T]()
	return Arbitrary[func(a, b T) bool]{
		draw: func(r *rand.Rand, bias int) Tree[func(a, b T) bool] {
			return mapTree(order.draw(r, bias), func(order func(a, b T) int) func(a, b T) bool {
				return func(a, b T) bool { return order(a, b) < 0 }
			})
		},
		back: func(func(a, b T) bool) (Tree[func(a, b T) bool], error) {
			return Tree[func(a, b T) bool]{}, refuse("gen.CompareBooleanFunc", "a func is not data")
		},
	}
}

// slot gives x one of n places, the same one to equal values.
func slot[T any](seed uint64, x T, n uint64, who string) uint64 {
	w, err := writeTyped(x)
	if err != nil {
		panic(who + ": the argument " + err.Error())
	}
	h := fnv.New64a()
	h.Write(w.text)
	return rand.New(rand.NewPCG(seed, h.Sum64())).Uint64N(n)
}

// InfiniteStream draws endless sequences of values of a, which are drawn as
// the caller asks for them. Each range over one starts again from the same
// first value. To go on where the last read stopped, use iter.Pull.
//
// It does not shrink. A sequence is not data, so a history that holds one is
// replayed by its path but never saved, and it cannot be taken back. For
// that, draw a Slice of as many values as the Driver reads.
func InfiniteStream[T any](a Arbitrary[T]) Arbitrary[iter.Seq[T]] {
	panicIfUnfit(a, "gen.InfiniteStream: a")
	return Arbitrary[iter.Seq[T]]{
		draw: func(r *rand.Rand, bias int) Tree[iter.Seq[T]] {
			if bias > 0 && r.IntN(bias) != 0 {
				bias = 0 // as for the elements of a Slice
			}
			seed := r.Uint64()
			return leaf[iter.Seq[T]](func(yield func(T) bool) {
				for r := rand.New(rand.NewPCG(seed, 0)); yield(a.draw(r, bias).value); {
				}
			})
		},
		back: func(iter.Seq[T]) (Tree[iter.Seq[T]], error) {
			return Tree[iter.Seq[T]]{}, refuse("gen.InfiniteStream", "a sequence is not data")
		},
	}
}

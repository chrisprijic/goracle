package gen

import (
	"math/rand/v2"
	"slices"
	"strconv"
)

// Weight makes OneOf choose a n times as often as a part without a weight,
// which counts as 1. This draws nine reads for each delete:
//
//	gen.OneOf(gen.Weight(9, gen.Constant("read")), gen.Constant("delete"))
//
// Commands tries a first that much more often, but still draws only commands
// that Check accepts.
//
// Only a direct part of OneOf or Commands may have a weight. Every other
// function of this package panics on one, because it would be ignored.
// Weight panics when n is below 1, or a is the zero Arbitrary or has a
// weight already.
func Weight[T any](n int, a Arbitrary[T]) Arbitrary[T] {
	panicIfUnfit(a, "gen.Weight: a")
	if n < 1 {
		panic("gen.Weight: weight " + strconv.Itoa(n) + " is below 1")
	}
	a.weight = n
	return a
}

// weighted ends a panic about a part whose weight would be ignored.
const weighted = " has a weight, which only OneOf and Commands use"

func (a Arbitrary[T]) plain() bool { return a.weight == 0 }
func (a Arbitrary[T]) share() int  { return max(a.weight, 1) }

// panicIfHuge panics when the sum of shares overflows an int.
func panicIfHuge(shares []int, who string) {
	total := 0
	for _, n := range shares {
		if total += n; total < 0 {
			panic(who + ": the weights add up to more than an int holds")
		}
	}
}

// choose draws an index of shares, each as often as its share.
func choose(r *rand.Rand, shares []int) int {
	total := 0
	for _, n := range shares {
		total += n
	}
	at := r.IntN(total)
	i := 0
	for ; at >= shares[i]; i++ {
		at -= shares[i]
	}
	return i
}

// turns draws an order of the indexes of shares. Each turn goes to one of
// those left, chosen by its share.
func turns(r *rand.Rand, shares []int) []int {
	if slices.Max(shares) == 1 {
		return r.Perm(len(shares)) // as before weights, for the seeds saved then
	}
	left, order := slices.Clone(shares), make([]int, len(shares))
	for t := range order {
		order[t] = choose(r, left)
		left[order[t]] = 0
	}
	return order
}

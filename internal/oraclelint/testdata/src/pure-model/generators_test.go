package quota_test

import (
	"math/rand/v2"

	"github.com/chrisprijic/goracle/gen"
)

var (
	noisy  = gen.Map(gen.Integer(0, 9), func(n int) int { return n + rand.IntN(2) })
	wobbly = gen.Map(gen.Integer(0, 9), wobble)
	steady = gen.Map(gen.Integer(0, 9), func(n int) int { return n + 1 })
	opaque gen.Arbitrary[int]
	made   = factory()
	bound  = gen.Chain(gen.Integer(0, 9), func(int) gen.Arbitrary[int] { return noisy })

	// The mapper names wobble and never calls it.
	named = gen.Map(gen.Integer(0, 9), func(n int) int { _ = wobble; return n })
	// Only one field reads, and a field is opaque.
	fields = struct{ good, bad gen.Arbitrary[int] }{steady, noisy}

	// Each declaration is read once, however often others use it.
	wide0 = gen.OneOf(steady, steady, steady, steady, steady, steady, steady, steady)
	wide1 = gen.OneOf(wide0, wide0, wide0, wide0, wide0, wide0, wide0, wide0)
	wide2 = gen.OneOf(wide1, wide1, wide1, wide1, wide1, wide1, wide1, wide1)
	wide3 = gen.OneOf(wide2, wide2, wide2, wide2, wide2, wide2, wide2, wide2)
	wide4 = gen.OneOf(wide3, wide3, wide3, wide3, wide3, wide3, wide3, wide3)
	wide5 = gen.OneOf(wide4, wide4, wide4, wide4, wide4, wide4, wide4, wide4)
	wide6 = gen.OneOf(wide5, wide5, wide5, wide5, wide5, wide5, wide5, wide5)
	wide7 = gen.OneOf(wide6, wide6, wide6, wide6, wide6, wide6, wide6, wide6)
	wide8 = gen.OneOf(wide7, wide7, wide7, wide7, wide7, wide7, wide7, wide7)
	wide9 = gen.OneOf(wide8, wide8, wide8, wide8, wide8, wide8, wide8, wide8)
)

func factory() gen.Arbitrary[int] { return noisy }

func again(n int) gen.Arbitrary[int] { return gen.OneOf(steady, again(n-1)) }

func wobble(n int) int { return n + rand.IntN(2) }

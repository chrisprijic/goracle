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
)

func wobble(n int) int { return n + rand.IntN(2) }

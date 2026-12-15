package quota_test

import (
	"context"
	"math/rand"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
)

var law = goracle.Law{Statement: "one"}

func model(n int, _ goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "n", Value: n}} }

func drive(_ context.Context, n int, observe goracle.Observe) error {
	observe("n", n)
	return nil
}

var generate = gen.Integer(0, 2)

func seeds() []uint64 { return []uint64{rand.Uint64()} }

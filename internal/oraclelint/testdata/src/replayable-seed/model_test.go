package quota_test

import (
	"math/rand"

	"github.com/chrisprijic/goracle"
)

type trace = goracle.Trace[int]

var law = goracle.Law{Name: "one"}

func model(n int) trace { return trace{{Checkpoint: "n", Value: n}} }

func drive(n int, r *goracle.Recorder[int]) error {
	r.Observe("n", n)
	return nil
}

func generate(t *goracle.Tape) int { return t.Intn(3) }

func seeds() []uint64 { return []uint64{rand.Uint64()} }

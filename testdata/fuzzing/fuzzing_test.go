// Package fuzzing holds fuzz targets whose corpus the runner's own tests
// replay.
package fuzzing

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
)

func sevens(h []int) int {
	n := 0
	for _, x := range h {
		if x == 7 {
			n++
		}
	}
	return n
}

// drawn counts sevens, and its driver misses one in a history of four or
// more.
var drawn = goracle.Property[[]int, goracle.Trace]{
	ID:        "drawn",
	Law:       goracle.Law{Statement: "s", Authority: "the spec", Limits: "x"},
	Owns:      []string{"x.go"},
	Histories: goracle.Generated[[]int]{Arbitrary: gen.Slice(gen.Integer(0, 9), 0, 20), Runs: 1},
	Model: func(h []int, _ goracle.Trace) goracle.Trace {
		return goracle.Trace{{Checkpoint: "n", Value: sevens(h)}}
	},
	Driver: func(_ context.Context, h []int, observe goracle.Observe) error {
		n := sevens(h)
		if len(h) >= 4 && slices.Contains(h, 7) {
			n--
		}
		observe("n", n)
		return nil
	},
	Check: goracle.Exact[[]int],
}

// picked's driver fails on its last case.
var picked = goracle.Property[int, goracle.Trace]{
	ID:        "picked",
	Law:       goracle.Law{Statement: "s", Authority: "the spec", Limits: "x"},
	Owns:      []string{"x.go"},
	Histories: goracle.Enumerated[int]{Cases: []int{1, 2, 3}},
	Model:     func(int, goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "n", Value: true}} },
	Driver: func(_ context.Context, n int, observe goracle.Observe) error {
		if n == 3 {
			return errors.New("three")
		}
		observe("n", true)
		return nil
	},
	Check: goracle.Exact[int],
}

func FuzzDrawn(f *testing.F) { drawn.Fuzz(f) }

func FuzzPicked(f *testing.F) { picked.Fuzz(f) }

// Package collect holds properties that the runner's own tests collect
// under GORACLE_MANIFEST and limit to one test file under
// GORACLE_TARGET_FILE.
package collect

import (
	"context"
	"fmt"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
)

// property passes every history. Its driver prints a line on each call,
// which a collect-only run must never print.
func property[H any](id string, histories goracle.Histories[H]) goracle.Property[H, any] {
	return goracle.Property[H, any]{
		ID: id, Law: goracle.Law{Statement: "s", Authority: "the spec", Limits: "x"}, Owns: []string{"x.go", "y.go#F"},
		Histories: histories,
		Model:     func(H, goracle.Trace) any { return nil },
		Driver: func(context.Context, H, goracle.Observe) error {
			fmt.Println("driver called")
			return nil
		},
		Check: func(H, goracle.Trace, any) *goracle.Violation { return nil },
	}
}

func TestCollect(t *testing.T) {
	goracle.Run(t,
		property("cases", goracle.Enumerated[int]{Cases: []int{1, 2, 3}}),
		property("drawn", goracle.Generated[int]{Arbitrary: gen.Integer(0, 9), Runs: 7}),
		goracle.Custom{
			ID: "foreign", Law: goracle.Law{Statement: "s", Authority: "the spec", Limits: "x"}, Owns: []string{"x.go"},
			Units: []goracle.CustomUnit{{Name: "main", Run: foreign}, {Name: "witness", Fault: "off by one", Run: foreign}},
		},
	)
}

func foreign(context.Context, *goracle.Campaign) error {
	fmt.Println("driver called")
	return nil
}

// TestLate holds a fixed history its arbitrary cannot draw, which
// registration finds after it wrote the manifest line.
func TestLate(t *testing.T) {
	goracle.Run(t, property("late", goracle.Generated[int]{
		Arbitrary: gen.Integer(0, 9),
		Runs:      1,
		Fixed:     []goracle.FixedHistory[int]{{Name: "big", History: 99}},
	}))
}

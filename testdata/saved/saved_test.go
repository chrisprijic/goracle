// Package saved holds failing properties whose saved tokens the runner's
// own tests replay in a child go test.
package saved

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
)

var law = goracle.Law{Statement: "s", Authority: "a", Limits: "x"}

// observing observes what the driver gives and owes a value no history
// observes, so every history fails and prints what it observed. Its driver
// prints a line on each call for the replays to count.
func observing[H any](id string, histories goracle.Histories[H], observed func(H) any) goracle.Property[H, any] {
	return goracle.Property[H, any]{
		ID: id, Law: law, Owns: []string{"x.go"}, Histories: histories,
		Model: func(H, goracle.Trace) any { return "never" },
		Driver: func(_ context.Context, h H, observe goracle.Observe) error {
			fmt.Println("driver called")
			observe("a", observed(h))
			return nil
		},
		Check: func(_ H, tr goracle.Trace, expected any) *goracle.Violation {
			return goracle.Differs("a", "l", tr[0].Value, expected)
		},
	}
}

type pointer struct{ P *[]int }

func TestPointers(t *testing.T) {
	empty := []int{}
	p := observing("pointers", goracle.Enumerated[pointer]{Cases: []pointer{{}, {P: &empty}}}, func(h pointer) any { return h.P != nil })
	p.Label = func(h pointer) string {
		if h.P == nil {
			return "nil"
		}
		return "empty"
	}
	goracle.Run(t, p)
}

type point struct{ X, Y int }

type boxed struct{ V any }

func TestUnregistered(t *testing.T) {
	p := observing("boxed", goracle.Enumerated[boxed]{Cases: []boxed{{V: point{1, 2}}}}, func(boxed) any { return true })
	p.Label = func(boxed) string { return "point" }
	goracle.Run(t, p)
}

type aliased struct{ A, B map[string]int }

// TestIdentity fails on two histories whose encodings are exact but whose
// decoded copies behave otherwise: a sentinel error, and one map that two
// fields share.
func TestIdentity(t *testing.T) {
	sentinel := observing("sentinel", goracle.Enumerated[error]{Cases: []error{io.EOF}}, func(h error) any { return errors.Is(h, io.EOF) })
	sentinel.Label = func(error) string { return "eof" }
	m := map[string]int{"x": 1}
	shared := observing("shared", goracle.Enumerated[aliased]{Cases: []aliased{{m, m}}}, func(h aliased) any {
		h.B["x"] = 2
		return h.A["x"]
	})
	shared.Label = func(aliased) string { return "map" }
	goracle.Run(t, sentinel, shared)
}

func TestBuilt(t *testing.T) {
	goracle.Run(t, observing("built", goracle.Generated[int]{
		Arbitrary: gen.Integer(0, 1<<30), Runs: 1, Bases: 1,
		States:      []goracle.State{{Name: "s"}},
		Constructed: []goracle.ConstructedHistory[int]{{Name: "c", Enters: []string{"s"}, Build: func(h int) int { return h / 2 }}},
		Fixed:       []goracle.FixedHistory[int]{{Name: "f", History: 100, Enters: []string{"s"}}},
	}, func(h int) any {
		if h == 100 {
			return h
		}
		return "never"
	}))
}

// loud is data, but its String method panics.
type loud int

func (loud) String() string { panic("a failure printed a history with its String method") }

type withFunc struct {
	F func()
	S loud
}

func TestFunc(t *testing.T) {
	goracle.Run(t, observing("funcs", goracle.Generated[withFunc]{
		Arbitrary: gen.Custom(
			func(r *rand.Rand) withFunc { return withFunc{F: func() {}, S: loud(r.IntN(10))} },
			func(withFunc) iter.Seq[withFunc] { return func(func(withFunc) bool) {} },
			func(withFunc) bool { return true }),
		Runs: 1, FixedSeeds: []uint64{1},
	}, func(withFunc) any { return true }))
}

// TestLost fails two fixed histories that save no token. One owes a state
// whose name JSON cannot carry, and one is too long for a command line.
func TestLost(t *testing.T) {
	long := strings.Repeat("a", 100<<10)
	goracle.Run(t, observing("lost", goracle.Generated[string]{
		Arbitrary: gen.ConstantFrom("", long),
		Runs:      1,
		Measured:  []goracle.State{{Name: "\xff"}},
		Fixed:     []goracle.FixedHistory[string]{{Name: "state", Enters: []string{"\xff"}}, {Name: "long", History: long}},
	}, func(string) any { return true }))
}

// Package register holds declarations whose registration the runner's own
// tests check in a child go test: names, collisions and load errors.
package register

import (
	"context"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
)

var law = goracle.Law{Statement: "s", Authority: "a", Limits: "x"}

// labeled is a property whose cases are its unit names. Case "bad" fails.
func labeled(id string, labels ...string) goracle.Property[string, any] {
	return goracle.Property[string, any]{
		ID: id, Law: law, Owns: []string{"x.go"},
		Histories: goracle.Enumerated[string]{Cases: labels},
		Label:     func(h string) string { return h },
		Model:     func(string, goracle.Trace) any { return nil },
		Driver: func(_ context.Context, h string, observe goracle.Observe) error {
			observe("a", h)
			return nil
		},
		Check: func(h string, _ goracle.Trace, _ any) *goracle.Violation {
			if h == "bad" {
				return &goracle.Violation{Checkpoint: "a", Difference: "bad"}
			}
			return nil
		},
	}
}

func TestSuite(t *testing.T) {
	t.Run("user suite", func(t *testing.T) {
		p := labeled("prop/1", "bad", "good", "empty")
		p.Label = func(h string) string {
			return map[string]string{"bad": "case a/b", "good": "case aX2Fb"}[h]
		}
		goracle.Run(t, p)
	})
}

func TestEmpty(t *testing.T) {
	p := labeled("e")
	p.Histories = goracle.Enumerated[string]{States: []string{"s"}}
	goracle.Run(t, p)
}

func TestLabelPanic(t *testing.T) {
	goracle.Run(t, goracle.Property[any, any]{
		ID: "labels", Law: law, Owns: []string{"x.go"},
		Histories: goracle.Enumerated[any]{Cases: []any{1, make(chan int)}},
		Label:     func(any) string { panic("boom") },
		Model:     func(any, goracle.Trace) any { return nil },
		Driver:    func(context.Context, any, goracle.Observe) error { return nil },
		Check:     func(any, goracle.Trace, any) *goracle.Violation { return nil },
	})
}

func TestCollisions(t *testing.T) {
	goracle.Run(t, labeled("dup", "c"))
	goracle.Run(t, labeled("dup", "c"))
	goracle.Run(t, labeled("a b", "c"), labeled("a_b", "c"))
	goracle.Run(t, labeled(" ", "c"))
	goracle.Run(t, labeled("units", "x y", "x_y"))
	goracle.Run(t, labeled("reserved", "reach"))
	unset := labeled("unset", "c")
	unset.Histories = goracle.Generated[string]{Arbitrary: gen.Constant("c")}
	goracle.Run(t, unset)
	goracle.Config{Registry: []string{"a"}}.Run(t, labeled("b", "c"))
	t.Run("taken", func(*testing.T) {})
	goracle.Run(t, labeled("taken", "c"))
	t.Run("stolen/c", func(*testing.T) {})
	goracle.Run(t, labeled("stolen", "c"))
}

func TestReplay(t *testing.T) {
	goracle.Run(t, labeled("E", "c"))
	goracle.Run(t, labeled("other", "c"))
}

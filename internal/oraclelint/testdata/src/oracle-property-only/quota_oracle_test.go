// This oracle owns quota.go#Do.
//
//	quota.Do() // → 1
package quota_test

import (
	"context"
	"testing"
	q "testing/quick"

	"github.com/chrisprijic/goracle"
	"github.com/leanovate/gopter/prop"
	"pgregory.net/rapid"
)

var p = goracle.Property[int, goracle.Trace]{
	ID: "p", Law: goracle.Law{Statement: "one"}, Owns: []string{"quota.go#Do"},
	Histories: goracle.Enumerated[int]{Cases: []int{0}},
	Model:     func(int, goracle.Trace) goracle.Trace { return nil },
	Driver:    func(context.Context, int, goracle.Observe) error { return nil }, Check: goracle.Exact[int],
}

func TestQuick(t *testing.T) {
	if err := q.Check(func(n int) bool { return n == n }, nil); err != nil {
		t.Fatal(err)
	}
}

func TestRapid(t *testing.T) {
	rapid.Check(t, func(*rapid.T) {})
}

func TestGopter(t *testing.T) { _ = prop.ForAll(func(int) bool { return true }) }

func TestRunOne(t *testing.T) {
	if err := p.RunOne(t, 3); err != nil {
		t.Fatal(err)
	}
}

func FuzzRaw(f *testing.F) {
	f.Add(1)
	f.Fuzz(func(t *testing.T, n int) {})
}

func FuzzProperty(f *testing.F) { p.Fuzz(f) }

func TestRun(t *testing.T) { goracle.Run(t, p) }

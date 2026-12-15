// Copyright 2026 Fixture Authors.

// This oracle owns owned.go#Do.
//
//	owned.Do() // → 1
//
//	owned.Do() + owned.Do() // → 2
package owned_test

import (
	"context"
	"fixture/law-block"
	"github.com/chrisprijic/goracle"
)

var p = goracle.Property[int, goracle.Trace]{
	ID: "p", Law: goracle.Law{Statement: "one"}, Owns: []string{"owned.go#Do"},
	Histories: goracle.Enumerated[int]{Cases: []int{0}},
	Model:     func(int, goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "do", Value: 1}} },
	Driver:    func(_ context.Context, _ int, observe goracle.Observe) error { observe("do", owned.Do()); return nil }, Check: goracle.Exact[int],
}

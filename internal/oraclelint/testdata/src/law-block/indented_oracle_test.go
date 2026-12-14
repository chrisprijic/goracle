// Copyright 2026 Fixture Authors.

// This oracle owns owned.go#Do.
//
//	owned.Do() // → 1
//
//	owned.Do() + owned.Do() // → 2
package owned_test

import (
	"fixture/law-block"
	"github.com/chrisprijic/goracle"
)

var p = goracle.Property[int, int]{
	ID: "p", Law: goracle.Law{Name: "one"}, Owns: []string{"owned.go#Do"},
	Histories: goracle.EnumeratedHistories[int]{Enumerated: []int{0}},
	Model:     func(int) goracle.Trace[int] { return goracle.Trace[int]{{Checkpoint: "do", Value: 1}} },
	Driver:    func(_ int, r *goracle.Recorder[int]) error { r.Observe("do", owned.Do()); return nil },
}

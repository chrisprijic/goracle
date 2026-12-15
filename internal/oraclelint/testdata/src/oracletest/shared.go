// Shared owns oracletest.go#RegisterOwn.
//
//	oracletest.RegisterOwn(t) // → one subtest named own
package oracletest

import (
	"context"

	"github.com/chrisprijic/goracle"
)

// Shared is a property other packages register.
var Shared = goracle.Property[int, goracle.Trace]{
	ID: "shared", Law: goracle.Law{Statement: "identity"}, Owns: []string{"oracletest.go#RegisterOwn"},
	Histories: goracle.Enumerated[int]{Cases: []int{0}},
	Model:     func(n int, _ goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "n", Value: n}} },
	Driver:    func(_ context.Context, n int, observe goracle.Observe) error { observe("n", n); return nil },
	Check:     goracle.Exact[int],
}

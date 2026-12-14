// Shared owns oracletest.go#RegisterOwn.
//
//	oracletest.RegisterOwn(t) // → one subtest named own
package oracletest

import "github.com/chrisprijic/goracle"

// Shared is a property other packages register.
var Shared = goracle.Property[int, int]{
	ID: "shared", Law: goracle.Law{Name: "identity"}, Owns: []string{"oracletest.go#RegisterOwn"},
	Cases:  []goracle.Case[int]{{Name: "zero"}},
	Model:  func(n int) goracle.Trace[int] { return goracle.Trace[int]{{Checkpoint: "n", Value: n}} },
	Driver: func(n int, r *goracle.Recorder[int]) error { r.Observe("n", n); return nil },
}

// This oracle owns owned.go#Do.
//
// ```go
// owned.Do()                           // → 1
// assert.Equal(t, owned.Do(), 1)       // → passes
// if owned.Do() != 1 { t.Errorf("x") } // → nothing
// observe("do", owned.Do())            // → recorded
// goracle.Exact(got, want)             // → nil
// fmt.Println("// → not a split")      // → prints
// passes := owned.Do() == 1            // → true
// ```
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

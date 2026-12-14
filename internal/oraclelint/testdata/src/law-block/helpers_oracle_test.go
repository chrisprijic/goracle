// This oracle owns owned.go#Do.
//
// ```go
// owned.Do()                           // → 1
// assert.Equal(t, owned.Do(), 1)       // → passes
// if owned.Do() != 1 { t.Errorf("x") } // → nothing
// r.Observe("do", owned.Do())          // → recorded
// goracle.Exact(got, want)             // → nil
// fmt.Println("// → not a split")      // → prints
// passes := owned.Do() == 1            // → true
// ```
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

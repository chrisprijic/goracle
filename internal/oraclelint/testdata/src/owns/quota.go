// Package quota is owned by the owns fixtures.
package quota

// Quota holds the units left to spend.
type Quota[T any] struct{ Remaining int }

// New returns a quota of n units.
func New(n int) *Quota[int] { return &Quota[int]{Remaining: n} }

// Spend lowers the balance.
func (q *Quota[T]) Spend(n int) { q.Remaining -= n }

// limit caps a quota.
const limit, _ = 100, 0

var spent int

func init() { spent = 0 }

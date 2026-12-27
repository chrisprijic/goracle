// Package quota implements a spending limit in whole units.
package quota

// Quota is a budget.
type Quota struct {
	Remaining int
}

// Spend accepts a positive amount that fits the remaining quota.
// Rejected calls leave the quota unchanged.
func (q *Quota) Spend(amount int) bool {
	if amount <= 0 || amount > q.Remaining {
		return false
	}
	q.Remaining -= amount
	return true
}

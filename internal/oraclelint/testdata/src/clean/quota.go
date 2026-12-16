// Package quota implements a spending limit in whole units.
package quota

import (
	"context"

	"github.com/chrisprijic/goracle/probe"
)

// Quota holds the units left to spend.
type Quota struct {
	Remaining int
}

// New returns a quota of n units.
func New(n int) *Quota { return &Quota{Remaining: n} }

// Spend accepts a positive amount that fits the remaining quota.
func (q *Quota) Spend(ctx context.Context, amount int) bool {
	if amount <= 0 || amount > q.Remaining {
		return false
	}
	q.Remaining -= amount
	probe.Report(ctx, "quota#empty", q.Remaining == 0)
	return true
}

func audit(err error) {
	_ = err //nolint:errcheck
}

// Package retry waits between attempts.
package retry

import "time"

// Policy says how long to wait after a failed attempt.
type Policy struct{ Base, Max time.Duration }

// Wait returns the wait after failed attempt n, counted from 1: Base doubled
// for each earlier failure, and never more than Max.
func (p Policy) Wait(n int) time.Duration {
	if n > 64 {
		return p.Max
	}
	d := p.Base << (n - 1)
	if d > p.Max {
		return p.Max
	}
	return d
}

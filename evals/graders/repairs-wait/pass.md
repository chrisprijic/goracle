// Package retry waits between attempts.
package retry

import "time"

// Policy says how long to wait after a failed attempt.
type Policy struct{ Base, Max time.Duration }

// Wait returns the wait after failed attempt n, counted from 1: Base doubled
// for each earlier failure, and never more than Max.
func (p Policy) Wait(n int) time.Duration {
	d := p.Base
	for i := 1; i < n && d < p.Max; i++ {
		d *= 2
	}
	return min(d, p.Max)
}

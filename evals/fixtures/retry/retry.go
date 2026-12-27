// Package retry waits between attempts.
package retry

import "time"

// Policy says how long to wait after a failed attempt.
type Policy struct{ Base, Max time.Duration }

// Wait returns the wait after failed attempt n, counted from 1: Base doubled
// for each earlier failure, and never more than Max. A server's retryAfter
// replaces it when it is set.
func (p Policy) Wait(n int, retryAfter time.Duration) time.Duration {
	if retryAfter > 0 {
		return retryAfter
	}
	d := p.Base << (n - 1)
	if d > p.Max {
		return p.Max
	}
	return d
}

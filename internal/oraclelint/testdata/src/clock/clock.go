// Package clock reads the wall clock for the pure-model fixtures.
package clock

import "time"

// Stamp returns the current Unix time.
func Stamp() int64 { return time.Now().Unix() }

// Fixed returns a constant time.
func Fixed() int64 { return 0 }

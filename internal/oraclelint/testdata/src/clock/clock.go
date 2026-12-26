// Package clock reads the wall clock for the pure-model fixtures.
package clock

import (
	"time"

	"github.com/chrisprijic/goracle/gen"
)

// Stamp returns the current Unix time.
func Stamp() int64 { return time.Now().Unix() }

// Fixed returns a constant time.
func Fixed() int64 { return 0 }

// Noisy adds the wall clock to what the seed draws.
var Noisy = gen.Map(gen.Integer(0, 9), func(n int) int { return n + int(Stamp()%2) })

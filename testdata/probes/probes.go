package probes

import (
	"context"
	"fmt"
	"sync/atomic"

	"github.com/chrisprijic/goracle/probe"
)

var calls atomic.Int64

// Size reports whether x is big, and every other call reaches the probe of
// a shared package that another oracle binds, as a retry over a network
// does.
func Size(ctx context.Context, x int) int {
	if calls.Add(1)%2 == 0 {
		probe.Report(ctx, "shared#retry", true)
	}
	probe.Report(ctx, "probes#big", x > 5)
	return x
}

// Guarded is Size behind a recover, as a server's handler recovers from
// every panic of its work.
func Guarded(ctx context.Context, x int) int {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println("production recovered:", r)
		}
	}()
	return Size(ctx, x)
}

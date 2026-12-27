//go:build !goracle_noprobe

// Package probe is the only goracle package production code imports. A
// state probe marks where production decides whether it enters a declared
// state (upstream: globalThis.__oracleProbe?.(name, condition)):
//
//	present := low < len(values) && values[low] == x
//	probe.Report(ctx, "search#found", present)
//
// Outside an oracle history Report does nothing and costs one context
// lookup, and for a probe that the running property's states do not bind
// it does nothing either. Building with -tags goracle_noprobe replaces it
// with an empty function the compiler inlines away. Unlike upstream's
// guard, Go still evaluates the arguments, so they must be pure. A test
// that relies on probes fails its probe controls under the tag. The
// package imports context and goracle/internal/probehook, which imports
// only context.
package probe

import (
	"context"

	"github.com/chrisprijic/goracle/internal/probehook"
)

// Report records that production reached the probe name, written
// "package#name", and whether it entered the probe's state. The runner
// collects a history's calls of the probes its property binds, ignores any
// other, such as one in a shared package that another oracle binds, and
// shows none to the model or the check. Report is safe for concurrent use.
// A bound call after its history's driver returned fails the property's test,
// or the one that called Run once the property has ended, with the call's
// stack, because every call must belong to one history, and production goes
// on. Once both have ended nothing can fail them, so the call ends the
// process, whatever production recovers. When the unit timed out the call is
// ignored.
func Report(ctx context.Context, name string, entered bool) {
	if record := probehook.From(ctx); record != nil {
		record(name, entered)
	}
}

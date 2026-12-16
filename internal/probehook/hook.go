// Package probehook carries a history's probe recorder in a context, so
// package probe reaches the runner without importing it. It imports only
// context.
package probehook

import "context"

type key struct{}

// With returns a context carrying record, the only recorder for one driver
// run. record owns its synchronization.
func With(ctx context.Context, record func(name string, entered bool)) context.Context {
	return context.WithValue(ctx, key{}, record)
}

// From returns the recorder ctx carries, or nil outside a history.
func From(ctx context.Context) func(name string, entered bool) {
	record, _ := ctx.Value(key{}).(func(string, bool))
	return record
}

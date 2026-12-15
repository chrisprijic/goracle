// Package ports holds the Go halves of the scenarios recorded in
// ../upstream, one test per scenario named Test_<id>. TestUpstream runs this
// package in a child go test and compares each unit with the recording.
package ports

import (
	"context"

	goracle "github.com/chrisprijic/goracle/next"
)

var law = goracle.Law{Statement: "s", Authority: "a", Limits: "x"}

var owns = []string{"x.go"}

// seeds is 1 to n.
func seeds(n int) []uint64 {
	s := make([]uint64, n)
	for i := range s {
		s[i] = uint64(i + 1)
	}
	return s
}

// lastEquals is law l at checkpoint a: the last observation equals the owed
// value.
func lastEquals[P any](_ P, tr goracle.Trace, expected any) *goracle.Violation {
	var last any
	if len(tr) > 0 {
		last = tr[len(tr)-1].Value
	}
	return goracle.Differs("a", "l", last, expected)
}

func pass[P, E any](P, goracle.Trace, E) *goracle.Violation { return nil }

// observeA records value at checkpoint a.
func observeA[P any](value any) goracle.Driver[P] {
	return func(_ context.Context, _ P, observe goracle.Observe) error {
		observe("a", value)
		return nil
	}
}

// plusOne adds one to every value of a trace of ints.
func plusOne[P any](tr goracle.Trace, _ P) (goracle.Trace, bool) {
	for i := range tr {
		tr[i].Value = tr[i].Value.(int) + 1
	}
	return tr, true
}

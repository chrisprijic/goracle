package goracle

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/chrisprijic/goracle/gen"
)

// clockBudget is the time that a pretend test's controlled clock may pass.
const clockBudget = time.Second

// spins are works on the clock that never go quiet, until ctx ends or later.
var spins = map[string]func(ctx context.Context){
	"it waits for its context": func(ctx context.Context) { <-ctx.Done() },
	"it sleeps too long":       func(context.Context) { time.Sleep(clockBudget) },
	"it ticks": func(ctx context.Context) {
		tick := time.NewTicker(clockBudget / 10)
		defer tick.Stop()
		for ctx.Err() == nil {
			<-tick.C
		}
	},
}

var anyClock = gen.ConstantFrom(slices.Sorted(maps.Keys(spins))...)

// stopped is what stops a clean run before it is judged: "driver", "the clock"
// or nothing.
func (p pretendProperty) stopped(events []event) (by string) {
	for _, e := range events {
		switch {
		case e == driverFails:
			return "driver"
		case e == stopsEarly:
			return by
		case e == spinsClock && p.Clock != "":
			by = "the clock"
		}
	}
	return by
}

// fail is how the driver fails. On a clock, synctest ends the process when a
// test's goroutine ends without t.FailNow.
func (p pretendProperty) fail() error {
	if p.Clock != "" && p.Fails == "it ends its goroutine" {
		return errDriver
	}
	return driverFailures[p.Fails]()
}

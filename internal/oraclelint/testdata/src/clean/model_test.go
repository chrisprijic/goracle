package quota_test

import (
	"context"
	"testing"
	"time"

	"fixture/clean"
	"github.com/chrisprijic/goracle"
)

// predict totals accepted requests from one caller with ten units.
func predict(amounts history, _ goracle.Trace) goracle.Trace {
	var want goracle.Trace
	spent := 0
	for _, amount := range amounts {
		ok := accepts(spent, amount)
		if ok {
			spent += amount
		}
		want = append(want, goracle.Observation{Checkpoint: "spend", Value: result{ok, 10 - spent}})
	}
	return want
}

func accepts(spent, amount int) bool { return amount > 0 && spent+amount <= 10 }

// drive may read the clock: the driver is not restricted.
func drive(ctx context.Context, amounts history, observe goracle.Observe) error {
	started := time.Now()
	q := quota.New(10)
	for _, amount := range amounts {
		ok := q.Spend(ctx, amount)
		observe("spend", result{ok, q.Remaining})
	}
	_ = time.Since(started)
	return nil
}

func registerAll(t *testing.T) {
	t.Helper()
	goracle.Run(t, spending)
}

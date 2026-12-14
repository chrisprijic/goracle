package quota_test

import (
	"testing"
	"time"

	"fixture/clean"
	"github.com/chrisprijic/goracle"
)

// predict totals accepted requests from one caller with ten units.
func predict(amounts history) goracle.Trace[result] {
	var want goracle.Trace[result]
	spent := 0
	for _, amount := range amounts {
		ok := accepts(spent, amount)
		if ok {
			spent += amount
		}
		want = append(want, goracle.Observation[result]{Checkpoint: "spend", Value: result{ok, 10 - spent}})
	}
	return want
}

func accepts(spent, amount int) bool { return amount > 0 && spent+amount <= 10 }

// drive may read the clock: the driver is not restricted.
func drive(amounts history, r *goracle.Recorder[result]) error {
	started := time.Now()
	q := quota.New(10)
	for _, amount := range amounts {
		ok := q.Spend(r.Context(), amount)
		r.Observe("spend", result{ok, q.Remaining})
	}
	_ = time.Since(started)
	return nil
}

func registerAll(t *testing.T) {
	t.Helper()
	spending.Run(t)
}

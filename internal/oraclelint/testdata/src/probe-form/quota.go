// Package quota calls state probes in every form the rule judges.
package quota

import (
	"context"
	"net/http"

	"github.com/chrisprijic/goracle"
	o "github.com/chrisprijic/goracle"
)

type point struct{ x int }

func probes(ctx context.Context, r *http.Request, items []int, ch chan bool, n int) {
	goracle.Probe(ctx, "quota#empty", n == 0)
	goracle.Probe(ctx, `quota#raw-name.v2`, len(items) > 3)
	o.Probe(r.Context(), "quota#aliased", contains(items, n))
	goracle.Probe(context.Background(), "quota#background", true)
	goracle.Probe(context.TODO(), "quota#todo", true)
	goracle.Probe(ctx, "Quota#upper", true)
	goracle.Probe(ctx, "quota", true)
	goracle.Probe(ctx, name, true)
	goracle.Probe(ctx, "quota#closure", func() bool { return n > 0 }())
	goracle.Probe(ctx, "quota#receive", <-ch)
	goracle.Probe(ctx, "quota#make", len(make([]int, n)) > 0)
	goracle.Probe(ctx, "quota#alloc", &point{n} != nil)
	goracle.Probe(ctx, "quota#two")
	goracle.Probe([]any{ctx, "quota#spread", true}...)
	go goracle.Probe(ctx, "quota#go", true)
	defer goracle.Probe(ctx, "quota#defer", true)
	probe := goracle.Probe
	probe(ctx, "quota#value", true)
}

const name = "quota#constant"

func contains(items []int, n int) bool {
	for _, item := range items {
		if item == n {
			return true
		}
	}
	return false
}

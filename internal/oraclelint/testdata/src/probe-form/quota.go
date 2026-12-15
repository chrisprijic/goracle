// Package quota calls state probes in every form the rule judges.
package quota

import (
	"context"
	"net/http"

	"github.com/chrisprijic/goracle/probe"
	o "github.com/chrisprijic/goracle/probe"
)

type point struct{ x int }

func probes(ctx context.Context, r *http.Request, items []int, ch chan bool, n int) {
	probe.Report(ctx, "quota#empty", n == 0)
	probe.Report(ctx, `quota#raw-name.v2`, len(items) > 3)
	o.Report(r.Context(), "quota#aliased", contains(items, n))
	probe.Report(context.Background(), "quota#background", true)
	probe.Report(context.TODO(), "quota#todo", true)
	probe.Report(ctx, "Quota#upper", true)
	probe.Report(ctx, "quota", true)
	probe.Report(ctx, name, true)
	probe.Report(ctx, "quota#closure", func() bool { return n > 0 }())
	probe.Report(ctx, "quota#receive", <-ch)
	probe.Report(ctx, "quota#make", len(make([]int, n)) > 0)
	probe.Report(ctx, "quota#alloc", &point{n} != nil)
	probe.Report(ctx, "quota#two")
	probe.Report([]any{ctx, "quota#spread", true}...)
	go probe.Report(ctx, "quota#go", true)
	defer probe.Report(ctx, "quota#defer", true)
	report := probe.Report
	report(ctx, "quota#value", true)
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

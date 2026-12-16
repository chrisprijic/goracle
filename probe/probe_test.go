//go:build !goracle_noprobe

package probe_test

import (
	"context"
	"maps"
	"strconv"
	"sync"
	"testing"

	"github.com/chrisprijic/goracle/internal/probehook"
	"github.com/chrisprijic/goracle/probe"
)

type call struct {
	name    string
	entered bool
}

func TestReportOutsideAHistoryDoesNothing(t *testing.T) {
	type other struct{}
	ctx := context.WithValue(context.Background(), other{}, func(string, bool) {
		t.Error("Report called a recorder that probehook did not install")
	})
	probe.Report(ctx, "search#found", true)
	probe.Report(context.Background(), "search#found", false)
}

func TestReportReachesTheHookFromEveryGoroutine(t *testing.T) {
	const workers, each = 8, 100
	var mu sync.Mutex
	got := map[call]int{}
	ctx := probehook.With(context.Background(), func(name string, entered bool) {
		mu.Lock()
		defer mu.Unlock()
		got[call{name, entered}]++
	})
	type worker struct{}
	want := map[call]int{}
	var wg sync.WaitGroup
	for w := range workers {
		name := "pool#" + strconv.Itoa(w)
		want[call{name, true}], want[call{name, false}] = each/2, each/2
		wg.Go(func() {
			// A context derived inside production still carries the hook.
			ctx := context.WithValue(ctx, worker{}, w)
			for i := range each {
				probe.Report(ctx, name, i%2 == 0)
			}
		})
	}
	wg.Wait()
	if !maps.Equal(got, want) {
		t.Errorf("recorded %v, want %v", got, want)
	}
}

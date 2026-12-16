// Package evidence holds units that pass, violate, crash, time out and
// pass their work limit, for the runner's own tests to read their
// evidence records in a child go test.
package evidence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
	"github.com/chrisprijic/goracle/route"
	"github.com/chrisprijic/goracle/site"
)

var outcomes = []string{"pass", "violate", "crash", "slow", "work"}

// A package-level initializer reaches the site "startup" before any unit
// starts, so no unit's hits hold it.
var _ = site.Active("startup")

// driver does what its history names. It reaches the site "hit" first.
func driver(ctx context.Context, h string, observe goracle.Observe) error {
	site.Active("hit")
	switch h {
	case "violate":
		h = "wrong"
	case "crash":
		panic("production crashed")
	case "slow":
		<-ctx.Done()
	case "work":
		for range 1000 {
			site.Tick(false)
		}
	}
	observe("out", h)
	return nil
}

func property(id string, histories goracle.Histories[string]) goracle.Property[string, goracle.Trace] {
	return goracle.Property[string, goracle.Trace]{
		ID: id, Law: goracle.Law{Statement: "s", Authority: "a", Limits: "l"}, Owns: []string{"x.go"},
		Work:      goracle.Work{Ratio: 1.5},
		Histories: histories,
		Label:     func(h string) string { return h },
		Model:     func(h string, _ goracle.Trace) goracle.Trace { return goracle.Trace{{Checkpoint: "out", Value: h}} },
		Driver:    driver,
		Check:     goracle.Exact[string],
		Timeout:   200 * time.Millisecond,
	}
}

func TestEvidence(t *testing.T) {
	var fixed []goracle.FixedHistory[string]
	for _, h := range outcomes {
		fixed = append(fixed, goracle.FixedHistory[string]{Name: h, History: h})
	}
	// Draws are always "pass", and every outcome can be taken back.
	drawn := gen.Custom(func(*rand.Rand) string { return "pass" },
		func(string) iter.Seq[string] { return func(func(string) bool) {} },
		func(h string) bool { return slices.Contains(outcomes, h) })
	goracle.Run(t,
		property("cases", goracle.Enumerated[string]{Cases: outcomes}),
		property("drawn", goracle.Generated[string]{Arbitrary: drawn, Runs: 3, FixedSeeds: []uint64{3}, Fixed: fixed}),
	)
}

// A goroutine the driver starts passes the work limit, and its panic,
// which nothing recovers, ends the process before the unit writes its
// record. The active record names the unit and the cut.
func TestLeftBehind(t *testing.T) {
	p := property("left", goracle.Enumerated[string]{Cases: []string{"pass"}})
	p.Driver = func(_ context.Context, h string, observe goracle.Observe) error {
		go func() {
			for {
				site.Tick(false)
			}
		}()
		observe("out", h)
		time.Sleep(time.Second)
		return nil
	}
	goracle.Run(t, p)
}

// The draw passes the work limit, and its shrink would not. Every tick
// after a cut is cut too, so the unit keeps the history that passed the
// limit, and its Replay line selects that history.
func TestCutHistory(t *testing.T) {
	spins := gen.Custom(func(*rand.Rand) string { return "work" },
		func(h string) iter.Seq[string] { return slices.Values(map[string][]string{"work": {"pass"}}[h]) },
		func(h string) bool { return slices.Contains(outcomes, h) })
	p := property("spins", goracle.Generated[string]{Arbitrary: spins, Runs: 1, FixedSeeds: []uint64{3}})
	p.Driver = func(ctx context.Context, h string, observe goracle.Observe) error {
		site.Tick(false)
		return driver(ctx, h, observe)
	}
	goracle.Run(t, p)
}

// A cut after the unit's deadline is its timeout, and a cut in time stays
// a cut when the unit then runs past its deadline. A cut on a controlled
// clock goes by the wall clock too, whatever virtual time says, and the
// units after it still run. A controlled clock that deadlocks, as one does
// when its callback blocks or leaves a goroutine blocked, is no progress, also
// behind the driver's own error, unless the driver recorded a broken law
// first or the model panics on the trace the deadlock cut short. One that
// observes something past its budget first is cut at the budget.
func TestEnds(t *testing.T) {
	p := property("ends", goracle.Enumerated[string]{Cases: []string{"clock", "late clock", "late", "cut", "deadlock", "blocked", "late write", "violate", "model"}})
	p.Timeout = 50 * time.Millisecond
	p.Model = func(h string, _ goracle.Trace) goracle.Trace {
		if h == "model" {
			panic("the model needs the whole trace")
		}
		return goracle.Trace{{Checkpoint: "out", Value: h}}
	}
	p.Driver = func(ctx context.Context, h string, observe goracle.Observe) error {
		switch h {
		case "clock", "late clock":
			if h == "late clock" {
				<-ctx.Done()
			}
			years := 40 * 365 * 24 * time.Hour
			return goracle.UseClock(ctx, goracle.ClockOptions{MaxTime: 2 * years}, func(context.Context) error {
				time.Sleep(years)
				for {
					site.Tick(false)
				}
			})
		case "late":
			<-ctx.Done()
			for {
				site.Tick(false)
			}
		case "cut":
			func() {
				defer func() { recover() }()
				for {
					site.Tick(false)
				}
			}()
			<-ctx.Done()
		case "blocked", "late write":
			return goracle.UseClock(ctx, goracle.ClockOptions{}, func(context.Context) error {
				if h == "late write" {
					time.Sleep(2 * time.Hour)
					observe("out", "wrong")
				}
				<-make(chan struct{})
				return nil
			})
		case "deadlock", "violate", "model":
			if h == "violate" {
				observe("out", "wrong")
			}
			err := goracle.UseClock(ctx, goracle.ClockOptions{}, func(context.Context) error {
				go func() { <-make(chan struct{}) }()
				return nil
			})
			return fmt.Errorf("the clock stopped: %w", err)
		}
		observe("out", h)
		return nil
	}
	goracle.Run(t, p)
}

// The draw deadlocks, and its shrink returns an error of another kind, so
// the unit keeps the deadlock.
func TestDeadlockHistory(t *testing.T) {
	stuck := gen.Custom(func(*rand.Rand) string { return "work" },
		func(h string) iter.Seq[string] { return slices.Values(map[string][]string{"work": {"pass"}}[h]) },
		func(h string) bool { return slices.Contains(outcomes, h) })
	p := property("stuck", goracle.Generated[string]{Arbitrary: stuck, Runs: 1})
	p.Driver = func(ctx context.Context, h string, _ goracle.Observe) error {
		if h == "pass" {
			return errors.New("nothing to do")
		}
		return goracle.UseClock(ctx, goracle.ClockOptions{}, func(context.Context) error {
			<-make(chan struct{})
			return nil
		})
	}
	goracle.Run(t, p)
}

// The driver returns the error of another property that breaks its law
// and then deadlocks on a controlled clock. So the unit fails as a crash,
// never with that property's law or its deadlock, and so does a custom
// unit whose campaign fails with that error. A campaign's own clock is a
// ClockTest, inside a history or around the campaign, and its deadlock is
// no progress on the route of the history that met it. A deadlock that
// only cleanup joins to a failed read is none.
func TestNested(t *testing.T) {
	stall := func(context.Context) error {
		go func() { <-make(chan struct{}) }()
		return nil
	}
	inner := property("inner", goracle.Enumerated[string]{Cases: []string{"violate"}})
	inner.Driver = func(ctx context.Context, _ string, observe goracle.Observe) error {
		observe("out", "wrong")
		return goracle.UseClock(ctx, goracle.ClockOptions{}, stall)
	}
	outer := property("outer", goracle.Enumerated[string]{Cases: []string{"violate"}})
	outer.Driver = func(_ context.Context, h string, _ goracle.Observe) error { return inner.RunOne(t, h) }
	campaign := func(body func() error) func(context.Context, *goracle.Campaign) error {
		return func(_ context.Context, c *goracle.Campaign) error {
			c.RegisterRoute(route.FixedSeed)
			c.Run("violate", nil, body)
			c.RegisterRoute(route.RandomSeed)
			c.Run("pass", nil, func() error { return nil })
			return nil
		}
	}
	clock := func() error { return goracle.ClockTest(t, goracle.ClockOptions{}, stall) }
	goracle.Run(t, outer, goracle.Custom{ID: "custom", Owns: []string{"x.go"}, Units: []goracle.CustomUnit{
		{Name: "nested", Run: campaign(func() error { return inner.RunOne(t, "violate") })},
		{Name: "clock", Run: campaign(clock)},
		{Name: "around", Run: func(_ context.Context, c *goracle.Campaign) error {
			return goracle.ClockTest(t, goracle.ClockOptions{}, func(ctx context.Context) error {
				c.Run("violate", nil, func() error { return stall(ctx) })
				return nil
			})
		}},
		{Name: "cleanup", Run: campaign(func() error {
			return fmt.Errorf("batch: %w", errors.Join(errors.New("read failed"), clock()))
		})},
	}})
}

// Each custom unit registers a route, then runs a history whose body
// registers the other route and works until the work limit cuts it. The
// cut counts on the route the history started on, also when its
// description or a finished sibling's runner registered the other. Work
// after a history counts on the route that history registered.
func TestRoutes(t *testing.T) {
	spin := func() error {
		for {
			site.Tick(false)
		}
	}
	pass := func() error { return nil }
	spins := func(first, then route.Route) goracle.CustomUnit {
		return goracle.CustomUnit{Name: string(first), Run: func(_ context.Context, c *goracle.Campaign) error {
			c.RegisterRoute(first)
			c.Run(1, nil, func() error {
				c.RegisterRoute(then)
				return spin()
			})
			return nil
		}}
	}
	goracle.Run(t, goracle.Custom{ID: "routes", Owns: []string{"x.go"}, Units: []goracle.CustomUnit{
		spins(route.FixedSeed, route.RandomSeed),
		spins(route.RandomSeed, route.FixedSeed),
		{Name: "describe", Run: func(_ context.Context, c *goracle.Campaign) error {
			c.RegisterRoute(route.FixedSeed)
			c.Run(1, func(any) string { c.RegisterRoute(route.RandomSeed); return "1" }, spin)
			return nil
		}},
		{Name: "sibling", Run: func(_ context.Context, c *goracle.Campaign) error {
			c.RegisterRoute(route.FixedSeed)
			c.Run(1, nil, func() error {
				done := make(chan bool)
				go func() { done <- c.Run(2, nil, pass) }()
				<-done
				c.RegisterRoute(route.RandomSeed)
				return spin()
			})
			return nil
		}},
		{Name: "between", Run: func(_ context.Context, c *goracle.Campaign) error {
			c.RegisterRoute(route.RandomSeed)
			c.Run(1, nil, func() error { c.RegisterRoute(route.FixedSeed); return nil })
			return spin()
		}},
	}})
}

// Its draws are "pass" and "violate", which shrinks to "pass".
func TestWitness(t *testing.T) {
	goracle.Run(t, property("both", goracle.Generated[string]{
		Arbitrary: gen.ConstantFrom("pass", "violate"), Runs: 10, FixedSeeds: []uint64{2},
		Fixed: []goracle.FixedHistory[string]{{Name: "violate", History: "violate"}},
	}))
}

// Two goroutines start units at once. Each driver finds the active record
// naming its own unit before and after it waits long enough for the other
// goroutine to try to start one, so no unit replaces another's record.
func TestConcurrent(t *testing.T) {
	var wg sync.WaitGroup
	for _, id := range []string{"first", "second"} {
		own := func() error {
			b, err := os.ReadFile(filepath.Join(os.Getenv("GORACLE_EVIDENCE_DIR"), "active.json"))
			var active struct{ Test string }
			if err == nil {
				err = json.Unmarshal(b, &active)
			}
			if err == nil && !strings.HasPrefix(active.Test, t.Name()+"/"+id+"/") {
				err = fmt.Errorf("the active record names %s", active.Test)
			}
			return err
		}
		p := property(id, goracle.Enumerated[string]{Cases: []string{"pass"}})
		p.Timeout = time.Minute
		p.Driver = func(_ context.Context, h string, observe goracle.Observe) error {
			if err := own(); err != nil {
				return err
			}
			time.Sleep(200 * time.Millisecond)
			if err := own(); err != nil {
				return err
			}
			observe("out", h)
			return nil
		}
		wg.Go(func() { goracle.Run(t, p) })
	}
	wg.Wait()
}

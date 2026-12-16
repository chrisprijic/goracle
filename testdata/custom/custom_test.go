// Package custom holds custom campaigns whose failure fidelity the
// runner's own tests check.
package custom

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/route"
)

// sequence fails under law a, then under law b, passes, then fails under
// law a again, with the histories 1 to 4. It returns the first report.
func sequence(c *goracle.Campaign) (first error) {
	for i, law := range []string{"a", "b", "", "a"} {
		err := c.Run(i+1, nil, func() error {
			return goracle.AtCheckpoint(law, "x", func() error {
				if law == "" {
					return nil
				}
				return errors.New("differs")
			})
		})
		if first == nil {
			first = err
		}
	}
	return first
}

func TestFidelity(t *testing.T) {
	goracle.Run(t, goracle.Custom{
		ID:   "fidelity",
		Law:  goracle.Law{Statement: "s", Authority: "the spec", Limits: "x"},
		Owns: []string{"x.go"},
		Units: []goracle.CustomUnit{
			{Name: "returns nil", Run: func(_ context.Context, c *goracle.Campaign) error {
				sequence(c)
				return nil
			}},
			{Name: "wraps the first report", Run: func(_ context.Context, c *goracle.Campaign) error {
				return fmt.Errorf("foreign: %w", sequence(c))
			}},
			{Name: "describe panics", Run: func(_ context.Context, c *goracle.Campaign) error {
				err := c.Run(1, func(any) string { panic("no description") }, func() error { return errors.New("never runs") })
				if p, ok := errors.AsType[*goracle.PanicError](err); !ok || p.Phase != "describe" {
					return fmt.Errorf("describe's panic returned %v", err)
				}
				return c.Run(2, nil, func() error { return nil })
			}},
			{Name: "fatal", Run: func(_ context.Context, c *goracle.Campaign) error {
				if err := sequence(c); err != nil {
					t.Fatal(err)
				}
				return nil
			}},
			{Name: "edits its report", Run: func(_ context.Context, c *goracle.Campaign) error {
				err := c.Run(1, nil, func() error {
					return goracle.AtCheckpoint("a", "x", func() error { return errors.New("differs") })
				})
				if m, ok := errors.AsType[*goracle.CheckpointFailure](err); ok {
					m.Law = "edited"
				}
				return nil
			}},
			{Name: "comparison panics", Run: func(_ context.Context, c *goracle.Campaign) error {
				return c.Run(1, nil, func() error {
					return goracle.AtCheckpoint("a", "x", func() error { panic("compared nothing") })
				})
			}},
		},
	})
}

// TestTimeout's units wait for their context, which their Timeout
// cancels. One waits before a history, one in the body of its second,
// after its first failed under a plan, and one in a body on a controlled
// clock, whose time the Timeout does not read.
func TestTimeout(t *testing.T) {
	goracle.Run(t, goracle.Custom{
		ID:      "timeout",
		Owns:    []string{"x.go"},
		Timeout: 50 * time.Millisecond,
		Units: []goracle.CustomUnit{
			{Name: "waits", Run: func(ctx context.Context, c *goracle.Campaign) error {
				<-ctx.Done()
				return c.Run(1, nil, func() error { return errors.New("never runs") })
			}},
			{Name: "shrinks", Run: func(ctx context.Context, c *goracle.Campaign) error {
				if _, err := c.Parameters(1); err != nil {
					return err
				}
				c.Run(1, nil, func() error { return errors.New("found") })
				return c.Run(2, nil, func() error {
					<-ctx.Done()
					return errors.New("found")
				})
			}},
			{Name: "on a clock", Run: func(ctx context.Context, c *goracle.Campaign) error {
				return goracle.ClockTest(t, goracle.ClockOptions{}, func(context.Context) error {
					err := c.Run(1, nil, func() error { <-ctx.Done(); return errors.New("found late") })
					fmt.Println("late on a clock:", err)
					return err
				})
			}},
		},
	})
}

// TestBusy runs on one processor, which its history keeps busy until
// after the Timeout. So the unit's context is not cancelled yet when the
// history fails, and the failure still comes too late to keep.
func TestBusy(t *testing.T) {
	const timeout = 5 * time.Millisecond
	goracle.Run(t, goracle.Custom{
		ID:      "busy",
		Owns:    []string{"x.go"},
		Timeout: timeout,
		Units: []goracle.CustomUnit{{Name: "works", Run: func(_ context.Context, c *goracle.Campaign) error {
			start := time.Now()
			err := c.Run(1, nil, func() error {
				for time.Since(start) <= timeout {
				}
				return errors.New("found late")
			})
			fmt.Println("late on a busy processor:", err)
			return err
		}}},
	})
}

// plan prints the plans a unit builds and replays its selection: Parameters
// of 3 histories, the same with two examples, and a fresh plan for a path
// without a seed.
func plan(_ context.Context, c *goracle.Campaign) error {
	p, err := c.Parameters(3)
	if err != nil {
		return err
	}
	c.RegisterRoute(p.Route())
	with, err := goracle.WithFixedHistories(p, []int{1, 2})
	if err != nil {
		return err
	}
	fresh := c.RandomParameters(10, goracle.Replay{Property: "plans", Path: "0"})
	fmt.Printf("plan: %s, %d runs, path %q, %d with examples\n", p.Route(), p.Runs, p.Path, with.Runs)
	fmt.Printf("fresh: %s, %d runs, path %q, same seed %v\n", fresh.Route(), fresh.Runs, fresh.Path, *fresh.Seed == *p.Seed)
	c.Run(p.Path, nil, func() error { return nil })
	c.RecordReplay(p, 1, false)
	return nil
}

func TestPlans(t *testing.T) {
	goracle.Run(t, goracle.Custom{
		ID:   "plans",
		Law:  goracle.Law{Statement: "s", Authority: "the spec", Limits: "x"},
		Owns: []string{"x.go"},
		Units: []goracle.CustomUnit{
			{Name: "plan", Run: plan},
			{Name: "fault", Fault: "off", Run: func(ctx context.Context, c *goracle.Campaign) error {
				c.RegisterRoute(route.FixedSeed)
				return plan(ctx, c)
			}},
		},
	})
}

// drawZero runs p's histories, drawn from its seed, and fails on a
// history of 0, so it fails on about one seed in a hundred, such as
// 20261282.
func drawZero(c *goracle.Campaign, p route.Parameters) {
	r := rand.New(rand.NewPCG(*p.Seed, 0))
	for range p.Runs {
		h := r.IntN(100)
		c.Run(h, nil, func() error {
			if h == 0 {
				return errors.New("drew 0")
			}
			return nil
		})
	}
}

// TestSeeds draws from the seed of its Config and from a seed of its own.
func TestSeeds(t *testing.T) {
	goracle.Run(t, goracle.Custom{
		ID:   "seeds",
		Owns: []string{"x.go"},
		Units: []goracle.CustomUnit{
			{Name: "draws", Run: func(_ context.Context, c *goracle.Campaign) error {
				p, err := c.Parameters(1)
				if err == nil {
					drawZero(c, p)
				}
				return err
			}},
			{Name: "pinned", Run: func(_ context.Context, c *goracle.Campaign) error {
				seed := uint64(20261282)
				drawZero(c, c.RandomParameters(1, goracle.Replay{Seed: &seed}))
				return nil
			}},
		},
	})
}

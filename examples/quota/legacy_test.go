// A custom runner: a loop of its own draws and shrinks its histories, and
// goracle supplies selection, routing, replay and failure fidelity.
package quota_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/examples/quota"
)

var legacy = goracle.Custom{
	ID: "legacy-quota",
	Law: goracle.Law{
		Statement: "A single request against a fresh ten-unit quota is accepted exactly when it is positive and fits.",
		Authority: "Quota.Spend documentation",
		Limits:    "One request from -2 to 12.",
	},
	Owns: []string{"quota.go#Quota.Spend"},
	Units: []goracle.CustomUnit{{
		Name: "random seed: generated",
		Run:  runLegacy,
	}},
}

func TestLegacyQuota(t *testing.T) { goracle.Run(t, legacy) }

// spend runs production for one history, outside the comparison, so a
// production panic stays an unmarked failure instead of a mismatch.
func spend(amount int) (accepted bool, left int) {
	q := quota.Quota{Remaining: 10}
	return q.Spend(amount), q.Remaining
}

// check is one history: production, then the marked comparison, so a
// shrink that fails differently is not taken for a reproduction.
func check(amount int) error {
	accepted, left := spend(amount)
	return goracle.AtCheckpoint("budget", "spend", func() error {
		want := amount > 0 && amount <= 10
		if accepted != want {
			return fmt.Errorf("Spend(%d) = %v, want %v", amount, accepted, want)
		}
		if owed := 10 - amount; accepted && left != owed {
			return fmt.Errorf("Spend(%d) left %d, want %d", amount, left, owed)
		}
		return nil
	})
}

// runLegacy draws amounts from the plan's seed. Its path is the draw index,
// then ":0" per accepted shrink step, the only child towardZero has.
func runLegacy(_ context.Context, c *goracle.Campaign) error {
	p, err := c.Parameters(100)
	if err != nil {
		return err
	}
	c.RegisterRoute(p.Route())
	r := rand.New(rand.NewPCG(*p.Seed, 0))
	if p.Path != "" {
		// A path replay judges its one history once and never shrinks.
		draw, steps, err := parsePath(p.Path)
		if err != nil {
			return err
		}
		for range draw {
			r.IntN(15)
		}
		amount := r.IntN(15) - 2
		for range steps {
			if amount == 0 {
				return fmt.Errorf("legacy-quota: path %q steps past zero", p.Path)
			}
			amount = towardZero(amount)
		}
		failed := c.Run(amount, nil, func() error { return check(amount) }) != nil
		c.RecordReplay(p, 1, failed)
		return nil // a kept failure fails the unit
	}
	for i := range p.Runs {
		amount := r.IntN(15) - 2
		if c.Run(amount, nil, func() error { return check(amount) }) == nil {
			continue
		}
		// The shrinker steps toward zero. Campaign.Run keeps the first
		// fingerprint, so only a reproduction is accepted.
		steps := 0
		for amount != 0 {
			next := towardZero(amount)
			if c.Run(next, nil, func() error { return check(next) }) == nil {
				break
			}
			amount, steps = next, steps+1
		}
		// The runner prints the kept report after this error, which adds
		// the path only.
		return fmt.Errorf("legacy-quota: replay path %q at seed %d", strconv.Itoa(i)+strings.Repeat(":0", steps), *p.Seed)
	}
	return nil
}

// parsePath reads "i" or "i:0:...:0". Config already checked the numeric
// grammar, and the owner checks what the indices mean.
func parsePath(path string) (draw, steps int, err error) {
	parts := strings.Split(path, ":")
	if draw, err = strconv.Atoi(parts[0]); err != nil || draw < 0 {
		return 0, 0, fmt.Errorf("legacy-quota: path %q has no draw index", path)
	}
	for _, child := range parts[1:] {
		if child != "0" {
			return 0, 0, fmt.Errorf("legacy-quota: path %q names child %s, and each step has one child", path, child)
		}
	}
	return draw, len(parts) - 1, nil
}

func towardZero(n int) int {
	if n < 0 {
		return n + 1
	}
	return n - 1
}

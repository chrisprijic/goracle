// Package custom holds custom campaigns whose failure fidelity the
// runner's own tests check.
package custom

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/chrisprijic/goracle"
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
		},
	})
}

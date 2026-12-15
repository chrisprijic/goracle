package worker

import (
	"fmt"
	"testing"

	"github.com/chrisprijic/goracle"
)

// A custom campaign registers its route after its unit begins.
func TestLast(t *testing.T) {
	goracle.RunCampaign(t, "last", "pair", []string{"worker.go#Last"}, func(c *goracle.Campaign, _ goracle.RunConfig) error {
		c.Register(goracle.CaseRoute, 0)
		got := elsewhere(func() int { return Last([]int{2, 3}) })
		if err := c.Record(got); err != nil {
			return err
		}
		if got != 3 {
			return &goracle.Failure{Kind: goracle.LawViolation, Violation: goracle.Violation{Law: "last", Checkpoint: "last", Difference: fmt.Sprint(got)}}
		}
		return nil
	})
}

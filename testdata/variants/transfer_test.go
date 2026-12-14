package variants

import (
	"os"
	"testing"

	"github.com/chrisprijic/goracle"
)

type Deposit struct{ Amount int }
type operation interface{ value() int }

func (d Deposit) value() int { return d.Amount }

func TestTransfer(t *testing.T) {
	if os.Getenv("DISABLE_TRANSFER_TYPE") == "" {
		goracle.RegisterReplayType[Deposit]()
	}
	p := goracle.Property[[]operation, int]{
		ID: "transfer", Owns: []string{"ledger.go#Post"}, Law: goracle.Law{Name: "amount"},
		Cases: []goracle.Case[[]operation]{{Name: "deposit", History: []operation{Deposit{10}}}},
		Model: func(ops []operation) goracle.Trace[int] {
			return goracle.Trace[int]{{Checkpoint: "amount", Value: ops[0].value()}}
		},
		Driver: func(ops []operation, r *goracle.Recorder[int]) error {
			amount := Post(0, ops[0].value())
			if os.Getenv("BROKEN_TRANSFER") != "" {
				amount++
			}
			r.Observe("amount", amount)
			return nil
		},
	}
	p.Run(t)
}

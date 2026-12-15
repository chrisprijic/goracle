package goracle

import (
	"testing"

	"github.com/chrisprijic/goracle/internal/data"
)

// RunOne judges one history as a campaign would. It checks the property's
// structure only: the callbacks, the source's kind, probe-bound states
// paired with Predict, and the calibrations' shape. For an enumerated
// source it then checks that h is data; a generated source accepts any h,
// as its draws may be any value. A data h is copied, any other h is
// borrowed read-only. It resolves h, records the driver with probes
// available, ranks the outcome, repairs probe reach and checks declared
// states, all as one unit under the property's Timeout, which t names.
//
// It returns nil for a pass, a *ViolationError, or the framework error that
// decided. Past the Timeout it returns an error that wraps
// context.DeadlineExceeded, once the driver has returned. It has no source
// metadata, so it checks no Enters obligation. It registers no subtests,
// draws, builds, takes back and shrinks nothing, writes no evidence and
// earns no mutation credit. Regressions belong in Generated.Fixed, where
// replay and collection rules apply; RunOne serves external generators.
func (p ResolvedProperty[H, P, E]) RunOne(t *testing.T, h H) error {
	c, err := p.compile()
	if err != nil {
		return err
	}
	if err := p.differences(); err != nil {
		return err
	}
	s := sample[H]{value: h}
	if _, err := data.EncodeTyped(h); err == nil {
		s.data = true
	} else if c.cases != nil {
		return dataError("history", err)
	}
	return runUnit(p.ID, t.Name(), p.Timeout, func(u *unitState) error {
		_, err := c.decide(c.exec(u, s), s)
		return err
	})
}

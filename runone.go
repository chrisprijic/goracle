package goracle

import (
	"errors"
	"testing"

	"github.com/chrisprijic/goracle/internal/data"
)

// RunOne judges one history as a campaign would. It checks the property's
// structure only: the callbacks, the source's kind, probe-bound states
// paired with Predict, and the calibrations' shape. For an enumerated
// source it then checks that h is data. A generated source accepts an h
// the data domain rejects, as its draws may be any value, but not one past
// the codec's limits. A data h is copied, any other h is shared
// read-only. It resolves h, records the driver with probes
// available, ranks the outcome, repairs probe reach and checks declared
// states, all as one unit under the property's Timeout, which t names.
//
// It returns nil for a pass, a *ViolationError, or the framework error that
// decided. Past the Timeout it returns an error that wraps
// context.DeadlineExceeded, once the driver has returned, and names the
// history whose driver ran at the deadline. It has no source
// metadata, so it checks no Enters obligation. It registers no subtests,
// draws, builds, takes back and shrinks nothing, writes no evidence and
// earns no mutation credit. Regressions belong in Generated.Fixed, where
// replay and collection rules apply; RunOne serves external generators.
func (p ResolvedProperty[H, P, E]) RunOne(t *testing.T, h H) error {
	c, err := p.compile()
	if err == nil {
		err = p.differences()
	}
	if err != nil {
		return err
	}
	return c.runOne(t, h)
}

// runOne is RunOne once the property compiled.
func (c *property[H, P, E]) runOne(t *testing.T, h H) error {
	s := sample[H]{value: h}
	if _, err := data.EncodeTyped(h); err == nil {
		s.data = true
	} else if c.cases != nil || errors.Is(err, data.ErrLimit) {
		return dataError("history", err)
	}
	u := &unitState{t: t, owners: []*testing.T{t}, property: c.spec.ID, name: t.Name(), timeout: c.spec.Timeout}
	return u.run(func(u *unitState) error {
		_, err := c.decide(c.exec(u, s, c.spec.Driver, nil), s)
		return err
	})
}

// The model of the site oracle in site_oracle_test.go: what each call
// returns and what each window counts, from the active ID and the counters
// alone, never from package site.
package site_test

import (
	"fmt"
	"strconv"

	"github.com/chrisprijic/goracle"
)

// counters is the model's state: the startup set, the open window, and
// whether any window has begun.
type counters struct {
	startup, window *stats
	started         bool
	limit           uint64
	leaked          bool
}

func newStats() *stats {
	return &stats{Hits: map[string]bool{}, Infected: map[string]bool{}, Branches: map[string]uint8{}, Operands: map[string][]string{}}
}

func clone(s *stats) *stats {
	c := newStats()
	c.Work, c.Clocked = s.Work, s.Clocked
	for k, v := range s.Hits {
		c.Hits[k] = v
	}
	for k, v := range s.Infected {
		c.Infected[k] = v
	}
	for k, v := range s.Branches {
		c.Branches[k] = v
	}
	for k, v := range s.Operands {
		c.Operands[k] = append([]string(nil), v...)
	}
	return c
}

// hit records a site where it counts: the startup set before any window,
// the open window, or nowhere between windows (docs/instrument.md, Work).
// It answers whether the site is the active one.
func (c *counters) hit(active, id string, infected bool, branch uint8, pair string) bool {
	s := c.window
	if !c.started {
		s = c.startup
	}
	if s != nil {
		s.Hits[id] = true
		if infected {
			s.Infected[id] = true
		}
		s.Branches[id] |= branch
		if s.Branches[id] == 0 {
			delete(s.Branches, id)
		}
		if pair != "" && len(s.Operands[id]) < 3 && !contains(s.Operands[id], pair) {
			s.Operands[id] = append(s.Operands[id], pair)
		}
	}
	return active == id
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// order applies the ordering swap of the operator table: strict and inclusive
// trade places when the site is active.
func order(cmp string, swapped, less, equal, greater bool) bool {
	switch {
	case cmp == "<" && !swapped || cmp == "<=" && swapped:
		return less
	case cmp == "<" || cmp == "<=":
		return less || equal
	case cmp == ">" && !swapped || cmp == ">=" && swapped:
		return greater
	default:
		return greater || equal
	}
}

func quoted(s string) string {
	if len(s) > 80 {
		s = s[:80] + "…"
	}
	return strconv.Quote(s)
}

// expectScript is the model: one outcome per step, from the active ID and
// the counters alone.
func expectScript(s script) goracle.Trace[outcome] {
	c := &counters{startup: newStats()}
	var want goracle.Trace[outcome]
	a := s.Active
	for i, st := range s.Steps {
		var o outcome
		switch st.Op {
		case "begin":
			if c.window != nil {
				o.Panic = "overlapping goracle gaps units"
				break
			}
			c.window, c.started, c.limit, c.leaked = clone(c.startup), true, st.Limit, false
			c.window.Work, c.window.Clocked = 0, false
		case "end":
			w := c.window
			w.Clocked = w.Clocked || c.leaked
			o.Stats, c.window = w, nil
		case "tick":
			if w := c.window; w != nil {
				w.Clocked = w.Clocked || st.B
				w.Work++
				if c.limit != 0 && w.Work > c.limit {
					o.Panic = fmt.Sprintf("work exceeded %d operations", c.limit)
				}
			}
		case "go":
			c.leaked = c.leaked || c.window != nil
		case "active":
			o.Result = fmt.Sprint(c.hit(a, st.ID, false, 0, ""))
		case "flip":
			o.Result = fmt.Sprint(st.B != c.hit(a, st.ID, true, 0, ""))
		case "branch":
			bit := uint8(1)
			if st.B {
				bit = 2
			}
			yes := c.hit(a, st.ID, !st.B, bit, "")
			no := c.hit(a, st.No, st.B, bit, "")
			o.Result = fmt.Sprint(!no && (yes || st.B))
		case "order", "order-s", "order-f":
			var less, equal, greater bool
			var pair string
			switch st.Op {
			case "order":
				less, equal, greater, pair = st.X < st.Y, st.X == st.Y, st.X > st.Y, fmt.Sprintf("%d, %d", st.X, st.Y)
			case "order-s":
				less, equal, greater, pair = st.S < st.T, st.S == st.T, st.S > st.T, quoted(st.S)+", "+quoted(st.T)
			default:
				// NaN is neither less, equal nor greater, and -0 equals 0.
				less, equal, greater, pair = st.F < st.G, st.F == st.G, st.F > st.G, fmt.Sprint(st.F)+", "+fmt.Sprint(st.G)
			}
			if a != "" {
				pair = "" // operands are recorded on baseline runs only
			}
			o.Result = fmt.Sprint(order(st.Cmp, c.hit(a, st.ID, equal, 0, pair), less, equal, greater))
		case "logic":
			and := st.B != c.hit(a, st.ID, false, 0, "")
			x, y := st.X != 0, st.Y != 0
			o.Lazy = and == x // && reads y only after true, || only after false
			o.Result = fmt.Sprint(and && x && y || !and && (x || y))
		case "value":
			if c.hit(a, st.ID, false, 0, "") {
				o.Result = "0"
			} else {
				o.Result, o.Lazy = strconv.Itoa(st.X), true
			}
		case "return":
			o.Result = st.S
			if c.hit(a, st.ID, false, 0, "") {
				o.Result = ""
			}
		case "arith":
			add := st.B != c.hit(a, st.ID, false, 0, "")
			o.Result = strconv.Itoa(st.X - st.Y)
			if add {
				o.Result = strconv.Itoa(st.X + st.Y)
			}
		case "step":
			up := st.B != c.hit(a, st.ID, false, 0, "")
			o.Result = strconv.Itoa(st.X - 1)
			if up {
				o.Result = strconv.Itoa(st.X + 1)
			}
		}
		want = append(want, goracle.Observation[outcome]{Checkpoint: fmt.Sprintf("step %d %s", i, st.Op), Value: o})
	}
	return want
}

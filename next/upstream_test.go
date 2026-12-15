package goracle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/internal/data"
)

// unit is one unit's result, as upstream recorded it or as the Go runner
// decides it. testdata/upstream/README.md describes the fields.
type unit struct {
	Property, Unit, Result, Kind, Law, Checkpoint string
	History                                       json.RawMessage
	// Chance lists the recorded fields that the random stream or the
	// shrinker decided, which a Go port is not held to.
	Chance []string
}

// difference is one field of one unit that differs from the recording.
type difference struct{ property, unit, field, got string }

// accepted are the differences from the recording that the Go runner keeps
// on purpose, each with its reason.
var accepted = map[difference]string{}

// waiting names, for each recorded scenario that has no Go port yet, the
// runner feature it waits for.
var waiting = map[string]string{
	"C0":    "generated campaigns",
	"C":     "generated campaigns",
	"M":     "generated campaigns and shrinking",
	"A":     "generated campaigns and shrinking",
	"K":     "generated campaigns and shrinking",
	"D":     "a child go test that -timeout ends",
	"I":     "calibrations",
	"dr":    "constructed histories and replay",
	"R":     "reach units",
	"PRIM":  "constructed histories",
	"BUILT": "constructed histories",
	"FIX":   "fixed histories",
	"CAL":   "calibrations",
	"LAWS":  "generated campaigns and shrinking",
	"STRAY": "generated campaigns and shrinking",
	"PROBE": "probe controls",
}

// waitingUnits names units of ported scenarios that wait, by property and
// unit. An empty unit stands for every unit of the property.
var waitingUnits = map[[2]string]string{
	{"H", "reach"}: "the enumerated reach unit",
	{"MODEL", ""}:  "generated campaigns",
}

func TestUpstream(t *testing.T) {
	b, err := os.ReadFile("testdata/upstream/recorded.json")
	if err != nil {
		t.Fatal(err)
	}
	var recorded struct {
		Scenarios []struct {
			ID    string
			Units []unit
		}
	}
	if err := json.Unmarshal(b, &recorded); err != nil {
		t.Fatal(err)
	}
	names := func(units []unit) []string {
		var n []string
		for _, u := range units {
			n = append(n, u.Property+": "+u.Unit)
		}
		return n
	}
	recordedIDs := make(map[string]bool)
	waited := make(map[[2]string]bool)
	occurred := make(map[difference]bool)
	for _, s := range recorded.Scenarios {
		recordedIDs[s.ID] = true
		port, ported := ports[s.ID]
		_, later := waiting[s.ID]
		switch {
		case ported && later:
			t.Errorf("%s has a Go port and is waiting", s.ID)
			continue
		case later:
			continue
		case !ported:
			t.Errorf("%s has no Go port and is not waiting", s.ID)
			continue
		}
		var want []unit
		for _, u := range s.Units {
			key := [2]string{u.Property, u.Unit}
			if _, ok := waitingUnits[key]; !ok {
				key[1] = ""
			}
			if _, ok := waitingUnits[key]; ok {
				waited[key] = true
				continue
			}
			want = append(want, u)
		}
		t.Run(s.ID, func(t *testing.T) {
			got := port(t)
			if g, w := names(got), names(want); !slices.Equal(g, w) {
				t.Fatalf("units\n%q\nwant\n%q", g, w)
			}
			for i, g := range got {
				w := want[i]
				for _, f := range []struct{ name, got, want string }{
					{"result", g.Result, w.Result},
					{"kind", g.Kind, w.Kind},
					{"law", g.Law, w.Law},
					{"checkpoint", g.Checkpoint, w.Checkpoint},
					{"history", string(g.History), string(w.History)},
				} {
					if f.got == f.want || slices.Contains(w.Chance, f.name) {
						continue
					}
					d := difference{g.Property, g.Unit, f.name, f.got}
					if _, ok := accepted[d]; ok {
						occurred[d] = true
						continue
					}
					t.Errorf("%s: %s: %s is %q, upstream %q", g.Property, g.Unit, f.name, f.got, f.want)
				}
			}
		})
	}
	for d, reason := range accepted {
		if !occurred[d] {
			t.Errorf("the accepted difference %+v (%s) no longer occurs; remove it", d, reason)
		}
	}
	for id := range waiting {
		if !recordedIDs[id] {
			t.Errorf("waiting scenario %s is not in the recording", id)
		}
	}
	for key := range waitingUnits {
		if !waited[key] {
			t.Errorf("waiting unit %q is not in the recording", key)
		}
	}
}

// enumerated runs an enumerated property's case units, each named by its
// data encoding, then its determinism unit over the cases at indices 0, s,
// 2s and so on, where s is max(1, ceil(n/8)), as upstream registers them.
func enumerated[H, P, E any](t *testing.T, p ResolvedProperty[H, P, E]) []unit {
	t.Helper()
	c, err := p.compile()
	if err != nil {
		t.Fatal(err)
	}
	var units []unit
	var cases []sample[H]
	for _, h := range p.Histories.(Enumerated[H]).Cases {
		label, err := data.EncodeTyped(h)
		if err != nil {
			t.Fatal(err)
		}
		s := sample[H]{value: h, data: true, name: string(label)}
		cases = append(cases, s)
		units = append(units, outcome(p.ID, s.name, runUnit(p.ID, s.name, p.Timeout, func(u *unitState) error {
			_, err := c.decide(c.exec(u, s), s)
			return err
		})))
	}
	var sampled []sample[H]
	for i := 0; i < len(cases); i += max(1, (len(cases)+7)/8) {
		sampled = append(sampled, cases[i])
	}
	err = runUnit(p.ID, "determinism", p.Timeout, func(u *unitState) error { return c.determinism(u, sampled) })
	return append(units, outcome(p.ID, "determinism", err))
}

// outcome reads a unit's error as the recording reads upstream's: by the
// error's type, and setup for any other error.
func outcome(property, name string, err error) unit {
	u := unit{Property: property, Unit: name, Result: "pass"}
	if err == nil {
		return u
	}
	u.Result, u.Kind = "fail", "setup"
	switch e := err.(type) {
	case *ViolationError:
		u.Kind, u.Law, u.Checkpoint = "law", e.Violation.Law, e.Violation.Checkpoint
	case *ModelError:
		u.Kind = "model"
	case *DataError:
		u.Kind = "data"
	case *ReachError:
		u.Kind = "undeclared"
	case *determinismError:
		u.Kind = "determinism"
	default:
		if errors.Is(err, context.DeadlineExceeded) {
			u.Kind = "timeout"
		}
	}
	return u
}

// lastEquals is law l at checkpoint a: the last observation equals the owed
// value.
func lastEquals[P any](_ P, tr Trace, expected any) *Violation {
	var last any
	if len(tr) > 0 {
		last = tr[len(tr)-1].Value
	}
	return Differs("a", "l", last, expected)
}

func pass[P, E any](P, Trace, E) *Violation { return nil }

// ports are the Go halves of the recorded scenarios, each a transcription
// of testdata/upstream/scenarios/<id>.test.ts.
var ports = map[string]func(*testing.T) []unit{
	"B": func(t *testing.T) []unit {
		return enumerated(t, Property[int, []int]{
			ID:        "B",
			Histories: Enumerated[int]{Cases: []int{1}},
			Model:     func(int, Trace) []int { return []int{1, 2} },
			Driver: func(_ context.Context, _ int, observe Observe) error {
				observe("a", 1)
				return errors.New("REAL DRIVER ERROR: db closed")
			},
			Check: func(_ int, tr Trace, _ []int) *Violation {
				if tr[1].Value == 2 {
					return nil
				}
				return &Violation{Checkpoint: "b", Difference: "d"}
			},
		})
	},
	"B2": func(t *testing.T) []unit {
		return enumerated(t, Property[int, any]{
			ID:        "B2",
			Histories: Enumerated[int]{Cases: []int{1}},
			Model:     func(_ int, tr Trace) any { return tr[1].Value },
			Driver: func(_ context.Context, _ int, observe Observe) error {
				observe("a", 1)
				return errors.New("REAL DRIVER ERROR: db closed")
			},
			Check: pass[int, any],
		})
	},
	"E": func(t *testing.T) []unit {
		calls := 0
		return enumerated(t, Property[int, any]{
			ID:        "E",
			Histories: Enumerated[int]{Cases: []int{1, 2, 3}},
			Model:     func(int, Trace) any { return 0 },
			Driver: func(_ context.Context, h int, observe Observe) error {
				observe("a", h)
				calls++
				observe("id", calls)
				return nil
			},
			Check: pass[int, any],
		})
	},
	"H": func(t *testing.T) []unit {
		return enumerated(t, Property[int, any]{
			ID:        "H",
			Histories: Enumerated[int]{Cases: []int{1}, States: []string{"ok"}},
			Model:     func(int, Trace) any { return 2 },
			Driver: func(_ context.Context, _ int, observe Observe) error {
				observe("reach", "ok")
				observe("reach", "typo")
				observe("a", 1)
				return nil
			},
			Check: lastEquals[int],
		})
	},
	"H2": func(t *testing.T) []unit {
		return enumerated(t, Property[int, any]{
			ID:        "H2",
			Histories: Enumerated[int]{Cases: []int{1}},
			Model:     func(int, Trace) any { return 1 },
			Driver: func(_ context.Context, _ int, observe Observe) error {
				observe("reach", "x")
				observe("a", 1)
				return nil
			},
			Check: pass[int, any],
		})
	},
	"DATA": func(t *testing.T) []unit {
		return enumerated(t, Property[int, any]{
			ID:        "DATA",
			Histories: Enumerated[int]{Cases: []int{1, 2}},
			Model:     func(h int, _ Trace) any { return h },
			Driver: func(_ context.Context, h int, observe Observe) error {
				var handle any = time.Unix(0, 0)
				if h == 1 {
					handle = func() int { return h }
				}
				observe("handle", handle)
				observe("a", h)
				return nil
			},
			Check: lastEquals[int],
		})
	},
	"MODEL": func(t *testing.T) []unit {
		return enumerated(t, ResolvedProperty[int, int, any]{
			ID:        "MODEL resolve",
			Histories: Enumerated[int]{Cases: []int{1}},
			Resolve:   func(int) int { panic("resolve cannot take 1") },
			Model:     func(int, Trace) any { return true },
			Driver: func(_ context.Context, _ int, observe Observe) error {
				observe("a", true)
				return nil
			},
			Check: lastEquals[int],
		})
	},
	"REJ": func(t *testing.T) []unit {
		return enumerated(t, Property[int, any]{
			ID:        "REJ",
			Histories: Enumerated[int]{Cases: []int{1, 2, 3}},
			Model:     func(int, Trace) any { return 1 },
			Driver: func(_ context.Context, h int, observe Observe) error {
				observe("a", h)
				return fmt.Errorf("connection reset after %d", h)
			},
			Check: func(_ int, tr Trace, expected any) *Violation {
				if tr[0].Value == 3 {
					return &Violation{Checkpoint: "b", Law: "l", Difference: "b never came"}
				}
				return Differs("a", "l", tr[0].Value, expected)
			},
		})
	},
}

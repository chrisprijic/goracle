package goracle

import (
	"context"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/probe"
)

// run compiles p and runs body as one unit.
func run[H, P, E any](t *testing.T, p ResolvedProperty[H, P, E], body func(*property[H, P, E], *unitState) error) error {
	t.Helper()
	c, err := p.compile()
	if err != nil {
		t.Fatal(err)
	}
	return runUnit(p.ID, t.Name(), p.Timeout, func(u *unitState) error { return body(c, u) })
}

func base() Property[int, Trace] {
	return Property[int, Trace]{
		ID:        "p",
		Histories: Enumerated[int]{Cases: []int{0}},
		Model:     func(int, Trace) Trace { return nil },
		Driver:    func(context.Context, int, Observe) error { return nil },
		Check:     Exact[int],
	}
}

func TestADriverErrorOfModelErrorTypeFailsAsSetup(t *testing.T) {
	p := base()
	p.Driver = func(context.Context, int, Observe) error { return &ModelError{} }
	var k kind
	_ = run(t, p, func(c *property[int, int, Trace], u *unitState) error {
		s := sample[int]{value: 0, data: true}
		k, _ = c.decide(c.exec(u, s), s)
		return nil
	})
	if k != kindSetup {
		t.Fatalf("kind %q, want setup", k)
	}
}

func TestDeterminismComparesObservationsThenProbes(t *testing.T) {
	long := strings.Repeat("c", 5000)
	cases := []struct {
		name   string
		driver func(runs int) Driver[int]
		want   string
	}{
		{"stable", func(int) Driver[int] {
			return func(_ context.Context, _ int, observe Observe) error {
				observe("m", map[string]int{"a": 1, "b": 2, "c": 3})
				return nil
			}
		}, ""},
		{"a clock reading", func(runs int) Driver[int] {
			return func(_ context.Context, _ int, observe Observe) error {
				observe("same", 1)
				observe("at", runs)
				return nil
			}
		}, `observation 1 ("at").` + "\nFirst run:  at 1\nSecond run: at 2"},
		{"a probe", func(runs int) Driver[int] {
			return func(ctx context.Context, _ int, observe Observe) error {
				observe("same", 1)
				probe.Report(ctx, "p#q", runs == 1)
				return nil
			}
		}, `observation 1 ("probes").` + "\nFirst run:  probes {\"Reached\":[\"p#q\"],\"Entered\":[\"p#q\"]}\nSecond run: probes {\"Reached\":[\"p#q\"],\"Entered\":null}"},
		{"a type", func(runs int) Driver[int] {
			return func(_ context.Context, _ int, observe Observe) error {
				var id any = 1
				if runs == 2 {
					id = 1.0
				}
				observe("id", id)
				return nil
			}
		}, `observation 0 ("id").` + "\nFirst run:  id 1\nSecond run: id 1\nThe values print alike but are a int and a float64.\nHistory: "},
		{"a long checkpoint", func(runs int) Driver[int] {
			return func(_ context.Context, _ int, observe Observe) error {
				observe(long, runs)
				return nil
			}
		}, `observation 0 ("` + long + `").` + "\nFirst run:  " + long[:1997] + "…\nSecond run: " + long[:1997] + "…\nThe runs differ past the text shown.\nHistory: "},
	}
	for _, c := range cases {
		p := base()
		runs := 0
		p.Driver = func(ctx context.Context, h int, observe Observe) error {
			runs++
			return c.driver(runs)(ctx, h, observe)
		}
		err := run(t, p, func(c *property[int, int, Trace], u *unitState) error {
			return c.determinism(u, []sample[int]{{value: 0, data: true, name: "case"}})
		})
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: got %v, want a pass", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), `p: two runs of "case" recorded different traces at `+c.want)):
			t.Errorf("%s: got %v, want %q", c.name, err, c.want)
		}
	}
}

func TestDigestTellsObservationsApartByBoundaryAndType(t *testing.T) {
	sum := func(histories ...Trace) string {
		d := newDigest()
		for _, tr := range histories {
			if err := d.history(tr); err != nil {
				t.Fatal(err)
			}
		}
		return string(d.sum.Sum(nil))
	}
	a1, b3 := Observation{"a", 1}, Observation{"b", 3}
	sums := map[string]string{
		"split":    sum(Trace{a1, {"2b", 3}}),
		"joined":   sum(Trace{{"a", 12}, b3}),
		"float":    sum(Trace{{"a", 1.0}, b3}),
		"int":      sum(Trace{a1, b3}),
		"moved":    sum(Trace{a1}, Trace{b3}),
		"together": sum(Trace{a1, b3}, Trace{}),
	}
	seen := make(map[string]string)
	for name, s := range sums {
		if other, ok := seen[s]; ok {
			t.Errorf("%s and %s have one digest", name, other)
		}
		seen[s] = name
	}
}

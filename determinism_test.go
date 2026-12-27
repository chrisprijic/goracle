package goracle

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/gen"
	"github.com/chrisprijic/goracle/probe"
)

// TestDeterminismSaysWhereTheRunsDiffer checks the exact text, and where a
// controlled clock cut a run.
func TestDeterminismSaysWhereTheRunsDiffer(t *testing.T) {
	long := strings.Repeat("c", 5000)
	cases := []struct {
		name   string
		driver func(runs int) Driver[int]
		want   string
	}{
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
		{"a clock cut", func(runs int) Driver[int] {
			return func(ctx context.Context, _ int, observe Observe) error {
				return UseClock(ctx, ClockOptions{MaxTime: time.Second}, func(context.Context) error {
					observe("same", 1)
					if runs == 1 {
						time.Sleep(2 * time.Second)
					}
					return nil
				})
			}
		}, `observation 1 ("clock").` + "\nFirst run:  clock 1\nSecond run: probes {\"Reached\":null,\"Entered\":null}"},
		{"a cut and an observation at clock", func(runs int) Driver[int] {
			return func(ctx context.Context, _ int, observe Observe) error {
				if runs == 1 {
					observe("clock", 0)
					return nil
				}
				return UseClock(ctx, ClockOptions{}, func(ctx context.Context) error {
					<-ctx.Done()
					return ctx.Err()
				})
			}
		}, `observation 0 ("clock").` + "\nFirst run:  clock 0\nSecond run: clock 0\nThe values print alike but are a int and a goracle.clockCut.\n"},
		{"a map", func(runs int) Driver[int] {
			return func(_ context.Context, _ int, observe Observe) error {
				observe("prices", map[string]int{"tea": 4, "milk": runs, "oats": 2})
				return nil
			}
		}, `observation 0 ("prices").` + "\nFirst run:  prices {\"milk\":1,\"oats\":2,\"tea\":4}\nSecond run: prices {\"milk\":2,\"oats\":2,\"tea\":4}"},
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
		p.Histories = Generated[int]{Arbitrary: gen.Integer(0, 0), States: []State{{Name: "q", Probe: "p#q"}}}
		p.Predict = func(int) map[string]bool { return nil }
		runs := 0
		p.Driver = func(ctx context.Context, h int, observe Observe) error {
			runs++
			return c.driver(runs)(ctx, h, observe)
		}
		err := run(t, p, func(c *property[int, int, Trace], u *unitState) error {
			return c.determinism(u, []sample[int]{{value: 0, data: true, name: "case"}})
		})
		if err == nil || !strings.Contains(err.Error(), `p: two runs of "case" recorded different traces at `+c.want) {
			t.Errorf("%s: got %v, want %q", c.name, err, c.want)
		}
	}
}

// TestDeterminismInPlainGo checks what TestDeterminism does, but compares in
// plain Go. It also checks which cases of a list run twice: up to eight, evenly
// spaced.
func TestDeterminismInPlainGo(t *testing.T) {
	compare := func(test repeatedTest) {
		t.Helper()
		if got, err := repeatOf(t, test); err != nil || got != expectedRepeat(test) {
			t.Fatalf("%+v: got %+v (%v), want %+v", test, got, err, expectedRepeat(test))
		}
	}
	for first := range maps.Keys(seenValues) {
		for second := range maps.Keys(seenValues) {
			compare(repeatedTest{First: ran("price", first), Second: ran("price", second)})
		}
	}
	lists := slices.Collect(listsOf(3, []reading{{"price", "4"}, {"price", "5"}, {"order", "4"}}))
	for _, first := range lists {
		for _, second := range lists {
			compare(repeatedTest{First: recordedRun{Readings: first}, Second: recordedRun{Readings: second}})
		}
	}
	for how := range driverFailures {
		for _, value := range []string{"4", "5", "something that is no data"} {
			for _, listed := range []bool{false, true} {
				good, bad := ran("price", "4"), recordedRun{ran("price", value).Readings, true}
				compare(repeatedTest{First: bad, Second: good, How: how, Listed: listed})
				compare(repeatedTest{First: good, Second: bad, How: how, Listed: listed})
				compare(repeatedTest{First: bad, Second: bad, How: how, Listed: listed})
			}
		}
	}
	for fixed := range 4 {
		for built := range 4 {
			source := repeatedSource{fixed, built}
			if got, err := unitsOf(t, source); err != nil || !reflect.DeepEqual(got, expectedUnits(source)) {
				t.Fatalf("%+v: got %v (%v), want %v", source, got, err, expectedUnits(source))
			}
		}
	}
	for cases, want := range map[int][]int{
		1: {0}, 8: {0, 1, 2, 3, 4, 5, 6, 7}, 9: {0, 2, 4, 6, 8}, 16: {0, 2, 4, 6, 8, 10, 12, 14}, 20: {0, 3, 6, 9, 12, 15, 18},
	} {
		var drove []int
		p := base()
		p.Histories = Enumerated[int]{Cases: slices.Collect(func(yield func(int) bool) {
			for i := 0; i < cases && yield(i); i++ {
			}
		})}
		p.Driver = func(_ context.Context, h int, _ Observe) error { drove = append(drove, h); return nil }
		err := run(t, p, func(c *property[int, int, Trace], u *unitState) error {
			units, err := c.enumeratedUnits(&collection{t: t})
			if err != nil {
				return err
			}
			drove = nil
			return units[len(units)-1].run(t, u)
		})
		var twice []int
		for _, i := range want {
			twice = append(twice, i, i)
		}
		if err != nil || !slices.Equal(drove, twice) {
			t.Errorf("a list of %d: ran %v (%v), want %v", cases, drove, err, twice)
		}
	}
}

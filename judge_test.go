package goracle

import (
	"context"
	"encoding/json"
	"iter"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/gen"
	"github.com/chrisprijic/goracle/probe"
)

// run compiles p and runs body as one unit.
func run[H, P, E any](t *testing.T, p ResolvedProperty[H, P, E], body func(*property[H, P, E], *unitState) error) error {
	t.Helper()
	c, err := p.compile()
	if err != nil {
		t.Fatal(err)
	}
	u := &unitState{t: t, property: p.ID, name: t.Name(), timeout: p.Timeout}
	return u.run(func(u *unitState) error { return body(c, u) })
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
		k, _ = c.decide(c.exec(u, s, c.spec.Driver, nil), s)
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
		{"another oracle's probe", func(runs int) Driver[int] {
			return func(ctx context.Context, _ int, observe Observe) error {
				observe("same", 1)
				if runs == 1 {
					probe.Report(ctx, "other#q", true)
				}
				return nil
			}
		}, ""},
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

// A generated source's two lists close the domain when either is non-nil,
// a state in both is required, and a probe-bound state keeps the slot of
// its first binding and the probe and histories of its last.
func TestCompileDeclaresGeneratedStates(t *testing.T) {
	for _, c := range []struct {
		required, measured []State
		declared           map[string]bool
		probes             []boundState
	}{
		{nil, nil, nil, nil},
		{[]State{}, nil, map[string]bool{}, nil},
		{
			[]State{{Name: "a", Probe: "x#1", Histories: ProbeHistories{NotEntered: Fixed("first")}}},
			[]State{{Name: "b", Probe: "x#2"}, {Name: "a", Probe: "x#3", Histories: ProbeHistories{NotEntered: Fixed("last")}}, {Name: "a"}},
			map[string]bool{"a": true, "b": false},
			[]boundState{{"a", "x#3", ProbeHistories{NotEntered: Fixed("last")}}, {"b", "x#2", ProbeHistories{}}},
		},
	} {
		p := base()
		p.Histories = Generated[int]{Arbitrary: gen.Integer(0, 1), States: c.required, Measured: c.measured}
		if c.probes != nil {
			p.Predict = func(int) map[string]bool { return nil }
		}
		got, err := p.compile()
		if err != nil {
			t.Fatal(err)
		}
		if (got.declared == nil) != (c.declared == nil) || !maps.Equal(got.declared, c.declared) || !slices.Equal(got.probes, c.probes) {
			t.Errorf("States %v and Measured %v: got %v and %v, want %v and %v", c.required, c.measured, got.declared, got.probes, c.declared, c.probes)
		}
	}
}

// TestVerdictInPlainGo checks what TestVerdict does, but compares in plain Go.
// A runner that lets a broken law pass would let its own oracle's histories
// pass too.
func TestVerdictInPlainGo(t *testing.T) {
	for events := range listsOf(3, everyEvent) {
		most := 4 // events and promises
		if slices.Contains(events, recordsTooDeep) {
			most = 2 // This one is slow.
		}
		for property := range pretendProperties {
			for property := range property.waysToFail(events) {
				for promises := range listsOf(2, bothStates) {
					if len(events)+len(promises) > most {
						continue
					}
					test := pretendTest{property, events, promises}
					if got, err := blameOf(t, test); err != nil || got != expectedBlame(test) {
						t.Fatalf("%+v: got %+v (%v), want %+v", test, got, err, expectedBlame(test))
					}
				}
			}
		}
	}
}

// TestCampaignInPlainGo checks what the campaigns in TestVerdict and
// TestReach do, but compares in plain Go.
func TestCampaignInPlainGo(t *testing.T) {
	for tests := range listsOf(3, [][]event{
		{goesWell}, {refunds, refunds}, {refunds, usesUpBudget}, {breaksPaymentLaw}, {breaksRefundLaw}, {driverFails}, {timesOut}, {refunds, timesOutLate},
	}) {
		if len(tests) == 0 {
			continue // A campaign runs at least one history.
		}
		for property := range pretendProperties {
			for promises := range listsOf(2, bothStates) {
				for _, random := range []bool{false, true} {
					if random && len(tests) == 3 {
						continue // Two histories are enough to tell the units apart.
					}
					c := pretendCampaign{Property: property, Tests: tests, Promises: promises, Random: random}
					if got, err := campaignOf(t, c); err != nil || !reflect.DeepEqual(got, expectedCampaign(c)) {
						t.Fatalf("%+v: got %+v (%v), want %+v", c, got, err, expectedCampaign(c))
					}
				}
			}
		}
	}
}

// TestReachInPlainGo checks what the lists of cases in TestReach do, but
// compares in plain Go.
func TestReachInPlainGo(t *testing.T) {
	cases := []pretendCase{{Label: "reach"}, {Label: "determinism"}}
	for _, events := range [][]event{
		{goesWell}, {refunds, refunds}, {refunds, usesUpBudget}, {refunds, breaksPaymentLaw}, {refunds, driverFails},
		{refunds, recordsNonData}, {refunds, timesOut}, {refunds, timesOutLate}, {refunds, breaksPaymentLaw, misspellsState},
	} {
		cases = append(cases, pretendCase{Events: events}, pretendCase{Events: events, LeftOut: true})
	}
	needs := []need{required, measured, undeclared}
	for list := range listsOf(2, cases) {
		for property := range pretendProperties {
			for _, refunded := range needs {
				for _, usedUp := range needs {
					l := pretendList{property, list, refunded, usedUp}
					if got, err := listOf(t, l); err != nil || !reflect.DeepEqual(got, expectedList(l)) {
						t.Fatalf("%+v: got %+v (%v), want %+v", l, got, err, expectedList(l))
					}
				}
			}
		}
	}
}

// TestAgreementInPlainGo checks what TestAgreement does, but compares in
// plain Go.
func TestAgreementInPlainGo(t *testing.T) {
	pairs := slices.Collect(listsOf(2, cacheEvents))
	lists := append(slices.Clone(pairs), []event{asksAgain, breaksPaymentLaw, driverFails})
	for list := range listsOf(3, []event{asksAgain, hitsCache, missesCache, claimsCache}) {
		if len(list) == 3 {
			lists = append(lists, list, slices.Concat(list, []event{asksNextDay, refreshesPrice}), append(list, asksNextDay))
		}
	}
	for property := range pretendProperties {
		property.TiesProbes = true
		for _, events := range lists {
			for property := range property.waysToFail(events) {
				for _, promises := range [][]string{nil, {"from cache"}} {
					for _, random := range []bool{false, true} {
						c := pretendCampaign{Property: property, Tests: [][]event{events}, Promises: promises, Random: random}
						if got, err := campaignOf(t, c); err != nil || !reflect.DeepEqual(got, expectedCampaign(c)) {
							t.Fatalf("%+v: got %+v (%v), want %+v", c, got, err, expectedCampaign(c))
						}
					}
				}
			}
		}
	}
	for i, events := range pairs {
		for state := range tiedStates {
			for _, entered := range []bool{false, true} {
				c := forcedControl{pretendProperty{StrictModel: i%2 == 0, TiesProbes: true, Holds: "nothing"}, [][]event{events, {asksAgain, hitsCache}}, state, entered}
				if got, err := controlOf(t, c); err != nil || got != expectedControl(c) {
					t.Fatalf("%+v: got %+v (%v), want %+v", c, got, err, expectedControl(c))
				}
			}
		}
	}
	calls := slices.Collect(listsOf(2, []event{hitsCache, missesCache, refreshesPrice, keepsPrice, usesNetwork}))
	for _, first := range calls {
		for _, second := range calls {
			runs := twoRuns{first, second}
			if got, err := determinismOf(t, runs); err != nil || got != expectedDeterminism(runs) {
				t.Fatalf("%+v: the same %t (%v), want %t", runs, got, err, expectedDeterminism(runs))
			}
		}
	}
}

// pretendProperties yields every pretend property that holds no odd value.
func pretendProperties(yield func(pretendProperty) bool) {
	for _, strict := range []bool{false, true} {
		for _, names := range []bool{false, true} {
			if !yield(pretendProperty{StrictModel: strict, NamesReach: names, Holds: "nothing"}) {
				return
			}
		}
	}
}

// waysToFail yields the property with each way for its driver to fail, if the
// events have it fail.
func (p pretendProperty) waysToFail(events []event) iter.Seq[pretendProperty] {
	return func(yield func(pretendProperty) bool) {
		for p.Fails = range driverFailures {
			if (p.Fails == "" || slices.Contains(events, driverFails)) && !yield(p) {
				return
			}
		}
	}
}

// listsOf yields every list of up to longest items.
func listsOf[T any](longest int, items []T) iter.Seq[[]T] {
	return func(yield func([]T) bool) {
		lists := [][]T{nil}
		for len(lists) > 0 {
			list := lists[0]
			lists = lists[1:]
			if !yield(list) {
				return
			}
			if len(list) < longest {
				for _, item := range items {
					lists = append(lists, append(slices.Clip(list), item))
				}
			}
		}
	}
}

// TestLateCalls makes the calls that TestLateProbeCalls asks for when it runs
// this test binary again.
func TestLateCalls(t *testing.T) {
	asked := os.Getenv(lateCallsEnv)
	if asked == "" {
		t.Skip("TestLateProbeCalls runs it")
	}
	var calls lateCalls
	if err := json.Unmarshal([]byte(asked), &calls); err != nil {
		t.Fatal(err)
	}
	makeLateCalls(t, calls)
}

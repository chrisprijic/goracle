package goracle_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

func TestClockOrderAndBound(t *testing.T) {
	c := goracle.NewClock(time.Unix(0, 0), 3)
	var fired []string
	c.AfterFunc(time.Second, func() { fired = append(fired, "first") })
	c.AfterFunc(time.Second, func() { fired = append(fired, "dropped") }).Stop()
	c.Every(time.Second, func() { fired = append(fired, "repeat") })
	if err := c.Drain(); err == nil || !slices.Equal(fired, []string{"first", "repeat", "repeat"}) {
		t.Fatalf("%v: %v", fired, err)
	}
	for _, value := range []int{1, 2} {
		p := identity()
		p.MaxTimers = 1
		p.Driver = func(h int, r *goracle.Recorder[int]) error {
			r.Observe("value", value)
			r.Clock().Every(time.Millisecond, func() {})
			r.Clock().Drain()
			r.Observe("late", 0)
			return errors.New("late error")
		}
		var f *goracle.Failure
		want := "bounded clock"
		if value != 1 {
			want = "unchanged"
		}
		if err := p.RunOne(1); !errors.As(err, &f) || f.Law != want {
			t.Fatalf("want %s got %v", want, err)
		}
	}
}

func TestReachDisagreement(t *testing.T) {
	for _, tc := range []struct {
		prediction, call, entry bool
		want                    string
	}{
		{true, false, false, "never reached"}, {true, true, false, "entered false"}, {false, true, true, "entered true"},
	} {
		p := identity()
		p.Histories = goracle.GeneratedHistories[int]{
			States: []string{"ready"},
			Probes: map[string]string{"ready": "test#ready"},
		}
		p.Predict = func(int) map[string]bool { return map[string]bool{"ready": tc.prediction} }
		p.Driver = func(n int, r *goracle.Recorder[int]) error {
			r.Observe("value", n)
			r.Reach("ready")
			if tc.call {
				goracle.Probe(r.Context(), "test#ready", tc.entry)
			}
			return nil
		}
		var f *goracle.Failure
		if err := p.RunOne(1); !errors.As(err, &f) || f.Law != "reach agreement" || !strings.Contains(f.Difference, tc.want) {
			t.Fatalf("%v: %v", tc, err)
		}
	}
}

func TestProbeLifetime(t *testing.T) {
	p := identity()
	var ctx context.Context
	p.Driver = func(n int, r *goracle.Recorder[int]) error {
		ctx = r.Context()
		r.Observe("value", n)
		return nil
	}
	if err := p.RunOne(1); err != nil {
		t.Fatal(err)
	}
	goracle.Probe(context.Background(), "outside", true)
	defer func() {
		if recover() == nil {
			t.Fatal("late probe accepted")
		}
	}()
	goracle.Probe(ctx, "late", true)
}

func TestProbeControls(t *testing.T) {
	p := identity()
	p.Owns = []string{"example.go"}
	p.Histories = goracle.GeneratedHistories[int]{
		States:      []string{"positive"},
		Probes:      map[string]string{"positive": "counter#positive"},
		Fixed:       []goracle.FixedHistory[int]{{Name: "zero", History: 0}},
		Arbitrary:   func(tape *goracle.Tape) int { return tape.Intn(2) },
		Runs:        3,
		Constructed: []goracle.ConstructedHistory[int]{{Name: "one", Build: func(int) int { return 1 }, Enters: []string{"positive"}}},
	}
	p.ProbeHistories = map[string]goracle.ProbeHistories{"positive": {NotEntered: "zero"}}
	p.Predict = func(n int) map[string]bool { return map[string]bool{"positive": n > 0} }
	p.Driver = func(n int, r *goracle.Recorder[int]) error {
		goracle.Probe(r.Context(), "counter#positive", n > 0)
		r.Observe("value", n)
		return nil
	}
	p.Run(t)
}

package goracle_test

import (
	"errors"
	"strings"
	"testing"

	goracle "github.com/chrisprijic/goracle/next"
)

func TestExactReportsDataThenExtraThenMissing(t *testing.T) {
	obs := func(cp string, v any) goracle.Observation { return goracle.Observation{Checkpoint: cp, Value: v} }
	cases := []struct {
		name               string
		actual, expected   goracle.Trace
		checkpoint, prefix string
	}{
		{"equal", goracle.Trace{obs("a", 1)}, goracle.Trace{obs("a", 1)}, "", ""},
		{"empty", nil, goracle.Trace{}, "", ""},
		{"value", goracle.Trace{obs("a", 1), obs("b", 2)}, goracle.Trace{obs("a", 1), obs("b", 3), obs("c", 4)}, "b", "observation 1 differs"},
		{"type", goracle.Trace{obs("a", 1)}, goracle.Trace{obs("a", 1.0)}, "a", "observation 0 differs"},
		{"checkpoint", goracle.Trace{obs("x", 1)}, goracle.Trace{obs("a", 1)}, "x", "observation 0 differs"},
		{"extra", goracle.Trace{obs("a", 1), obs("z", 9)}, goracle.Trace{obs("a", 1)}, "z", "observation 1 was recorded"},
		{"missing", goracle.Trace{obs("a", 1)}, goracle.Trace{obs("a", 1), obs("b", 2)}, "b", "observation 1 is owed"},
		{"nothing recorded", nil, goracle.Trace{obs("a", 1)}, "a", "observation 0 is owed"},
	}
	for _, c := range cases {
		v := goracle.Exact(0, c.actual, c.expected)
		switch {
		case c.checkpoint == "" && v != nil:
			t.Errorf("%s: got %+v, want a pass", c.name, v)
		case c.checkpoint != "" && (v == nil || v.Checkpoint != c.checkpoint || !strings.HasPrefix(v.Difference, c.prefix) || v.Values == nil):
			t.Errorf("%s: got %+v, want checkpoint %q and a difference starting %q with values", c.name, v, c.checkpoint, c.prefix)
		}
	}
}

func TestDiffersComparesDataAndFallsBackOutsideIt(t *testing.T) {
	if v := goracle.Differs("a", "l", []int{}, []int{}); v != nil {
		t.Fatalf("equal slices differ: %+v", v)
	}
	if goracle.Differs("a", "l", []int{}, nil) == nil {
		t.Fatal("an empty slice equals a nil one")
	}
	ch := make(chan int)
	if v := goracle.Differs[any]("a", "l", ch, ch); v != nil {
		t.Fatalf("one channel differs from itself: %+v", v)
	}
	v := goracle.Differs[any]("a", "l", ch, make(chan int))
	if v == nil || v.Law != "l" || v.Difference != "the observed value differs from the owed value" {
		t.Fatalf("two channels: %+v", v)
	}
}

func TestViolationErrorPrintsTheLawTheValuesAndTheCause(t *testing.T) {
	cause := errors.New("connection reset")
	err := &goracle.ViolationError{
		Property: "quota",
		Law:      goracle.Law{Statement: "spend never overdraws", Authority: "ADR 7", Limits: "one account"},
		Violation: goracle.Violation{
			Checkpoint: "balance", Law: "no overdraft", Difference: "below zero",
			Values: &goracle.Values{Actual: []int{1, 2, 3}, Expected: []int{1, 2, 4}},
			Cause:  cause,
		},
		History: `{"Spend":3}`,
	}
	text := err.Error()
	for _, part := range []string{
		`quota violated at checkpoint "balance" (law: no overdraft).`,
		"Law: spend never overdraws", "Difference: below zero",
		"Actual:   [1,2,3]\nExpected: [1,2,4]\n               ^ first difference",
		`History: {"Spend":3}`, "Authority: ADR 7", "Known limits: one account", "Cause: connection reset",
	} {
		if !strings.Contains(text, part) {
			t.Errorf("the failure lacks %q:\n%s", part, text)
		}
	}
	if !errors.Is(err, cause) {
		t.Error("the failure does not unwrap to its cause")
	}
}

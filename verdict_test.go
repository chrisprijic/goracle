package goracle_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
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

// The mark under two values comes from their whole encodings, never from
// the text shown, which may be cut or may describe a value that has none.
func TestViolationErrorComparesWholeEncodings(t *testing.T) {
	long := strings.Repeat("λ", 1200)
	for _, c := range []struct {
		actual, expected any
		want             string
	}{
		{long + "a", long + "b", "the encodings first differ at byte 2401, past the text shown"},
		{make(chan int), make(chan int), "a side has no encoding, so no first difference is marked"},
		{1, 1.0, "the encodings are equal; the values are a int and a float64"},
	} {
		err := &goracle.ViolationError{Violation: goracle.Violation{Values: &goracle.Values{Actual: c.actual, Expected: c.expected}}}
		if text := err.Error(); !strings.Contains(text, "\n          "+c.want+"\n") {
			t.Errorf("%T: the failure lacks %q:\n%s", c.actual, c.want, text)
		}
	}
}

type mute struct{}

func (mute) Error() string { panic("no text") }

// A panic value prints without running into itself or a method that
// panics.
// A recorded nil, such as a nil error, reads as the zero value of a type
// nil can stand for. Read as an int it still panics.
func TestObservedReadsNilAsTheZeroValue(t *testing.T) {
	trace := goracle.Trace{{Checkpoint: "x", Value: nil}}
	e, a, p, s := goracle.Observed[error](trace, "x"), goracle.Observed[any](trace, "x"), goracle.Observed[*int](trace, "x"), goracle.Observed[[]int](trace, "x")
	if len(e) != 1 || e[0] != nil || len(a) != 1 || a[0] != nil || len(p) != 1 || p[0] != nil || len(s) != 1 || s[0] != nil {
		t.Fatalf("got %v %v %v %v, want one nil each", e, a, p, s)
	}
	defer func() {
		if r := recover(); !strings.Contains(fmt.Sprint(r), `observation 0 ("x") holds <nil>, not int`) {
			t.Fatalf("got %v, want a panic for nil read as an int", r)
		}
	}()
	goracle.Observed[int](trace, "x")
}

func TestPanicErrorPrintsAnyValue(t *testing.T) {
	self := map[string]any{}
	self["self"] = self
	for _, c := range []struct {
		value any
		want  string
	}{
		{"boom", "driver panicked: boom\n"},
		{errors.New("db closed"), "driver panicked: db closed\n"},
		{mute{}, "driver panicked: github.com/chrisprijic/goracle_test.mute{}\n"},
		{self, "<cycle>"},
	} {
		if text := (&goracle.PanicError{Phase: "driver", Value: c.value}).Error(); !strings.Contains(text, c.want) {
			t.Errorf("got %q, want it to hold %q", text, c.want)
		}
	}
}

func TestForwardCut(t *testing.T) {
	cuts := []int{0, 1, 0, 2}
	equal := func(a, b int) bool { return a == b }
	if goracle.ForwardCut(cuts, 0, 1, equal) != 2 || goracle.ForwardCut(cuts, 1, 2, equal) != -1 {
		t.Fatal("a later observation can skip states but cannot go back")
	}
}

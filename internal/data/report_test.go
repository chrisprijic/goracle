package data_test

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/chrisprijic/goracle/internal/data"
)

type drawn struct {
	Name   string
	Lines  []int
	Notify func(int)
	Feed   chan int
	Shown  loud
	Err    error
	Tags   map[string]int
	next   *drawn
}

// A generated history that is not data still prints, without calling any
// of its methods, so a String method that panics cannot hide a failure.
func TestInspectPrintsWhatIsNotData(t *testing.T) {
	v := &drawn{
		Name:  "a\xff",
		Lines: []int{1, 2},
		Shown: loud{3},
		Err:   loudErr{4},
		Tags:  map[string]int{"b": 2, "a": 1},
	}
	v.next = v
	got := data.Inspect(v)
	const pkg = "github.com/chrisprijic/goracle/internal/data_test."
	want := "&" + pkg + `drawn{Name: "a\xff", Lines: []int{1, 2}, Notify: <func func(int)>, ` +
		`Feed: <chan chan int>, Shown: ` + pkg + `loud{X: 3}, Err: ` + pkg + `loudErr{Code: 4}, ` +
		`Tags: map[string]int{"a": 1, "b": 2}, next: <cycle>}`
	if got != want {
		t.Fatalf("Inspect\n got: %s\nwant: %s", got, want)
	}
	if got := data.Inspect([]any{nil, []int(nil), (*int)(nil), 1.5}); got != `[]interface {}{nil, []int(nil), (*int)(nil), 1.5}` {
		t.Fatalf("nil forms: %s", got)
	}
}

func TestInspectStaysWithinTheDisplayLimit(t *testing.T) {
	got := data.Inspect(make([]string, 1_000_000))
	if len(got) > 2000 || !strings.HasSuffix(got, "…") || !utf8.ValidString(got) {
		t.Fatalf("got %d bytes ending %q", len(got), got[len(got)-10:])
	}
}

// Inspect renders a map's keys before it sorts them. Keys that share
// structure used to render once per path, each with a fresh limit, so a
// value of a few hundred bytes took exponential work.
func TestInspectBoundsTheWorkOfMapKeys(t *testing.T) {
	type tree map[*tree]func()
	var v tree
	for range 14 {
		x, y := v, v
		v = tree{&x: nil, &y: nil}
	}
	if allocs := testing.AllocsPerRun(1, func() { data.Inspect(v) }); allocs > 10_000 {
		t.Fatalf("Inspect made %.0f allocations", allocs)
	}
	if a, b := data.Inspect(v), data.Inspect(v); a != b {
		t.Fatalf("Inspect changed between calls\n%s\n%s", a, b)
	}
}

// Determinism compares frames and evidence hashes them, so a frame must
// change with each of its parts, and no frame may be a prefix of another:
// a run of frames then splits only one way.
func TestFrameSeparatesEachPart(t *testing.T) {
	type obs struct {
		cp string
		v  any
	}
	frames := map[string][]byte{}
	for _, o := range []obs{
		{"total", 1},
		{"total", int64(1)},
		{"total", 2},
		{"tota", 1},
		{"", 1},
		{"total", nil},
		{"total", []int(nil)},
		{"total", []int{}},
		{"a", "bc"},
		{"ab", "c"},
	} {
		b, err := data.Frame(o.cp, o.v)
		if err != nil {
			t.Fatal(err)
		}
		again, _ := data.Frame(o.cp, o.v)
		if !bytes.Equal(b, again) {
			t.Fatalf("Frame(%q, %#v) is not stable", o.cp, o.v)
		}
		for name, other := range frames {
			if bytes.HasPrefix(b, other) || bytes.HasPrefix(other, b) {
				t.Fatalf("Frame(%q, %#v) and %s overlap", o.cp, o.v, name)
			}
		}
		frames[data.Inspect(o)] = b
	}
	if _, err := data.Frame("x", make(chan int)); err == nil {
		t.Fatal("Frame accepted a value that is not data")
	}
}

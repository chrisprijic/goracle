package data_test

import (
	"bytes"
	"runtime"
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

// A report calls Inspect on whatever a generated history holds, so its
// work must stay bounded whatever the value. Each value here once took work
// in proportion to its size or worse: map keys that share structure, a
// chain of map keys 100,000 deep, a map of a million entries and a string
// of 8 MiB.
func TestInspectBoundsItsWork(t *testing.T) {
	type tree map[*tree]func()
	var shared, chain tree
	for range 14 {
		x, y := shared, shared
		shared = tree{&x: nil, &y: nil}
	}
	for range 100_000 {
		prev := chain
		chain = tree{&prev: nil}
	}
	wide := make(map[int]func(), 1_000_000)
	for i := range 1_000_000 {
		wide[i] = nil
	}
	long := struct {
		S string
		F func()
	}{S: strings.Repeat("a", 8<<20)}
	for name, v := range map[string]any{"shared keys": shared, "deep keys": chain, "a million entries": wide, "a long string": long} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		a := data.Inspect(v)
		runtime.ReadMemStats(&after)
		if n := after.TotalAlloc - before.TotalAlloc; n > 8<<20 {
			t.Errorf("%s: Inspect allocated %d bytes", name, n)
		}
		if b := data.Inspect(v); a != b {
			t.Errorf("%s: Inspect changed between calls\n%s\n%s", name, a, b)
		}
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

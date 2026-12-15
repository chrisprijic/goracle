package data_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	mrand "math/rand"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/chrisprijic/goracle/internal/data"
)

type Op interface{ isOp() }

type Deposit struct{ Amount int }

func (Deposit) isOp() {}

type Withdraw struct{ Amount int }

func (*Withdraw) isOp() {}

type node struct {
	Value int
	Next  *node
}

type history struct {
	Items  []int
	Ledger map[string][]int
	Limit  *int
	Ops    []Op
	Err    error
}

type pair struct{ A, B *node }

// Badge is embedded through two aliases, whose field names tell the two
// structs apart.
type Badge struct{ X int }

type (
	East = Badge
	West = Badge
)

type withErr struct{ Err error }

// loud panics in every method a codec could be tempted to call.
type loud struct{ X int }

func (loud) MarshalJSON() ([]byte, error) { panic("MarshalJSON ran") }
func (*loud) UnmarshalJSON([]byte) error  { panic("UnmarshalJSON ran") }
func (loud) MarshalText() ([]byte, error) { panic("MarshalText ran") }
func (loud) String() string               { panic("String ran") }
func (loud) GoString() string             { panic("GoString ran") }
func (loud) IsZero() bool                 { panic("IsZero ran") }

type loudErr struct{ Code int }

func (loudErr) Error() string { panic("Error ran") }

var errOver = errors.New("over budget")

func pathOf(t *testing.T, err error) string {
	t.Helper()
	var de *data.Error
	if !errors.As(err, &de) {
		t.Fatalf("want a *data.Error, got %T: %v", err, err)
	}
	return de.Path
}

func TestCloneIsolatesTheCopy(t *testing.T) {
	limit := 10
	src := history{
		Items:  []int{1, 2},
		Ledger: map[string][]int{"alice": {3}},
		Limit:  &limit,
		Ops:    []Op{Deposit{5}, &Withdraw{2}},
	}
	got, err := data.Clone(src)
	if err != nil {
		t.Fatal(err)
	}
	src.Items[0] = 99
	src.Ledger["alice"][0] = 99
	src.Ledger["bob"] = nil
	*src.Limit = 99
	src.Ops[1].(*Withdraw).Amount = 99
	want := history{
		Items:  []int{1, 2},
		Ledger: map[string][]int{"alice": {3}},
		Limit:  new(int),
		Ops:    []Op{Deposit{5}, &Withdraw{2}},
	}
	*want.Limit = 10
	if !data.Equal(got, want) {
		t.Fatalf("clone changed with its source: %s", data.Display(got))
	}
}

func TestCloneKeepsSharingAndSpecialFloats(t *testing.T) {
	shared := &node{Value: 1}
	got, err := data.Clone(pair{shared, shared})
	if err != nil {
		t.Fatal(err)
	}
	if got.A != got.B || got.A == shared {
		t.Fatalf("want one new node shared by A and B, got A=%p B=%p source=%p", got.A, got.B, shared)
	}
	m := map[string]int{"k": 1}
	maps, err := data.Clone([]map[string]int{m, m})
	if err != nil {
		t.Fatal(err)
	}
	maps[0]["k"] = 2
	if maps[1]["k"] != 2 || m["k"] != 1 {
		t.Fatal("want the two map references to share one new map")
	}
	floats, err := data.Clone([]float64{math.NaN(), math.Copysign(0, -1), math.Inf(-1)})
	if err != nil {
		t.Fatal(err)
	}
	if !math.IsNaN(floats[0]) || !math.Signbit(floats[1]) || !math.IsInf(floats[2], -1) {
		t.Fatalf("special floats changed: %v", floats)
	}
	var nothing any
	if got, err := data.Clone(nothing); err != nil || got != nil {
		t.Fatalf("Clone(nil any) = %v, %v", got, err)
	}
}

func TestCloneSharesErrorsSoSentinelsStillMatch(t *testing.T) {
	src := withErr{Err: fmt.Errorf("spend 5: %w", errOver)}
	got, err := data.Clone(src)
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(got.Err, errOver) {
		t.Fatal("errors.Is lost the sentinel through Clone")
	}
}

func TestCloneRejectsWhatIsNotDataWithItsPath(t *testing.T) {
	cyclic := &node{}
	cyclic.Next = cyclic
	selfMap := map[string]any{}
	selfMap["self"] = selfMap
	selfSlice := make([]any, 1)
	selfSlice[0] = selfSlice
	type hiddenTag struct {
		X int `json:"-"`
	}
	type inner struct{ I int }
	type embedsPointer struct{ *inner }
	cases := []struct {
		name  string
		value any
		path  string
	}{
		{"func field", struct{ F func() }{}, "F"},
		{"channel in an interface", []any{1, make(chan int)}, "[1]"},
		{"pointer cycle", cyclic, "Next"},
		{"map cycle", selfMap, `["self"]`},
		{"slice cycle", selfSlice, "[0]"},
		{"nonzero json:\"-\" field", hiddenTag{X: 1}, "X"},
		{"unexported embedded pointer", embedsPointer{&inner{1}}, "inner"},
		{"complex number", map[string]complex128{"z": 1i}, `["z"]`},
		{"-0 in an unexported field", struct{ f float64 }{math.Copysign(0, -1)}, "f"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := data.Clone(c.value)
			if err == nil {
				t.Fatalf("Clone accepted %s", c.name)
			}
			if got := pathOf(t, err); got != c.path {
				t.Fatalf("path = %q, want %q (%v)", got, c.path, err)
			}
			if _, err := data.Encode(c.value); err == nil {
				t.Fatalf("Encode accepted what Clone rejected")
			}
		})
	}
}

// A nonzero time.Time names itself, also when a struct embeds it, where
// it would otherwise read as a field that JSON hides.
func TestTimeIsNotData(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		value any
		path  string
	}{
		{struct{ Log []any }{[]any{now}}, "Log[0]"},
		{struct{ time.Time }{now}, "Time"},
		{struct{ At struct{ *time.Time } }{struct{ *time.Time }{&now}}, "At.Time"},
	} {
		_, err := data.Encode(c.value)
		if want := c.path + ": time.Time is not data; record UnixNano() or a duration instead"; err == nil || err.Error() != want {
			t.Errorf("Encode(%T) = %v, want %s", c.value, err, want)
		}
	}
}

func TestZeroFieldsOutsideTheJSONFormAreData(t *testing.T) {
	type quiet struct {
		X    int
		note string
		Skip []int `json:"-"`
	}
	got, err := data.Clone(quiet{X: 1})
	if err != nil {
		t.Fatal(err)
	}
	if got.X != 1 || got.note != "" || got.Skip != nil {
		t.Fatalf("got %+v", got)
	}
}

// Data deeper than the codec supports fails as a framework limit, never as
// data that is not data, and never compares as equal.
func TestDeepDataFailsAsALimit(t *testing.T) {
	var head *node
	for range 20000 {
		head = &node{Next: head}
	}
	_, err := data.Clone(head)
	var de *data.Error
	if !errors.Is(err, data.ErrLimit) || errors.As(err, &de) {
		t.Fatalf("want a limit error that is not a *data.Error, got %T: %v", err, err)
	}
	for _, other := range []any{head, 0} {
		if eq, err := data.EqualChecked(head, other); eq || !errors.Is(err, data.ErrLimit) {
			t.Fatalf("EqualChecked(head, %T) = %v, %v; want false and the limit", other, eq, err)
		}
	}
	if data.Equal(head, head) {
		t.Fatal("Equal passed a value past the limit")
	}
	deep := strings.Repeat("[", 20000) + strings.Repeat("]", 20000)
	var v any
	if err := data.Decode([]byte(deep), &v); !errors.Is(err, data.ErrLimit) {
		t.Fatalf("Decode of JSON nested 20000 deep: %v", err)
	}
	if err := data.Decode([]byte(`[1,`), &v); errors.Is(err, data.ErrLimit) || pathOf(t, err) != "" {
		t.Fatalf("Decode of short bad JSON: %v", err)
	}
	// An interface adds no level, so a value copied through any is as deep
	// as Encode counts it: here exactly at the limit.
	var edge *node
	for range 5000 {
		edge = &node{Next: edge}
	}
	if _, err := data.Encode(*edge); err != nil {
		t.Fatalf("Encode at the limit: %v", err)
	}
	if _, err := data.Clone[any](*edge); err != nil {
		t.Fatalf("Clone through any at the limit: %v", err)
	}
}

// Go iterates a map in a random order. When several parts of a map are not
// data, the error must not follow that order: a key that is not data comes
// first, a limit before any other key, and then the value of the first key
// in sorted order.
func TestAMapFailsTheSameWayInAnyOrder(t *testing.T) {
	var deep *node
	for range 6000 {
		deep = &node{Next: deep}
	}
	values := map[string]any{"a": make(chan int), "b": deep}
	keys := map[any]bool{make(chan int): true, deep: true}
	for range 100 {
		if _, err := data.Encode(values); errors.Is(err, data.ErrLimit) || pathOf(t, err) != `["a"]` {
			t.Fatalf("Encode of a channel and a deep value: %v", err)
		}
		if eq, err := data.EqualChecked(values, values); !eq || err != nil {
			t.Fatalf("EqualChecked of a map with itself = %v, %v", eq, err)
		}
		if _, err := data.Encode(keys); !errors.Is(err, data.ErrLimit) {
			t.Fatalf("Encode of a channel key and a deep key: %v", err)
		}
	}
}

func TestEqualComparesData(t *testing.T) {
	x := 1
	y := 1
	cases := []struct {
		name string
		a, b any
		want bool
	}{
		{"NaN equals NaN", math.NaN(), math.NaN(), true},
		{"-0 differs from 0", math.Copysign(0, -1), 0.0, false},
		{"map order does not count", map[string]int{"a": 1, "b": 2}, map[string]int{"b": 2, "a": 1}, true},
		{"dynamic types count", []any{1}, []any{1.0}, false},
		{"top-level types count", 1, int64(1), false},
		{"nil and empty slices differ", []int(nil), []int{}, false},
		{"a nil pointer differs from a pointer to zero", (*int)(nil), new(int), false},
		{"pointer sharing does not count", [2]*int{&x, &x}, [2]*int{&x, &y}, true},
		{"errors compare by message", errors.New("x"), errors.New("x"), true},
		{"different messages differ", errors.New("x"), errors.New("y"), false},
		{"wrapped errors compare by chain", fmt.Errorf("a: %w", io.EOF), fmt.Errorf("a: %w", io.EOF), true},
		{"a wrapped error is not a plain one", fmt.Errorf("a: %w", io.EOF), errors.New("a: EOF"), false},
		{"joined errors compare by parts", errors.Join(io.EOF, errOver), errors.Join(io.EOF, errOver), true},
	}
	for _, c := range cases {
		if got, err := data.EqualChecked(c.a, c.b); got != c.want || err != nil {
			t.Errorf("%s: EqualChecked = %v, %v, want %v", c.name, got, err, c.want)
		}
		if got := data.Equal(c.a, c.b); got != c.want {
			t.Errorf("%s: Equal = %v, want %v", c.name, got, c.want)
		}
	}
	ch := make(chan int)
	same, errSame := data.EqualChecked(ch, ch)
	other, errOther := data.EqualChecked(ch, make(chan int))
	if !same || other || errSame != nil || errOther != nil {
		t.Error("values outside the domain should compare with reflect.DeepEqual")
	}
}

func firstID() any {
	type ID int
	return ID(3)
}

func secondID() any {
	type ID int
	return ID(3)
}

// Types that Go prints alike are still different data. A name carries the
// full package path at every level. Reflection cannot tell two
// function-local types of one name apart, so one value may not hold both,
// but each is data on its own, as when two tests each declare a local type.
func TestTypeNamesIdentifyOneType(t *testing.T) {
	a, b := struct{ R *mrand.Rand }{}, struct{ R *rand.Rand }{}
	fa, _ := data.Frame("x", a)
	fb, _ := data.Frame("x", b)
	if bytes.Equal(fa, fb) || data.Equal([]any{a}, []any{b}) {
		t.Fatalf("two types share the frame %q", fa)
	}
	for _, v := range []any{firstID(), secondID()} {
		if _, err := data.Frame("x", v); err != nil {
			t.Fatal(err)
		}
	}
	_, err := data.Encode([]any{firstID(), secondID()})
	if pathOf(t, err) != "[1]" || !strings.Contains(err.Error(), "two types") {
		t.Fatalf("one value with two local types named ID: %v", err)
	}
	if eq, err := data.EqualChecked([]any{firstID()}, []any{secondID()}); eq || err != nil {
		t.Fatalf("two local types named ID: EqualChecked = %v, %v; want false and no error", eq, err)
	}
	if !data.Equal([]any{secondID()}, []any{secondID()}) {
		t.Fatal("a local type named ID differs from itself")
	}
	east, west := struct{ East }{}, struct{ West }{}
	fe, _ := data.Frame("x", east)
	fw, _ := data.Frame("x", west)
	if _, err := data.Encode([]any{east, west}); bytes.Equal(fe, fw) || err != nil {
		t.Fatalf("struct{ East } and struct{ West } share the frame %q: %v", fe, err)
	}
}

func TestNoUserMethodRuns(t *testing.T) {
	values := []any{
		loud{1},
		[]any{loud{2}},
		map[string]loud{"a": {3}},
		withErr{Err: loudErr{4}},
		withErr{Err: fmt.Errorf("%w", loudErr{5})},
	}
	for _, v := range values {
		if _, err := data.Clone(v); err != nil {
			t.Fatal(err)
		}
		if !data.Equal(v, v) {
			t.Fatalf("%s is not equal to itself", data.Display(v))
		}
		data.Display(v)
	}
	b, err := data.Encode(loud{1})
	if err != nil || string(b) != `{"X":1}` {
		t.Fatalf("Encode(loud) = %s, %v", b, err)
	}
	var l loud
	if err := data.Decode(b, &l); err != nil || l.X != 1 {
		t.Fatalf("Decode(loud) = %+v, %v", l, err)
	}
	data.Register[loudErr]()
	b = mustEncode(t, withErr{Err: fmt.Errorf("%w", loudErr{5})})
	var w withErr
	if err := data.Decode(b, &w); err != nil || !bytes.Equal(mustEncode(t, w), b) {
		t.Fatalf("Decode(%s) = %s, %v", b, data.Display(w), err)
	}
	if got := data.Display(struct{ F func() }{}); !strings.Contains(got, "F") {
		t.Fatalf("Display of non-data should name the path: %s", got)
	}
}

func TestDisplay(t *testing.T) {
	if got := data.Display(map[string]int{"b": 1, "a": 2}); got != `{"a":2,"b":1}` {
		t.Fatalf("got %s", got)
	}
	long := data.Display(strings.Repeat("é", 3000))
	if len(long) > 2000 || !strings.HasSuffix(long, "…") || !utf8.ValidString(long) {
		t.Fatalf("want at most 2000 bytes with the ellipsis, cut between runes, got %d bytes", len(long))
	}
	if fits := strings.Repeat("a", 1998); data.Display(fits) != `"`+fits+`"` {
		t.Fatal("an encoding of exactly 2000 bytes was cut")
	}
	if got := data.Display(strings.Repeat("a", 1999)); len(got) != 2000 || !strings.HasSuffix(got, "…") {
		t.Fatalf("an encoding of 2001 bytes became %d bytes", len(got))
	}
	if !strings.HasPrefix(data.Display(make(chan int)), "<chan int") {
		t.Fatalf("got %s", data.Display(make(chan int)))
	}
}

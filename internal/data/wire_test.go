package data_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"unicode/utf8"

	"github.com/chrisprijic/goracle/internal/data"
)

type Embedded struct {
	E1     int
	Shadow string
}

type Extra struct{ P1 bool }

type inner struct{ I1 string }

type Tagged struct {
	ID     string   `json:"id"`
	Note   string   `json:"note,omitempty"`
	Count  int64    `json:",string"`
	Rate   *float64 `json:"rate,string,omitempty"`
	Skip   string   `json:"-"`
	Ratio  float32
	Bytes  []byte
	Labels map[string]int
	ByID   map[int]string
	Next   *Tagged `json:"next,omitempty"`
	Any    any
	Shadow string `json:"Shadow"`
	Embedded
	*Extra
	inner
}

type A struct{ X int }
type B struct{ X int }
type D struct {
	X int `json:"X"`
}
type collide struct {
	A
	B
	Y int
}
type tagWins struct {
	D
	B
}

// jsonCases encode with encoding/json and round trip through it, so Encode
// must write the same bytes and Decode must read them.
func jsonCases() []any {
	rate := 0.25
	n := 7
	pn := &n
	return []any{
		0, -12, int64(math.MinInt64), uint64(math.MaxUint64), uint8(200),
		1.5, 1e21, 1e20, 1e-7, 123456789.0, 5e-324, float32(0.1), float32(1e21), float32(3.4e38),
		math.Copysign(0, -1),
		"", "<a&b>", "line sep", "é", "\x7f", "\b\f\n\t\"\\", true,
		[]int(nil), []int{}, []int{1, 2}, [3]int{1, 2, 3}, []byte{0, 255, 7}, []byte{}, [2]byte{1, 2},
		map[string]int{"b": 1, "a": 2, "<": 3}, map[int]string{10: "x", 9: "y", -1: "z"},
		map[uint8]bool{2: true}, map[string]int(nil),
		&n, &pn, (*int)(nil),
		[]any{"x", 1.5, true, nil, map[string]any{"k": []any{}}},
		map[string]any{},
		Deposit{5},
		Tagged{
			ID: "a", Count: 3, Rate: &rate, Ratio: 0.5, Bytes: []byte("hi"),
			Labels: map[string]int{"z": 1}, ByID: map[int]string{2: "two"},
			Next: &Tagged{ID: "b"}, Any: map[string]any{"n": 1.0},
			Shadow: "outer", Embedded: Embedded{E1: 4}, Extra: &Extra{P1: true}, inner: inner{I1: "in"},
		},
		Tagged{},
		collide{Y: 1},
		tagWins{D: D{X: 2}},
		struct {
			Ptr *int `json:",string"`
		}{&n},
	}
}

func TestEncodeMatchesEncodingJSON(t *testing.T) {
	for _, v := range jsonCases() {
		want, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("json.Marshal(%#v): %v", v, err)
		}
		got, err := data.Encode(v)
		if err != nil {
			t.Fatalf("Encode(%s): %v", want, err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("Encode differs from json.Marshal\n got: %s\nwant: %s", got, want)
		}
		dst := reflect.New(reflect.TypeOf(v))
		if err := data.Decode(want, dst.Interface()); err != nil {
			t.Fatalf("Decode(%s): %v", want, err)
		}
		if !data.Equal(dst.Elem().Interface(), v) {
			t.Errorf("Decode(%s) = %s", want, data.Display(dst.Elem().Interface()))
		}
	}
}

type special struct {
	Float   float64
	Single  float32
	Text    string
	Keys    map[string]int
	ByFloat map[float64]string
	ByPair  map[[2]int]string
	ByAny   map[any]int
	Values  []any
	Err     error
	Errs    []error
	Op      any
	Kept    []int   `json:",omitempty"`
	Neg     float64 `json:",omitempty"`
}

func specialValue() special {
	var nilPtr *int
	return special{
		Float:   math.NaN(),
		Single:  float32(math.Inf(-1)),
		Text:    "ok\xffbad",
		Keys:    map[string]int{"\xfe": 1, "fine": 2},
		ByFloat: map[float64]string{math.NaN(): "a", math.Copysign(math.NaN(), -1): "b", math.Inf(1): "c", 1: "d"},
		ByPair:  map[[2]int]string{{1, 2}: "x", {0, 9}: "y"},
		ByAny:   map[any]int{1: 1, "1": 2, 1.0: 3, nil: 4},
		Values: []any{
			1, int8(-2), uint(3), float32(4), "s", []int{1}, map[string]int{"a": 1},
			nil, []any(nil), map[string]any{"$type": "fake", "$value": 1},
			math.NaN(), math.Copysign(0, -1), "\xff", nilPtr, [2]bool{true}, []byte("raw"),
		},
		Err: fmt.Errorf("spend 5: %w", errOver),
		Errs: []error{
			errors.New("plain"),
			fmt.Errorf("%w and %w", io.EOF, io.ErrUnexpectedEOF),
			errors.Join(errors.New("a"), fmt.Errorf("b: %w", io.EOF)),
			nil,
		},
		Op:   map[string]any{"nested": []any{int64(9)}},
		Kept: []int{},
		Neg:  math.Copysign(0, -1),
	}
}

func TestSpecialDataRoundTrips(t *testing.T) {
	v := specialValue()
	b, err := data.Encode(v)
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(b) {
		t.Fatalf("Encode wrote invalid JSON: %s", b)
	}
	var got special
	if err := data.Decode(b, &got); err != nil {
		t.Fatalf("Decode(%s): %v", b, err)
	}
	if !data.Equal(got, v) {
		t.Fatalf("round trip changed the value\n got: %s\nwant: %s", data.Display(got), b)
	}
	again, err := data.Encode(got)
	if err != nil || !bytes.Equal(again, b) {
		t.Fatalf("re-encoding differs\n got: %s\nwant: %s", again, b)
	}
	if !math.IsNaN(got.Float) || !math.IsInf(float64(got.Single), -1) || got.Text != v.Text {
		t.Fatalf("scalars changed: %+v", got)
	}
	if got.Kept == nil || !math.Signbit(got.Neg) {
		t.Fatalf("omitempty dropped data: Kept=%#v Neg=%v", got.Kept, got.Neg)
	}
	if len(got.ByFloat) != 4 || got.ByAny[1.0] != 3 || got.ByAny[1] != 1 {
		t.Fatalf("maps changed: %v %v", got.ByFloat, got.ByAny)
	}
	if _, ok := got.Values[2].(uint); !ok {
		t.Fatalf("Values[2] has type %T, want uint", got.Values[2])
	}
	if got.Err.Error() != "spend 5: over budget" || errors.Unwrap(got.Err).Error() != "over budget" {
		t.Fatalf("Err = %v", got.Err)
	}
}

func TestEncodingIsDeterministic(t *testing.T) {
	first, err := data.Encode(specialValue())
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		b, _ := data.Encode(specialValue())
		if !bytes.Equal(b, first) {
			t.Fatalf("encodings differ\n%s\n%s", b, first)
		}
	}
}

// TestDecodeInAFreshProcess re-runs this test binary to decode and
// re-encode the special value, so no process-local state can make the bytes
// agree.
func TestDecodeInAFreshProcess(t *testing.T) {
	if in := os.Getenv("DATA_CHILD_IN"); in != "" {
		b, err := os.ReadFile(in)
		if err != nil {
			t.Fatal(err)
		}
		var v special
		if err := data.Decode(b, &v); err != nil {
			t.Fatal(err)
		}
		out, err := data.Encode(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(os.Getenv("DATA_CHILD_OUT"), out, 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := data.Encode(specialValue())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	in, out := filepath.Join(dir, "in.json"), filepath.Join(dir, "out.json")
	if err := os.WriteFile(in, want, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestDecodeInAFreshProcess$", "-test.count=1")
	cmd.Env = append(os.Environ(), "DATA_CHILD_IN="+in, "DATA_CHILD_OUT="+out)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child: %v\n%s", err, b)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("child re-encoded differently\n got: %s\nwant: %s", got, want)
	}
}

func TestDecodeRejects(t *testing.T) {
	var ops []Op
	err := data.Decode(mustEncode(t, []Op{Deposit{1}, &Withdraw{2}}), &ops)
	if err == nil || pathOf(t, err) != "[0]" {
		t.Fatalf("a named type in an interface cannot be rebuilt by name: %v", err)
	}
	cases := []struct {
		name string
		in   string
		dst  any
		path string
	}{
		{"unknown field", `{"Amount":1,"Extra":2}`, new(Deposit), ""},
		{"trailing data", `1 2`, new(int), ""},
		{"overflow", `{"Amount":300}`, new(struct{ Amount int8 }), "Amount"},
		{"wrong interface", `{"Err":{"$type":"int","$value":1}}`, new(withErr), "Err"},
		{"untagged error", `{"Err":"boom"}`, new(withErr), "Err"},
		{"bad tag", `[{"$type":"int"}]`, new([]any), "[0]"},
		{"null joined error", `{"Err":{"$type":"*errors.joinError","$value":{"errs":[null]}}}`, new(withErr), "Err.errs[0]"},
		{"wrong array length", `[1]`, new([2]int), ""},
		{"not a pointer", `1`, 0, ""},
	}
	for _, c := range cases {
		err := data.Decode([]byte(c.in), c.dst)
		if err == nil {
			t.Errorf("%s: Decode accepted %s", c.name, c.in)
			continue
		}
		if got := pathOf(t, err); got != c.path {
			t.Errorf("%s: path = %q, want %q (%v)", c.name, got, c.path, err)
		}
	}
}

func TestDecodeReplacesTheDestination(t *testing.T) {
	v := map[string]int{"old": 1}
	if err := data.Decode([]byte(`{"new":2}`), &v); err != nil {
		t.Fatal(err)
	}
	if !data.Equal(v, map[string]int{"new": 2}) {
		t.Fatalf("got %v", v)
	}
}

func mustEncode(t *testing.T, v any) []byte {
	t.Helper()
	b, err := data.Encode(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type fuzzed struct {
	S string
	F float64
	N int64
	M map[string]float64
	A any
}

func FuzzRoundTrip(f *testing.F) {
	f.Add("", 0.0, int64(0))
	f.Add("<&>", math.Copysign(0, -1), int64(math.MinInt64))
	f.Add("\xff\xfe", math.NaN(), int64(-1))
	f.Add(" ", math.Inf(1), int64(1)<<53+1)
	f.Add("$type", 1e21, int64(7))
	f.Fuzz(func(t *testing.T, s string, x float64, n int64) {
		v := fuzzed{S: s, F: x, N: n, M: map[string]float64{s: x}, A: map[string]any{s: x, "n": n}}
		b, err := data.Encode(v)
		if err != nil {
			t.Fatal(err)
		}
		var got fuzzed
		if err := data.Decode(b, &got); err != nil {
			t.Fatalf("Decode(%s): %v", b, err)
		}
		if again, _ := data.Encode(got); !bytes.Equal(again, b) || !data.Equal(got, v) {
			t.Fatalf("round trip changed %s into %s", b, again)
		}
		if utf8.ValidString(s) && !math.IsNaN(x) && !math.IsInf(x, 0) {
			plain := struct {
				S string
				F float64
				N int64
				M map[string]float64
			}{s, x, n, v.M}
			want, _ := json.Marshal(plain)
			if got, _ := data.Encode(plain); !bytes.Equal(got, want) {
				t.Fatalf("Encode differs from json.Marshal\n got: %s\nwant: %s", got, want)
			}
		}
	})
}

type replayTransfer struct{ Amount int }

func TestRegisteredVariant(t *testing.T) {
	data.Register[replayTransfer]()
	var input any = []*replayTransfer{{Amount: 23}}
	b, err := data.Encode(&input)
	if err != nil {
		t.Fatal(err)
	}
	var output any
	if err := data.Decode(b, &output); err != nil {
		t.Fatal(err)
	}
	if output.([]*replayTransfer)[0].Amount != 23 {
		t.Fatal(output)
	}
}

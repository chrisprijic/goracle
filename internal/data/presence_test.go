package data_test

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/internal/data"
)

type presence struct{ P *[]int }

type quietInner struct {
	X int `json:",omitempty"`
}

type embedsQuiet struct{ *quietInner }

type namesQuiet struct {
	*quietInner `json:"inner"`
}

type Quiet struct {
	X int `json:",omitempty"`
}

type EmbedsQuiet struct{ *Quiet }

type Middle struct{ *Quiet }

type EmbedsMiddle struct{ *Middle }

// A non-nil pointer whose target encodes as null would decode as a nil
// pointer, so a driver that branches on presence would replay the other
// branch. Such a value is outside the domain.
func TestNonNilPointerToNilIsNotData(t *testing.T) {
	var nilSlice []int
	var nilPtr *int
	var nilAny any
	var nilMap map[string]int
	cases := []struct {
		name  string
		value any
		path  string
	}{
		{"pointer to a nil slice", presence{P: &nilSlice}, "P"},
		{"pointer to a nil pointer", &nilPtr, ""},
		{"pointer to a nil interface", []*any{&nilAny}, "[0]"},
		{"pointer to a nil map", map[string]*map[string]int{"m": &nilMap}, `["m"]`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := data.Encode(c.value)
			if got := pathOf(t, err); got != c.path {
				t.Fatalf("path = %q, want %q (%v)", got, c.path, err)
			}
			if !strings.Contains(err.Error(), "non-nil pointer to a nil value") {
				t.Fatalf("reason does not explain the rule: %v", err)
			}
			if _, err := data.Clone(c.value); err == nil {
				t.Fatal("Clone accepted what Encode rejects")
			}
		})
	}
}

// P nil and P pointing at an empty slice are different histories, and each
// must replay as itself.
func TestPointerPresenceRoundTrips(t *testing.T) {
	absent := presence{}
	present := presence{P: &[]int{}}
	a, b := mustEncode(t, absent), mustEncode(t, present)
	if bytes.Equal(a, b) {
		t.Fatalf("both encode as %s", a)
	}
	if _, err := data.Encode(&absent.P); err == nil {
		t.Fatal("Encode(&h) accepted a nil h, which it cannot tell from a missing pointer")
	}
	for _, h := range []*[]int{absent.P, present.P} {
		saved, err := data.EncodeTyped(h)
		if err != nil {
			t.Fatal(err)
		}
		var got *[]int
		if err := data.Decode(saved, &got); err != nil || (got == nil) != (h == nil) {
			t.Fatalf("EncodeTyped(%v) = %s decoded as %v, %v", h, saved, got, err)
		}
	}
	var op Op = Deposit{1}
	if typed, err := data.EncodeTyped(op); err != nil || !strings.HasPrefix(string(typed), `{"$type":`) {
		t.Fatalf("EncodeTyped of an interface lost its type tag: %s, %v", typed, err)
	}
	var got presence
	if err := data.Decode(a, &got); err != nil || got.P != nil {
		t.Fatalf("absent decoded as %+v, %v", got, err)
	}
	if err := data.Decode(b, &got); err != nil || got.P == nil || *got.P == nil {
		t.Fatalf("present decoded as %+v, %v", got, err)
	}
}

// Decode allocates an embedded pointer only for a field written through
// it, so a non-nil embedded pointer must write one.
func TestEmbeddedPointerMustWriteAField(t *testing.T) {
	_, err := data.Encode(EmbedsQuiet{Quiet: &Quiet{}})
	if got := pathOf(t, err); got != "Quiet" || !strings.Contains(err.Error(), "embedded pointer") {
		t.Fatalf("got path %q: %v", got, err)
	}
	for _, v := range []EmbedsMiddle{{Middle: &Middle{}}, {Middle: &Middle{Quiet: &Quiet{}}}} {
		_, err = data.Encode(v)
		if got := pathOf(t, err); got != "Middle" {
			t.Fatalf("nested: got path %q: %v", got, err)
		}
	}
	// Reflection cannot set an unexported embedded pointer, with a JSON
	// name or without, so Clone would drop it and Decode could not set it.
	for _, v := range []any{embedsQuiet{quietInner: &quietInner{X: 1}}, namesQuiet{quietInner: &quietInner{X: 1}}} {
		if _, err := data.Clone(v); err == nil {
			t.Fatalf("Clone accepted the unexported embedded pointer of %T", v)
		}
	}
	var named namesQuiet
	if err := data.Decode([]byte(`{"inner":{"X":1}}`), &named); pathOf(t, err) != "quietInner" {
		t.Fatalf("Decode set an unexported embedded pointer: %v", err)
	}
	for _, v := range []any{
		EmbedsQuiet{},
		EmbedsQuiet{Quiet: &Quiet{X: 1}},
		EmbedsMiddle{Middle: &Middle{Quiet: &Quiet{X: 2}}},
	} {
		b := mustEncode(t, v)
		got := reflect.New(reflect.TypeOf(v))
		if err := data.Decode(b, got.Interface()); err != nil {
			t.Fatalf("Decode(%s): %v", b, err)
		}
		if !reflect.DeepEqual(got.Elem().Interface(), v) {
			t.Fatalf("%s decoded as %+v, want %+v", b, got.Elem().Interface(), v)
		}
	}
}

// Package data copies, compares, encodes, and displays the values that
// oracle histories and observations hold.
//
// One canonical JSON encoding defines the data domain. A value is data when
// Encode accepts it, and two values of one type are equal when their
// encodings are the same bytes. Ordinary values encode exactly as
// encoding/json encodes them. NaN, infinities, invalid UTF-8, maps that JSON
// objects cannot key, and interface values whose dynamic type JSON loses use
// the extra forms that docs/data.md describes.
//
// No function here calls a method of the value it reads, so MarshalJSON,
// String, Error, and IsZero methods never run.
package data

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"unicode/utf8"
)

// Error reports a value outside the data domain, or bytes that Decode
// rejects. Path locates the part in Go syntax, such as Ops[2].Amount, and is
// empty for the value itself.
type Error struct {
	Path   string
	Reason string
}

func (e *Error) Error() string {
	if e.Path == "" {
		return e.Reason
	}
	return e.Path + ": " + e.Reason
}

func fail(reason string) error { return &Error{Reason: reason} }

// ErrLimit is wrapped by every error that reports a value deeper or larger
// than the codec supports. Such a value is not shown to be outside the data
// domain, so a limit is never a *Error: errors.Is(err, ErrLimit) tells the
// two apart.
var ErrLimit = errors.New("the value is deeper or larger than the framework's encoding limit")

// errTooDeep is the codec's one limit: nesting deeper than maxDepth, in Go
// values when encoding and in JSON arrays and objects when decoding.
var errTooDeep = fmt.Errorf("%w: data nested deeper than %d levels", ErrLimit, maxDepth)

// within prefixes the path of a data error with seg, a field name or an
// index in brackets.
func within(err error, seg string) error {
	e, ok := err.(*Error)
	if !ok {
		return err
	}
	switch {
	case e.Path == "":
		e.Path = seg
	case e.Path[0] == '[':
		e.Path = seg + e.Path
	default:
		e.Path = seg + "." + e.Path
	}
	return err
}

// Clone returns a deep copy of v. Pointers and maps that v shares stay shared
// in the copy. Error values held in interfaces are shared, not copied: Go
// errors are immutable by convention, and sharing keeps errors.Is and
// errors.As working against sentinels.
func Clone[T any](v T) (T, error) {
	src := reflect.ValueOf(&v).Elem()
	if _, err := encode(src); err != nil {
		var zero T
		return zero, err
	}
	out := reflect.New(src.Type())
	c := cloner{seen: make(map[ref]reflect.Value)}
	c.copyValidated(out.Elem(), src)
	return *out.Interface().(*T), nil
}

// Shares reports whether v, which must be data, reaches one pointer or map
// twice. Clone keeps that and an encoding does not, so a decoded v can
// behave otherwise than v although the two are equal.
func Shares[T any](v T) bool {
	src := reflect.ValueOf(&v).Elem()
	c := cloner{seen: make(map[ref]reflect.Value)}
	c.copyValidated(reflect.New(src.Type()).Elem(), src)
	return c.shared
}

// EqualChecked reports whether a and b have the same dynamic type and the
// same canonical encoding. NaN equals NaN, -0 differs from 0, a nil slice
// differs from an empty one, a nil pointer differs from a pointer to a zero
// value, and map order and pointer sharing do not count. Every interface
// inside counts its dynamic type too, also when two function-local types
// share its name in the encoding. When either value is past the codec's
// limit, the comparison returns that error, whatever the types, because an
// encoding the codec cannot finish must never pass as equal or as
// different. Otherwise, when either value is outside the domain, the two
// compare with reflect.DeepEqual.
func EqualChecked(a, b any) (bool, error) {
	x, y := encoder{open: make(map[ref]bool)}, encoder{open: make(map[ref]bool)}
	errA, errB := x.value(reflect.ValueOf(a), false), y.value(reflect.ValueOf(b), false)
	for _, err := range []error{errA, errB} {
		if errors.Is(err, ErrLimit) {
			return false, err
		}
	}
	if errA != nil || errB != nil {
		return reflect.DeepEqual(a, b), nil
	}
	return reflect.TypeOf(a) == reflect.TypeOf(b) && bytes.Equal(x.buf, y.buf) && maps.Equal(x.names, y.names), nil
}

// Equal is EqualChecked for callers that cannot return an error. A value
// past the codec's limit is never equal to anything, itself included.
func Equal(a, b any) bool {
	eq, _ := EqualChecked(a, b)
	return eq
}

// Encode returns the canonical encoding of v under its dynamic type. To keep
// an interface type such as error or a history interface, use EncodeTyped.
func Encode(v any) ([]byte, error) {
	return encode(reflect.ValueOf(v))
}

// EncodeTyped returns the canonical encoding of v under its static type T,
// so a T that is an interface keeps its type tag at the top level. It is
// the encoding Decode reads back into a variable of type T, which makes it
// the one to save a history with. A nil T encodes as null. Encode(&v)
// would instead reject a nil v, because a non-nil pointer to a nil value is
// not data.
func EncodeTyped[T any](v T) ([]byte, error) {
	return encode(reflect.ValueOf(&v).Elem())
}

// Decode replaces the value that dst points to with the value that b
// encodes. It accepts what Encode produces and the output of json.Marshal
// for ordinary data. Unknown fields, trailing bytes, and type names this
// process cannot build are errors.
func Decode(b []byte, dst any) error {
	return decodeInto(b, dst)
}

// Frame returns the bytes that stand for one observation in a comparison or
// a digest: the checkpoint, the full name of v's dynamic type, and v's
// canonical encoding, each preceded by its length as a uvarint. A sequence
// of frames splits only one way, so two sequences of observations have the
// same bytes only when their observations are equal, or differ only in
// function-local types of one name, which EqualChecked tells apart.
func Frame(cp string, v any) ([]byte, error) {
	enc, err := Encode(v)
	if err != nil {
		return nil, err
	}
	t := typeName(reflect.TypeOf(v))
	b := make([]byte, 0, 3*binary.MaxVarintLen64+len(cp)+len(t)+len(enc))
	for _, part := range [][]byte{[]byte(cp), []byte(t), enc} {
		b = binary.AppendUvarint(b, uint64(len(part)))
		b = append(b, part...)
	}
	return b, nil
}

// displayLimit caps the text of Display and Inspect, in bytes, the ellipsis
// included.
const displayLimit = 2000

// Display renders v for a report. It returns the encoding of data, and a
// description of the problem for anything else. It never panics.
func Display(v any) string {
	b, err := Encode(v)
	if err != nil {
		return Cap("<" + typeName(reflect.TypeOf(v)) + ": " + err.Error() + ">")
	}
	return Cap(b)
}

// Cap returns b whole when it fits in the 2000 bytes of Display and
// Inspect. Otherwise it cuts b on a rune boundary so that the text and its
// ellipsis fit.
func Cap[T string | []byte](b T) string {
	if len(b) <= displayLimit {
		return string(b)
	}
	cut := displayLimit - len("…")
	for cut > 0 && !utf8.RuneStart(b[cut]) {
		cut--
	}
	return string(b[:cut]) + "…"
}

// ref identifies a pointer, map, or slice while it is being read: its
// address, its type, and for a slice its length.
type ref struct {
	at  uintptr
	typ reflect.Type
	n   int
}

// cloner copies values that encode has already accepted, so it needs no
// checks of its own.
type cloner struct {
	seen map[ref]reflect.Value
	// shared says the copy met a value in seen again.
	shared bool
}

func (c *cloner) copyValidated(dst, src reflect.Value) {
	switch src.Kind() {
	case reflect.Pointer:
		if src.IsNil() {
			return
		}
		r := ref{src.Pointer(), src.Type(), 0}
		if p, ok := c.seen[r]; ok {
			c.shared = true
			dst.Set(p)
			return
		}
		p := reflect.New(src.Type().Elem())
		c.seen[r] = p
		c.copyValidated(p.Elem(), src.Elem())
		dst.Set(p)
	case reflect.Map:
		if src.IsNil() {
			return
		}
		r := ref{src.Pointer(), src.Type(), 0}
		if m, ok := c.seen[r]; ok {
			c.shared = true
			dst.Set(m)
			return
		}
		m := reflect.MakeMapWithSize(src.Type(), src.Len())
		c.seen[r] = m
		for it := src.MapRange(); it.Next(); {
			k := reflect.New(src.Type().Key()).Elem()
			v := reflect.New(src.Type().Elem()).Elem()
			c.copyValidated(k, it.Key())
			c.copyValidated(v, it.Value())
			m.SetMapIndex(k, v)
		}
		dst.Set(m)
	case reflect.Interface:
		if src.IsNil() {
			return
		}
		inner := src.Elem()
		if inner.Type().Implements(errorType) {
			dst.Set(src)
			return
		}
		v := reflect.New(inner.Type()).Elem()
		c.copyValidated(v, inner)
		dst.Set(v)
	case reflect.Slice:
		if src.IsNil() {
			return
		}
		s := reflect.MakeSlice(src.Type(), src.Len(), src.Len())
		if src.Type().Elem().Kind() == reflect.Uint8 {
			reflect.Copy(s, src)
		} else {
			for i := range src.Len() {
				c.copyValidated(s.Index(i), src.Index(i))
			}
		}
		dst.Set(s)
	case reflect.Array:
		for i := range src.Len() {
			c.copyValidated(dst.Index(i), src.Index(i))
		}
	case reflect.Struct:
		for i := range src.NumField() {
			f := src.Type().Field(i)
			if f.IsExported() || f.Anonymous && f.Type.Kind() == reflect.Struct {
				c.copyValidated(dst.Field(i), src.Field(i))
			}
		}
	default:
		dst.Set(src)
	}
}

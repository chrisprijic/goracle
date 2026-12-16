package data

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// maxDepth bounds nesting so that deep data fails with an error instead of
// exhausting the goroutine stack, which Go cannot recover from.
const maxDepth = 10000

func encode(v reflect.Value) ([]byte, error) {
	e := encoder{open: make(map[ref]bool)}
	if err := e.value(v, false); err != nil {
		return nil, err
	}
	return e.buf, nil
}

type encoder struct {
	buf   []byte
	open  map[ref]bool
	depth int
	// names maps each type name the value's tags wrote to its type, so one
	// value cannot hold two function-local types of one name.
	names map[string]reflect.Type
}

// value appends the encoding of v. It reads v only through reflection, so it
// works on values reached through unexported fields and runs no methods.
func (e *encoder) value(v reflect.Value, quoted bool) error {
	// An interface adds no level: it always holds a concrete value, and
	// counting it would make a value copied through any deeper than Encode
	// counts the same value.
	if v.Kind() == reflect.Interface {
		return e.iface(v)
	}
	e.depth++
	defer func() { e.depth-- }()
	if e.depth > maxDepth {
		return errTooDeep
	}
	if !v.IsValid() {
		e.buf = append(e.buf, "null"...)
		return nil
	}
	switch v.Kind() {
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64, reflect.String:
		e.scalar(v, quoted)
		return nil
	case reflect.Pointer:
		if v.IsNil() {
			e.buf = append(e.buf, "null"...)
			return nil
		}
		if stdErrors[v.Type()] {
			return e.opaque(v.Elem())
		}
		if encodesNull(v.Elem()) {
			return fail("a non-nil pointer to a nil value is not data: its encoding cannot tell it from a nil pointer")
		}
		return e.enter(ref{v.Pointer(), v.Type(), 0}, func() error { return e.value(v.Elem(), quoted) })
	case reflect.Slice:
		if v.IsNil() {
			e.buf = append(e.buf, "null"...)
			return nil
		}
		if v.Type().Elem().Kind() == reflect.Uint8 {
			e.buf = append(e.buf, '"')
			e.buf = base64.StdEncoding.AppendEncode(e.buf, v.Bytes())
			e.buf = append(e.buf, '"')
			return nil
		}
		if v.Len() == 0 {
			e.buf = append(e.buf, "[]"...)
			return nil
		}
		return e.enter(ref{v.Pointer(), v.Type(), v.Len()}, func() error { return e.array(v) })
	case reflect.Array:
		return e.array(v)
	case reflect.Map:
		if v.IsNil() {
			e.buf = append(e.buf, "null"...)
			return nil
		}
		return e.enter(ref{v.Pointer(), v.Type(), 0}, func() error { return e.mapValue(v) })
	case reflect.Struct:
		return e.structValue(v)
	case reflect.Complex64, reflect.Complex128:
		return fail("a complex number is not data")
	case reflect.Chan:
		return fail("a channel is not data")
	case reflect.Func:
		return fail("a func is not data")
	default:
		return fail("an unsafe.Pointer is not data")
	}
}

// encodesNull reports whether v encodes as null.
func encodesNull(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Map:
		return v.IsNil()
	}
	return false
}

// enter runs body with r marked open, so that meeting r again inside body is
// a cycle. Shared data that is not a cycle is read once per path.
func (e *encoder) enter(r ref, body func() error) error {
	if e.open[r] {
		return fail("a cycle is not data")
	}
	e.open[r] = true
	defer delete(e.open, r)
	return body()
}

func (e *encoder) scalar(v reflect.Value, quoted bool) {
	start := len(e.buf)
	switch v.Kind() {
	case reflect.Bool:
		e.buf = strconv.AppendBool(e.buf, v.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		e.buf = strconv.AppendInt(e.buf, v.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		e.buf = strconv.AppendUint(e.buf, v.Uint(), 10)
	case reflect.Float32, reflect.Float64:
		e.buf = appendFloat(e.buf, v.Float(), v.Type().Bits())
	case reflect.String:
		e.buf = appendString(e.buf, v.String())
	}
	if quoted {
		// The json ",string" option wraps the encoding in a JSON string.
		inner := string(e.buf[start:])
		e.buf = appendString(e.buf[:start], inner)
	}
}

// appendFloat writes a finite float as encoding/json does, -0 included, and
// a NaN or an infinity as a JSON string that strconv.ParseFloat reads back.
func appendFloat(b []byte, f float64, bits int) []byte {
	switch {
	case math.IsNaN(f):
		return append(b, `"NaN"`...)
	case math.IsInf(f, 1):
		return append(b, `"+Inf"`...)
	case math.IsInf(f, -1):
		return append(b, `"-Inf"`...)
	}
	var out []byte
	if bits == 32 {
		out, _ = json.Marshal(float32(f))
	} else {
		out, _ = json.Marshal(f)
	}
	return append(b, out...)
}

// appendString writes valid UTF-8 as encoding/json does, and other strings
// as an array of their bytes, because a JSON string cannot hold them.
func appendString(b []byte, s string) []byte {
	if utf8.ValidString(s) {
		out, _ := json.Marshal(s)
		return append(b, out...)
	}
	b = append(b, '[')
	for i := range len(s) {
		if i > 0 {
			b = append(b, ',')
		}
		b = strconv.AppendUint(b, uint64(s[i]), 10)
	}
	return append(b, ']')
}

func (e *encoder) array(v reflect.Value) error {
	e.buf = append(e.buf, '[')
	for i := range v.Len() {
		if i > 0 {
			e.buf = append(e.buf, ',')
		}
		if err := e.value(v.Index(i), false); err != nil {
			return within(err, "["+strconv.Itoa(i)+"]")
		}
	}
	e.buf = append(e.buf, ']')
	return nil
}

// iface writes a nil interface as null, an empty interface holding what
// json.Unmarshal would rebuild as itself, and anything else tagged with its
// dynamic type.
func (e *encoder) iface(v reflect.Value) error {
	if v.IsNil() {
		e.buf = append(e.buf, "null"...)
		return nil
	}
	inner := v.Elem()
	if v.NumMethod() == 0 && natural(inner) {
		return e.value(inner, false)
	}
	name := typeName(inner.Type())
	if t, ok := e.names[name]; ok && t != inner.Type() {
		return fail("two types share the name " + name + ", which reflection cannot tell apart")
	}
	if e.names == nil {
		e.names = make(map[string]reflect.Type)
	}
	e.names[name] = inner.Type()
	e.buf = append(e.buf, `{"$type":`...)
	e.buf = appendString(e.buf, name)
	e.buf = append(e.buf, `,"$value":`...)
	if err := e.value(inner, false); err != nil {
		return err
	}
	e.buf = append(e.buf, '}')
	return nil
}

// natural reports whether the plain encoding of v, read into an empty
// interface, rebuilds v with its dynamic type.
func natural(v reflect.Value) bool {
	switch v.Type() {
	case boolType:
		return true
	case float64Type:
		return !math.IsNaN(v.Float()) && !math.IsInf(v.Float(), 0)
	case stringType:
		return utf8.ValidString(v.String())
	case anySliceType:
		return !v.IsNil()
	case anyMapType:
		if v.IsNil() {
			return false
		}
		for it := v.MapRange(); it.Next(); {
			if k := it.Key().String(); k == "$type" || !utf8.ValidString(k) {
				return false
			}
		}
		return true
	}
	return false
}

type entry struct {
	key    string // the object key, in object form
	k, v   []byte
	kv, vv reflect.Value
}

// mapValue writes an object when encoding/json could, with keys sorted as
// encoding/json sorts them, and otherwise an array of [key, value] pairs
// sorted by their encodings. It encodes every key and sorts the entries
// before it encodes a value, so the error it returns does not follow Go's
// random map order: among keys that are not data, a limit comes first and
// then the error text decides, and otherwise the value of the first key in
// order decides.
func (e *encoder) mapValue(v reflect.Value) error {
	object := objectKeys(v)
	entries := make([]entry, 0, v.Len())
	var keyErrs []error
	for it := v.MapRange(); it.Next(); {
		en := entry{kv: it.Key(), vv: it.Value()}
		if object {
			en.key = objectKey(en.kv)
		} else if b, err := e.sub(en.kv); err != nil {
			keyErrs = append(keyErrs, within(err, "[<map key>]"))
		} else {
			en.k = b
		}
		entries = append(entries, en)
	}
	if len(keyErrs) > 0 {
		for _, err := range keyErrs {
			if errors.Is(err, ErrLimit) {
				return err
			}
		}
		return slices.MinFunc(keyErrs, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
	}
	order := func(a, b entry) int {
		return cmp.Or(strings.Compare(a.key, b.key), bytes.Compare(a.k, b.k), bytes.Compare(a.v, b.v))
	}
	slices.SortFunc(entries, order)
	for i, en := range entries {
		b, err := e.sub(en.vv)
		if err != nil {
			return within(err, "["+keyText(en.kv)+"]")
		}
		entries[i].v = b
	}
	if object {
		e.buf = append(e.buf, '{')
		for i, en := range entries {
			if i > 0 {
				e.buf = append(e.buf, ',')
			}
			e.buf = appendString(e.buf, en.key)
			e.buf = append(e.buf, ':')
			e.buf = append(e.buf, en.v...)
		}
		e.buf = append(e.buf, '}')
		return nil
	}
	// Keys with one encoding, such as two pointers to equal values, sort
	// by their values.
	slices.SortFunc(entries, order)
	e.buf = append(e.buf, '[')
	for i, en := range entries {
		if i > 0 {
			e.buf = append(e.buf, ',')
		}
		e.buf = append(e.buf, '[')
		e.buf = append(e.buf, en.k...)
		e.buf = append(e.buf, ',')
		e.buf = append(e.buf, en.v...)
		e.buf = append(e.buf, ']')
	}
	e.buf = append(e.buf, ']')
	return nil
}

// sub encodes v on its own, for sorting.
func (e *encoder) sub(v reflect.Value) ([]byte, error) {
	saved := e.buf
	e.buf = nil
	err := e.value(v, false)
	out := e.buf
	e.buf = saved
	return out, err
}

// objectKeys reports whether a map's keys can be JSON object keys: integers,
// or strings that are all valid UTF-8.
func objectKeys(v reflect.Value) bool {
	switch v.Type().Key().Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return true
	case reflect.String:
		for it := v.MapRange(); it.Next(); {
			if !utf8.ValidString(it.Key().String()) {
				return false
			}
		}
		return true
	}
	return false
}

func objectKey(k reflect.Value) string {
	switch k.Kind() {
	case reflect.String:
		return k.String()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(k.Int(), 10)
	}
	return strconv.FormatUint(k.Uint(), 10)
}

func keyText(k reflect.Value) string {
	if b, err := encode(k); err == nil {
		return string(b)
	}
	return "<map key>"
}

// timeAdvice is the reason a nonzero time.Time is not data, alone or
// embedded.
const timeAdvice = "time.Time is not data; record UnixNano() or a duration instead"

func (e *encoder) structValue(v reflect.Value) error {
	f := formOf(v.Type())
	for _, h := range f.hidden {
		if hv, ok := fieldAt(v, h.index); ok && !IsZero(hv) {
			if v.Type() == timeType {
				return fail(timeAdvice)
			}
			return &Error{Path: fieldPath(v.Type(), h.index), Reason: h.reason}
		}
	}
	e.buf = append(e.buf, '{')
	start := len(e.buf)
	for _, fl := range f.fields {
		fv, ok := fieldAt(v, fl.index)
		if !ok || fl.omits(fv) {
			continue
		}
		if len(e.buf) > start {
			e.buf = append(e.buf, ',')
		}
		e.buf = appendString(e.buf, fl.name)
		e.buf = append(e.buf, ':')
		if err := e.value(fv, fl.quoted); err != nil {
			return within(err, fieldPath(v.Type(), fl.index))
		}
	}
	e.buf = append(e.buf, '}')
	// Decode allocates an embedded pointer only for a field written through
	// it, so a non-nil one that contributed nothing would come back nil.
	for _, p := range f.embeds {
		if ptr, ok := fieldAt(v, p); ok && !ptr.IsNil() && !f.writesThrough(v, p) {
			return &Error{Path: fieldPath(v.Type(), p), Reason: "a non-nil embedded pointer whose fields are all omitted is not data: its encoding cannot tell it from nil"}
		}
	}
	return nil
}

// opaque writes a standard library error, which keeps its data in
// unexported fields, as an object keyed by those field names.
func (e *encoder) opaque(v reflect.Value) error {
	e.buf = append(e.buf, '{')
	for i := range v.NumField() {
		if i > 0 {
			e.buf = append(e.buf, ',')
		}
		name := v.Type().Field(i).Name
		e.buf = appendString(e.buf, name)
		e.buf = append(e.buf, ':')
		if err := e.value(v.Field(i), false); err != nil {
			return within(err, name)
		}
	}
	e.buf = append(e.buf, '}')
	return nil
}

// IsZero is reflect.Value.IsZero, except that -0 is not zero, because it
// encodes differently from 0.
func IsZero(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Float32, reflect.Float64:
		return math.Float64bits(v.Float()) == 0
	case reflect.Array:
		for i := range v.Len() {
			if !IsZero(v.Index(i)) {
				return false
			}
		}
		return true
	case reflect.Struct:
		for i := range v.NumField() {
			if !IsZero(v.Field(i)) {
				return false
			}
		}
		return true
	}
	return v.IsZero()
}

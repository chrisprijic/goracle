package data

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"math"
	"reflect"
	"strconv"
	"unsafe"
)

func decodeInto(b []byte, dst any) error {
	rv := reflect.ValueOf(dst)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return fail("Decode needs a non-nil pointer, not " + typeName(reflect.TypeOf(dst)))
	}
	node, err := parse(b)
	if err != nil {
		return err
	}
	out := reflect.New(rv.Type().Elem()).Elem()
	if err := decode(out, node, false); err != nil {
		return err
	}
	rv.Elem().Set(out)
	return nil
}

// parse reads exactly one JSON value into nil, bool, json.Number, string,
// []any, or map[string]any.
func parse(b []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var node any
	if err := d.Decode(&node); err != nil {
		if nesting(b) > maxDepth {
			return nil, errTooDeep
		}
		return nil, fail("invalid JSON: " + err.Error())
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, fail("trailing data after the JSON value")
	}
	return node, nil
}

// nesting returns the deepest nesting of arrays and objects in b, outside
// strings. encoding/json stops at the same depth as the encoder, so a
// failed parse this deep is the limit, not bad JSON.
func nesting(b []byte) int {
	depth, deepest, quoted := 0, 0, false
	for i := 0; i < len(b); i++ {
		switch c := b[i]; {
		case quoted && c == '\\':
			i++
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '[' || c == '{':
			depth++
			deepest = max(deepest, depth)
		case c == ']' || c == '}':
			depth--
		}
	}
	return deepest
}

// decode sets dst, a settable zero value, from node.
func decode(dst reflect.Value, node any, quoted bool) error {
	switch dst.Kind() {
	case reflect.Pointer:
		if node == nil {
			return nil
		}
		if !dst.CanSet() {
			return fail("an unexported embedded pointer cannot be set")
		}
		if stdErrors[dst.Type()] {
			return decodeOpaque(dst, node)
		}
		p := reflect.New(dst.Type().Elem())
		if err := decode(p.Elem(), node, quoted); err != nil {
			return err
		}
		dst.Set(p)
		return nil
	case reflect.Interface:
		return decodeInterface(dst, node)
	case reflect.Struct:
		return decodeStruct(dst, node)
	case reflect.Map:
		return decodeMap(dst, node)
	case reflect.Slice:
		return decodeSlice(dst, node)
	case reflect.Array:
		items, ok := node.([]any)
		if !ok || len(items) != dst.Len() {
			return fail("want an array of " + strconv.Itoa(dst.Len()) + ", got " + describe(node))
		}
		return decodeItems(dst, items)
	}
	if quoted {
		s, ok := node.(string)
		if !ok {
			return fail("want a quoted value for the json \",string\" option, got " + describe(node))
		}
		inner, err := parse([]byte(s))
		if err != nil {
			return err
		}
		node = inner
	}
	return decodeScalar(dst, node)
}

func decodeScalar(dst reflect.Value, node any) error {
	switch dst.Kind() {
	case reflect.Bool:
		b, ok := node.(bool)
		if !ok {
			return fail("want a boolean, got " + describe(node))
		}
		dst.SetBool(b)
	case reflect.String:
		switch s := node.(type) {
		case string:
			dst.SetString(s)
		case []any:
			b := make([]byte, len(s))
			for i, item := range s {
				n, ok := item.(json.Number)
				x, err := strconv.ParseUint(string(n), 10, 8)
				if !ok || err != nil {
					return fail("want a byte in an invalid UTF-8 string, got " + describe(item))
				}
				b[i] = byte(x)
			}
			dst.SetString(string(b))
		default:
			return fail("want a string, got " + describe(node))
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, ok := node.(json.Number)
		if !ok {
			return fail("want an integer, got " + describe(node))
		}
		x, err := strconv.ParseInt(string(n), 10, dst.Type().Bits())
		if err != nil {
			return fail("want a " + typeName(dst.Type()) + ", got " + string(n))
		}
		dst.SetInt(x)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		n, ok := node.(json.Number)
		if !ok {
			return fail("want an unsigned integer, got " + describe(node))
		}
		x, err := strconv.ParseUint(string(n), 10, dst.Type().Bits())
		if err != nil {
			return fail("want a " + typeName(dst.Type()) + ", got " + string(n))
		}
		dst.SetUint(x)
	case reflect.Float32, reflect.Float64:
		f, err := parseFloat(node, dst.Type().Bits())
		if err != nil {
			return err
		}
		dst.SetFloat(f)
	default:
		return fail("a " + dst.Kind().String() + " is not data")
	}
	return nil
}

// parseFloat reads a JSON number, or the strings that appendFloat writes for
// NaN and the infinities.
func parseFloat(node any, bits int) (float64, error) {
	switch x := node.(type) {
	case json.Number:
		f, err := strconv.ParseFloat(string(x), bits)
		if err != nil {
			return 0, fail("want a float" + strconv.Itoa(bits) + ", got " + string(x))
		}
		return f, nil
	case string:
		switch x {
		case "NaN":
			return math.NaN(), nil
		case "+Inf":
			return math.Inf(1), nil
		case "-Inf":
			return math.Inf(-1), nil
		}
	}
	return 0, fail("want a number, got " + describe(node))
}

func decodeInterface(dst reflect.Value, node any) error {
	if node == nil {
		return nil
	}
	if obj, ok := node.(map[string]any); ok {
		if _, tagged := obj["$type"]; tagged {
			return decodeTagged(dst, obj)
		}
	}
	if dst.NumMethod() != 0 {
		return fail("want null or a {\"$type\", \"$value\"} object for " + typeName(dst.Type()) + ", got " + describe(node))
	}
	var v reflect.Value
	switch x := node.(type) {
	case bool, string:
		v = reflect.ValueOf(x)
	case json.Number:
		f, err := parseFloat(x, 64)
		if err != nil {
			return err
		}
		v = reflect.ValueOf(f)
	case []any:
		v = reflect.MakeSlice(anySliceType, len(x), len(x))
		if err := decodeItems(v, x); err != nil {
			return err
		}
	case map[string]any:
		v = reflect.MakeMapWithSize(anyMapType, len(x))
		for k, item := range x {
			elem := reflect.New(anyType).Elem()
			if err := decodeInterface(elem, item); err != nil {
				return within(err, "["+strconv.Quote(k)+"]")
			}
			v.SetMapIndex(reflect.ValueOf(k), elem)
		}
	}
	dst.Set(v)
	return nil
}

func decodeTagged(dst reflect.Value, obj map[string]any) error {
	name, ok := obj["$type"].(string)
	value, hasValue := obj["$value"]
	if !ok || !hasValue || len(obj) != 2 {
		return fail("a tagged value needs exactly a string \"$type\" and a \"$value\"")
	}
	t, ok := resolve(name)
	if !ok {
		return fail("type " + name + " cannot be built from its name in this process")
	}
	if !t.AssignableTo(dst.Type()) {
		return fail(name + " does not implement " + typeName(dst.Type()))
	}
	v := reflect.New(t).Elem()
	if err := decode(v, value, false); err != nil {
		return err
	}
	dst.Set(v)
	return nil
}

// decodeOpaque rebuilds a standard library error from the fields that
// encoder.opaque wrote, and sets them directly. Its constructor cannot be
// called instead, because fmt.Errorf formats the errors it wraps, which
// runs their Error or Format methods and can change the message.
func decodeOpaque(dst reflect.Value, node any) error {
	obj, ok := node.(map[string]any)
	if !ok {
		return fail("want an object, got " + describe(node))
	}
	p := reflect.New(dst.Type().Elem())
	for key, item := range obj {
		f := p.Elem().FieldByName(key)
		if !f.IsValid() {
			return fail("unknown field " + strconv.Quote(key))
		}
		f = reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
		if err := decode(f, item, false); err != nil {
			return within(err, key)
		}
	}
	dst.Set(p)
	return nil
}

func decodeStruct(dst reflect.Value, node any) error {
	obj, ok := node.(map[string]any)
	if !ok {
		return fail("want an object, got " + describe(node))
	}
	f := formOf(dst.Type())
	for key, item := range obj {
		i, ok := f.byName[key]
		if !ok {
			return fail("unknown field " + strconv.Quote(key))
		}
		fl := f.fields[i]
		fv, err := settableField(dst, fl.index)
		if err == nil {
			err = decode(fv, item, fl.quoted)
		}
		if err != nil {
			return within(err, fieldPath(dst.Type(), fl.index))
		}
	}
	return nil
}

// settableField follows an index path, allocating nil embedded pointers as
// encoding/json does.
func settableField(v reflect.Value, index []int) (reflect.Value, error) {
	for i, x := range index {
		if i > 0 && v.Kind() == reflect.Pointer {
			if v.IsNil() {
				if !v.CanSet() {
					return reflect.Value{}, fail("an unexported embedded pointer cannot be set")
				}
				v.Set(reflect.New(v.Type().Elem()))
			}
			v = v.Elem()
		}
		v = v.Field(x)
	}
	return v, nil
}

func decodeMap(dst reflect.Value, node any) error {
	t := dst.Type()
	switch x := node.(type) {
	case nil:
		return nil
	case map[string]any:
		m := reflect.MakeMapWithSize(t, len(x))
		for key, item := range x {
			k := reflect.New(t.Key()).Elem()
			if err := setObjectKey(k, key); err != nil {
				return within(err, "["+strconv.Quote(key)+"]")
			}
			v := reflect.New(t.Elem()).Elem()
			if err := decode(v, item, false); err != nil {
				return within(err, "["+strconv.Quote(key)+"]")
			}
			m.SetMapIndex(k, v)
		}
		dst.Set(m)
	case []any:
		m := reflect.MakeMapWithSize(t, len(x))
		for i, item := range x {
			pair, ok := item.([]any)
			if !ok || len(pair) != 2 {
				return within(fail("want a [key, value] pair, got "+describe(item)), "["+strconv.Itoa(i)+"]")
			}
			k := reflect.New(t.Key()).Elem()
			v := reflect.New(t.Elem()).Elem()
			err := decode(k, pair[0], false)
			if err == nil {
				err = decode(v, pair[1], false)
			}
			if err != nil {
				return within(err, "["+strconv.Itoa(i)+"]")
			}
			m.SetMapIndex(k, v)
		}
		dst.Set(m)
	default:
		return fail("want an object or an array of pairs, got " + describe(node))
	}
	return nil
}

func setObjectKey(k reflect.Value, key string) error {
	switch k.Kind() {
	case reflect.String:
		k.SetString(key)
		return nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return decodeScalar(k, json.Number(key))
	}
	return fail("a " + typeName(k.Type()) + " map key needs the array-of-pairs form")
}

func decodeSlice(dst reflect.Value, node any) error {
	switch x := node.(type) {
	case nil:
		return nil
	case string:
		if dst.Type().Elem().Kind() != reflect.Uint8 {
			break
		}
		b, err := base64.StdEncoding.DecodeString(x)
		if err != nil {
			return fail("invalid base64: " + err.Error())
		}
		dst.SetBytes(b)
		return nil
	case []any:
		if dst.Type().Elem().Kind() == reflect.Uint8 {
			break
		}
		s := reflect.MakeSlice(dst.Type(), len(x), len(x))
		if err := decodeItems(s, x); err != nil {
			return err
		}
		dst.Set(s)
		return nil
	}
	if dst.Type().Elem().Kind() == reflect.Uint8 {
		return fail("want a base64 string, got " + describe(node))
	}
	return fail("want an array, got " + describe(node))
}

func decodeItems(dst reflect.Value, items []any) error {
	for i, item := range items {
		if err := decode(dst.Index(i), item, false); err != nil {
			return within(err, "["+strconv.Itoa(i)+"]")
		}
	}
	return nil
}

func describe(node any) string {
	switch x := node.(type) {
	case nil:
		return "null"
	case bool:
		return "a boolean"
	case json.Number:
		return "the number " + string(x)
	case string:
		return "a string"
	case []any:
		return "an array"
	}
	return "an object"
}

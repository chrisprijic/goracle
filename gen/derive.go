package gen

import (
	"fmt"
	"iter"
	"math"
	"math/rand/v2"
	"reflect"
	"strings"
	"unsafe"

	"github.com/chrisprijic/goracle/internal/data"
)

// Derive draws values of T by its type. rules say how to draw what the type
// does not tell:
//
//	gen.Derive[Order](
//		ids, // an Arbitrary[OrderID], for every OrderID in an Order
//		gen.ConstantFrom[Size]("S", "M", "L"),
//		gen.Override[Item]("Count", gen.Integer(1, 9)),
//	)
//
// An Arbitrary is the rule for every value of the type that it draws. Without
// one, Derive draws a struct field by field, a pointer as Ptr does, each
// element of an array, and up to 5 elements of a slice or map. It has rules of
// its own for these types, which one of yours replaces:
//
//   - bool, and the integer types except uintptr, over their whole range.
//   - float32 and float64, over their finite values.
//   - string, with up to 10 runes of PrintableRune.
//
// A named type such as Size, or an interface, needs a rule, since it may not
// allow every value of its kind. So does a struct that holds itself or has
// unexported fields, unless an Override draws those fields. Derive panics when
// rules are missing, and names each type and a place where T uses it.
//
// The last rule for a type or a field wins, and a rule that T has no use for
// does nothing. A field added to T is drawn from then on, so use StructOf to
// choose each field yourself.
//
// Derive draws, shrinks and takes back as StructOf, Slice, MapOf and Ptr would
// with the same parts.
func Derive[T any](rules ...Rule) Arbitrary[T] {
	t := reflect.TypeFor[T]()
	b := &rulebook{map[reflect.Type]Arbitrary[any]{}, map[reflect.Type]map[string]Arbitrary[any]{}, map[reflect.Type]bool{}, nil}
	basics().addTo(b)
	Rules(rules).addTo(b)
	at := t.Name()
	if at == "" {
		at = "T"
	}
	a := b.find(t, at)
	if len(b.missing) > 0 {
		panic(fmt.Sprintf("gen.Derive[%v]: no rule for\n\t%s", t, strings.Join(b.missing, "\n\t")))
	}
	return recast(a, func(v any) T { x, _ := v.(T); return x }, func(v T) (any, error) { return v, nil })
}

// Rule tells Derive how to draw a part of a value. It is an Arbitrary, an
// Override, or Rules.
type Rule interface{ addTo(b *rulebook) }

// Rules is a list of rules to share between calls of Derive. As a Rule it
// stands for each of them in turn, so rules after it replace its own:
//
//	var shop = gen.Rules{ids, sizes}
//
//	gen.Derive[Order](shop)
//	gen.Derive[Refund](shop, gen.ConstantFrom[Size]("XL"))
type Rules []Rule

// Override is the rule for one field of the struct T, in place of the rule for
// the field's type. It holds for every T that Derive draws field by field. A
// later rule for T itself replaces it, and it cannot follow such a rule.
//
// a must draw the type of the field or, when that is an interface, a type that
// implements it. Go cannot check field when it compiles, so Override panics
// when T has no such field, or one of another type. A field of a struct
// embedded in T is overridden there.
func Override[T, F any](field string, a Arbitrary[F]) Rule {
	const who = "gen.Override"
	panicIfUnfit(a, who+": a")
	t := reflect.TypeFor[T]()
	if t.Kind() != reflect.Struct {
		panic(fmt.Sprintf("%s: %v is not a struct", who, t))
	}
	f, ok := t.FieldByName(field)
	if !ok || len(f.Index) > 1 || field == "_" {
		panic(fmt.Sprintf("%s: %v has no field %q of its own", who, t, field))
	}
	if from := reflect.TypeFor[F](); !assignable(f.Type, from) {
		panic(fmt.Sprintf("%s: a draws %v, but %v.%s is %v", who, from, t, field, f.Type))
	}
	return override{t, field, widen[any](a, who)}
}

type override struct {
	of    reflect.Type
	field string
	a     Arbitrary[any]
}

// basics are the rules that every Derive starts from.
func basics() Rules {
	return Rules{
		Bool(),
		String(PrintableRune(), 0, 10),
		Integer(math.MinInt, math.MaxInt),
		Integer[int8](math.MinInt8, math.MaxInt8),
		Integer[int16](math.MinInt16, math.MaxInt16),
		Integer[int32](math.MinInt32, math.MaxInt32),
		Integer[int64](math.MinInt64, math.MaxInt64),
		Integer[uint](0, math.MaxUint),
		Integer[uint8](0, math.MaxUint8),
		Integer[uint16](0, math.MaxUint16),
		Integer[uint32](0, math.MaxUint32),
		Integer[uint64](0, math.MaxUint64),
		Float[float32](-math.MaxFloat32, math.MaxFloat32),
		Float(-math.MaxFloat64, math.MaxFloat64),
	}
}

// most is how many elements Derive draws for a slice or map.
const most = 5

// rulebook holds the rules of one Derive, and what it has derived from them.
type rulebook struct {
	types   map[reflect.Type]Arbitrary[any]
	fields  map[reflect.Type]map[string]Arbitrary[any]
	open    map[reflect.Type]bool // the structs whose fields it has started on
	missing []string
}

func (a Arbitrary[T]) addTo(b *rulebook) {
	t := reflect.TypeFor[T]()
	panicIfUnfit(a, fmt.Sprintf("gen.Derive: the rule for %v", t))
	b.types[t] = widen[any](a, "gen.Derive")
}

func (rs Rules) addTo(b *rulebook) {
	for _, r := range rs {
		if r == nil {
			panic("gen.Derive: a rule is nil")
		}
		r.addTo(b)
	}
}

func (o override) addTo(b *rulebook) {
	if _, ok := b.types[o.of]; ok {
		panic(fmt.Sprintf("gen.Derive: the override of %v.%s follows a rule that draws the whole %v", o.of, o.field, o.of))
	}
	if b.fields[o.of] == nil {
		b.fields[o.of] = map[string]Arbitrary[any]{}
	}
	b.fields[o.of][o.field] = o.a
}

// find returns the arbitrary of t, which T uses at the place at. It derives
// one at most once for each type.
func (b *rulebook) find(t reflect.Type, at string) Arbitrary[any] {
	if a, ok := b.types[t]; ok {
		return a
	}
	a, problem := b.derive(t, at)
	if problem != "" {
		b.missing = append(b.missing, fmt.Sprintf("%v at %s: %s", t, at, problem))
		a = Constant[any](nil)
	}
	b.types[t] = a
	return a
}

func (b *rulebook) derive(t reflect.Type, at string) (a Arbitrary[any], problem string) {
	kind := t.Kind()
	if t.PkgPath() != "" && kind != reflect.Struct && kind != reflect.Interface {
		return a, "a named type may not allow every " + kind.String()
	}
	switch kind {
	case reflect.Struct:
		return b.structs(t, at)
	case reflect.Pointer:
		return pointers(t, b.find(t.Elem(), at)), ""
	case reflect.Array:
		elem := b.find(t.Elem(), at+"[]")
		parts := make([]Arbitrary[any], t.Len())
		for i := range parts {
			parts[i] = elem
		}
		return lists(t, each(parts...)), ""
	case reflect.Slice:
		return lists(t, Slice(b.find(t.Elem(), at+"[]"), 0, most)), ""
	case reflect.Map:
		encode := data.Encode
		if t.Key().Kind() == reflect.Interface {
			encode = data.EncodeTyped[any]
		}
		return tables(t, mapOf(b.find(t.Key(), at+"[key]"), b.find(t.Elem(), at+"[]"), 0, most, encode)), ""
	}
	return a, "Derive has no rule of its own for this kind, " + kind.String()
}

func (b *rulebook) structs(t reflect.Type, at string) (a Arbitrary[any], problem string) {
	if b.open[t] {
		return a, "it holds itself, so draw it with Recursive"
	}
	b.open[t] = true
	for f := range fieldsOf(t) {
		if _, ok := b.fields[t][f.Name]; !ok && !f.IsExported() && !f.Anonymous {
			return a, "its field " + f.Name + " is unexported"
		}
	}
	var fields []reflect.StructField
	var parts []Arbitrary[any]
	for f := range fieldsOf(t) {
		part, ok := b.fields[t][f.Name]
		if !ok {
			part = b.find(f.Type, at+"."+f.Name)
		}
		fields, parts = append(fields, f), append(parts, part)
	}
	to := func(vs []any) any {
		s := reflect.New(t).Elem()
		for i, v := range vs {
			settable(s, fields[i]).Set(as(fields[i].Type, v))
		}
		return s.Interface()
	}
	draw := each(parts...).draw
	return Arbitrary[any]{
		draw: func(r *rand.Rand, bias int) Tree[any] { return mapTree(draw(r, bias), to) },
		back: func(v any) (Tree[any], error) {
			s := reflect.New(t).Elem()
			s.Set(reflect.ValueOf(v))
			elems := make([]Tree[any], len(parts))
			for i, p := range parts {
				var err error
				if elems[i], err = p.TakeBack(settable(s, fields[i]).Interface()); err != nil {
					return Tree[any]{}, within(err, fields[i].Name)
				}
			}
			return mapTree(sliceTree(elems, len(elems), nil), to), nil
		},
	}, ""
}

// fieldsOf yields the fields of the struct t, except blank ones, which hold
// nothing that a program can read.
func fieldsOf(t reflect.Type) iter.Seq[reflect.StructField] {
	return func(yield func(reflect.StructField) bool) {
		for i := range t.NumField() {
			if f := t.Field(i); f.Name != "_" && !yield(f) {
				return
			}
		}
	}
}

// settable is the field f of the addressable struct s. It goes through the
// field's address, because f may be unexported.
func settable(s reflect.Value, f reflect.StructField) reflect.Value {
	return reflect.NewAt(f.Type, unsafe.Add(s.Addr().UnsafePointer(), f.Offset)).Elem()
}

// as is v as a value of t, where a nil v is a nil interface.
func as(t reflect.Type, v any) reflect.Value {
	if v == nil {
		return reflect.Zero(t)
	}
	return reflect.ValueOf(v)
}

func pointers(t reflect.Type, elem Arbitrary[any]) Arbitrary[any] {
	return recast(Ptr(elem), func(p *any) any {
		if p == nil {
			return reflect.Zero(t).Interface()
		}
		v := reflect.New(t.Elem())
		v.Elem().Set(as(t.Elem(), *p))
		return v.Interface()
	}, func(v any) (*any, error) {
		p := reflect.ValueOf(v)
		if p.IsNil() {
			return nil, nil
		}
		x := p.Elem().Interface()
		return &x, nil
	})
}

// lists makes the values of a slices or arrays of type t.
func lists(t reflect.Type, a Arbitrary[[]any]) Arbitrary[any] {
	return recast(a, func(vs []any) any {
		l := reflect.New(t).Elem()
		if t.Kind() == reflect.Slice && vs != nil {
			l.Set(reflect.MakeSlice(t, len(vs), len(vs)))
		}
		for i, v := range vs {
			l.Index(i).Set(as(t.Elem(), v))
		}
		return l.Interface()
	}, func(v any) ([]any, error) {
		l := reflect.ValueOf(v)
		if t.Kind() == reflect.Slice {
			// Before the copy, which a huge slice has no room for.
			if err := misfit("gen.Slice", "length", l.Len(), 0, most); err != nil || l.IsNil() {
				return nil, err
			}
		}
		vs := make([]any, l.Len())
		for i := range vs {
			vs[i] = l.Index(i).Interface()
		}
		return vs, nil
	})
}

func tables(t reflect.Type, a Arbitrary[map[any]any]) Arbitrary[any] {
	return recast(a, func(vs map[any]any) any {
		if vs == nil {
			return reflect.Zero(t).Interface()
		}
		m := reflect.MakeMapWithSize(t, len(vs))
		for k, v := range vs {
			m.SetMapIndex(as(t.Key(), k), as(t.Elem(), v))
		}
		return m.Interface()
	}, func(v any) (map[any]any, error) {
		m := reflect.ValueOf(v)
		if err := misfit("gen.MapOf", "size", m.Len(), 0, most); err != nil || m.IsNil() {
			return nil, err
		}
		vs := make(map[any]any, m.Len())
		for k, v := range m.Seq2() {
			vs[k.Interface()] = v.Interface()
		}
		return vs, nil
	})
}

// recast is MapBack for a from that undoes to, unless it returns an error. It
// checks neither, so B need not be data, and an error keeps the place that a
// names.
func recast[A, B any](a Arbitrary[A], to func(A) B, from func(B) (A, error)) Arbitrary[B] {
	return Arbitrary[B]{
		draw: func(r *rand.Rand, bias int) Tree[B] { return mapTree(a.draw(r, bias), to) },
		back: func(v B) (Tree[B], error) {
			x, err := from(v)
			if err != nil {
				return Tree[B]{}, err
			}
			t, err := a.TakeBack(x)
			if err != nil {
				return Tree[B]{}, err
			}
			return mapTree(t, to), nil
		},
	}
}

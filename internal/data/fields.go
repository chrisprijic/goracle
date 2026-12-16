package data

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"unicode"
)

// form is a struct type's JSON form: the fields encoding/json writes, in its
// order, the fields it leaves out, which must hold zero values so that
// leaving them out loses nothing, and the embedded pointers those fields
// pass through, which a non-nil value must show by writing a field.
type form struct {
	fields []field
	byName map[string]int
	hidden []hidden
	embeds [][]int
}

type field struct {
	name      string
	index     []int
	tagged    bool
	omitEmpty bool
	omitZero  bool
	quoted    bool
}

type hidden struct {
	index  []int
	reason string
}

var forms sync.Map // reflect.Type to *form

func formOf(t reflect.Type) *form {
	if f, ok := forms.Load(t); ok {
		return f.(*form)
	}
	fields := jsonFields(t)
	f := &form{fields: fields, byName: make(map[string]int, len(fields))}
	f.hidden, f.embeds = hiddenFields(t, fields)
	for i, fl := range fields {
		f.byName[fl.name] = i
	}
	actual, _ := forms.LoadOrStore(t, f)
	return actual.(*form)
}

// omits reports whether the field leaves v out. encoding/json drops empty
// values under omitempty and zero values under omitzero. Only a value that
// decodes back unchanged is left out, so an empty non-nil slice or a -0
// stays.
func (f field) omits(v reflect.Value) bool {
	return (f.omitZero || f.omitEmpty && empty(v)) && IsZero(v)
}

// empty is encoding/json's isEmptyValue for the kinds where it can differ
// from isZero: a collection is empty at length zero, and a struct never is.
func empty(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Array, reflect.Map, reflect.Slice, reflect.String:
		return v.Len() == 0
	case reflect.Struct:
		return false
	}
	return true
}

// jsonFields follows encoding/json's typeFields: a breadth-first walk of
// embedded structs, then Go's rules for hidden fields, except that a tagged
// name beats an untagged one at the same depth.
func jsonFields(t reflect.Type) []field {
	type level struct {
		typ   reflect.Type
		index []int
	}
	var fields []field
	next := []level{{typ: t}}
	var count, nextCount map[reflect.Type]int
	visited := map[reflect.Type]bool{}
	for len(next) > 0 {
		current := next
		next = nil
		count, nextCount = nextCount, map[reflect.Type]int{}
		for _, lv := range current {
			if visited[lv.typ] {
				continue
			}
			visited[lv.typ] = true
			for i := range lv.typ.NumField() {
				sf := lv.typ.Field(i)
				if sf.Anonymous {
					et := sf.Type
					if et.Kind() == reflect.Pointer {
						et = et.Elem()
					}
					if !sf.IsExported() && et.Kind() != reflect.Struct {
						continue
					}
				} else if !sf.IsExported() {
					continue
				}
				tag := sf.Tag.Get("json")
				if tag == "-" {
					continue
				}
				name, opts, _ := strings.Cut(tag, ",")
				if !validName(name) {
					name = ""
				}
				index := append(slices.Clone(lv.index), i)
				ft := sf.Type
				if ft.Name() == "" && ft.Kind() == reflect.Pointer {
					ft = ft.Elem()
				}
				if name != "" || !sf.Anonymous || ft.Kind() != reflect.Struct {
					fl := field{
						name:      name,
						index:     index,
						tagged:    name != "",
						omitEmpty: hasOption(opts, "omitempty"),
						omitZero:  hasOption(opts, "omitzero"),
						quoted:    hasOption(opts, "string") && quotable(ft.Kind()),
					}
					if fl.name == "" {
						fl.name = sf.Name
					}
					fields = append(fields, fl)
					if count[lv.typ] > 1 {
						fields = append(fields, fl)
					}
					continue
				}
				nextCount[ft]++
				if nextCount[ft] == 1 {
					next = append(next, level{ft, index})
				}
			}
		}
	}
	slices.SortFunc(fields, func(a, b field) int {
		if c := strings.Compare(a.name, b.name); c != 0 {
			return c
		}
		if c := cmp.Compare(len(a.index), len(b.index)); c != 0 {
			return c
		}
		if a.tagged != b.tagged {
			if a.tagged {
				return -1
			}
			return 1
		}
		return slices.Compare(a.index, b.index)
	})
	out := fields[:0]
	for i := 0; i < len(fields); {
		j := i + 1
		for j < len(fields) && fields[j].name == fields[i].name {
			j++
		}
		if j-i == 1 || len(fields[i].index) < len(fields[i+1].index) || fields[i].tagged != fields[i+1].tagged {
			out = append(out, fields[i])
		}
		i = j
	}
	slices.SortFunc(out, func(a, b field) int { return slices.Compare(a.index, b.index) })
	return out
}

func hasOption(opts, name string) bool {
	for _, opt := range strings.Split(opts, ",") {
		if opt == name {
			return true
		}
	}
	return false
}

func quotable(k reflect.Kind) bool {
	switch k {
	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64, reflect.String:
		return true
	}
	return false
}

// validName is encoding/json's isValidTag.
func validName(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if !strings.ContainsRune("!#$%&()*+-./:;<=>?@[]^_{|}~ ", c) && !unicode.IsLetter(c) && !unicode.IsDigit(c) {
			return false
		}
	}
	return true
}

// hiddenFields lists every field that the JSON form neither writes nor
// passes through to reach an embedded field, and every embedded pointer the
// form passes through.
func hiddenFields(t reflect.Type, fields []field) (out []hidden, embeds [][]int) {
	written := map[string]bool{}
	passed := map[string]bool{}
	for _, f := range fields {
		written[fmt.Sprint(f.index)] = true
		for n := 1; n < len(f.index); n++ {
			passed[fmt.Sprint(f.index[:n])] = true
		}
	}
	var walk func(t reflect.Type, prefix []int)
	walk = func(t reflect.Type, prefix []int) {
		for i := range t.NumField() {
			sf := t.Field(i)
			index := append(slices.Clone(prefix), i)
			key := fmt.Sprint(index)
			switch {
			case (written[key] || passed[key]) && sf.Type.Kind() == reflect.Pointer && !sf.IsExported():
				// Reflection can neither set nor allocate an unexported
				// embedded pointer, tagged or not, so Clone would drop it
				// and Decode could not rebuild it.
				out = append(out, hidden{index, "a non-nil unexported embedded pointer is not data"})
			case written[key]:
			case passed[key]:
				et := sf.Type
				if et.Kind() == reflect.Pointer {
					et = et.Elem()
					embeds = append(embeds, index)
				}
				walk(et, index)
			case !sf.IsExported():
				out = append(out, hidden{index, "a nonzero unexported field is not data"})
			case sf.Tag.Get("json") == "-":
				out = append(out, hidden{index, `a nonzero field tagged json:"-" is not data`})
			case sf.Anonymous && (sf.Type == timeType || sf.Type == reflect.PointerTo(timeType)):
				out = append(out, hidden{index, timeAdvice})
			default:
				out = append(out, hidden{index, "a nonzero field that another field hides in JSON is not data"})
			}
		}
	}
	walk(t, nil)
	return out, embeds
}

// writesThrough reports whether v writes a field through the embedded
// pointer at p.
func (f *form) writesThrough(v reflect.Value, p []int) bool {
	return slices.ContainsFunc(f.fields, func(fl field) bool {
		if len(fl.index) <= len(p) || !slices.Equal(fl.index[:len(p)], p) {
			return false
		}
		fv, ok := fieldAt(v, fl.index)
		return ok && !fl.omits(fv)
	})
}

// fieldAt follows an index path, reporting false at a nil embedded pointer,
// where encoding/json skips the field.
func fieldAt(v reflect.Value, index []int) (reflect.Value, bool) {
	for i, x := range index {
		if i > 0 && v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return reflect.Value{}, false
			}
			v = v.Elem()
		}
		v = v.Field(x)
	}
	return v, true
}

// fieldPath names an index path with Go field names, such as inner.Count.
func fieldPath(t reflect.Type, index []int) string {
	names := make([]string, len(index))
	for i, x := range index {
		if t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		names[i] = t.Field(x).Name
		t = t.Field(x).Type
	}
	return strings.Join(names, ".")
}

package gen_test

import (
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

// schema describes a JSON value, as a library that reads a schema at run
// time holds it.
type schema struct {
	kind       string
	max        int
	items      *schema
	properties map[string]schema
}

func (s schema) values() gen.Arbitrary[any] {
	switch s.kind {
	case "integer":
		return toAny(gen.Integer(0, s.max))
	case "string":
		return toAny(gen.String(gen.PrintableASCII(), 0, s.max))
	case "array":
		return toAny(gen.Slice(s.items.values(), 0, s.max))
	default:
		return toAny(objects(s.properties))
	}
}

func toAny[T any](a gen.Arbitrary[T]) gen.Arbitrary[any] {
	return gen.MapBack(a, func(v T) any { return v }, func(v any) (T, bool) {
		t, ok := v.(T)
		return t, ok
	})
}

func objects(properties map[string]schema) gen.Arbitrary[map[string]any] {
	type step struct {
		Object map[string]any
		Value  any
	}
	all := gen.Constant(map[string]any{})
	for _, key := range slices.Sorted(maps.Keys(properties)) {
		all = gen.MapBack(gen.StructOf[step](all, properties[key].values()), func(s step) map[string]any {
			object := maps.Clone(s.Object)
			object[key] = s.Value
			return object
		}, func(object map[string]any) (step, bool) {
			rest := maps.Clone(object)
			delete(rest, key)
			return step{rest, object[key]}, true
		})
	}
	return all
}

func TestALibraryBuildsAGeneratorFromASchema(t *testing.T) {
	users := schema{kind: "object", properties: map[string]schema{
		"age":  {kind: "integer", max: 99},
		"name": {kind: "string", max: 5},
		"tags": {kind: "array", max: 3, items: &schema{kind: "integer", max: 9}},
	}}.values()
	for i, v := range gen.SampleSeed(users, 1, 200) {
		user := v.(map[string]any)
		if len(user) != 3 || user["age"].(int) > 99 || len(user["name"].(string)) > 5 || len(user["tags"].([]any)) > 3 {
			t.Fatalf("draw %d is %v", i, user)
		}
		if got := mustBack(t, users, v).Value(); fmt.Sprint(got) != fmt.Sprint(v) {
			t.Fatalf("%v comes back as %v", v, got)
		}
	}
	fails := func(v any) bool {
		user := v.(map[string]any)
		return user["age"].(int) >= 18 && len(user["tags"].([]any)) >= 2
	}
	tree, seed := failing(t, users, fails)
	if got, _ := shrink(tree, fails); fmt.Sprint(got.Value()) != "map[age:18 name: tags:[0 0]]" {
		t.Errorf("seed %d shrinks to %v", seed, got.Value())
	}
	for _, bad := range []any{
		nil,
		map[string]any{"age": 5, "name": "ann"},
		map[string]any{"age": 5, "name": "ann", "tags": []any{10}},
		map[string]any{"age": 5, "name": "ann", "tags": []any{}, "admin": true},
	} {
		if _, err := users.TakeBack(bad); err == nil {
			t.Errorf("takes back %v", bad)
		}
	}
}

func TestALibrarysGeneratorTakesItsValuesBack(t *testing.T) {
	versions := Versions(20)
	for _, v := range gen.SampleSeed(versions, 1, 200) {
		if got := mustBack(t, versions, v).Value(); got != v {
			t.Errorf("%v comes back as %v", v, got)
		}
	}
	if _, err := versions.TakeBack(Version{1, 21, 0}); err == nil {
		t.Error("takes back a number above 20")
	}
	roundTrips(t, VersionTexts(20), matches(`v(1?\d|20)\.(1?\d|20)\.(1?\d|20)`))
}

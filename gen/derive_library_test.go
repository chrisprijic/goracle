package gen_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/chrisprijic/goracle/gen"
	"github.com/chrisprijic/goracle/gen/internal/badge"
	"github.com/chrisprijic/goracle/gen/internal/badge/badgetest"
)

type role string

// door uses the types of a library in each place that a struct can.
type door struct {
	Owner  badge.ID
	Guest  *badge.ID
	Staff  []worker
	Pair   [2]badge.ID
	Seen   map[badge.ID]badge.Expiry
	Closes badge.Expiry
}

type worker struct {
	badge.ID // embedded
	Role     role
	Until    *badge.Expiry
	Desk     int32
}

var doors = gen.Rules{
	badgetest.Rules,
	gen.ConstantFrom[role]("guard", "cook"),
	gen.Override[worker]("Desk", gen.Integer[int32](1, 9)),
}

func (d door) ids() []badge.ID {
	ids := append([]badge.ID{d.Owner}, d.Pair[:]...)
	if d.Guest != nil {
		ids = append(ids, *d.Guest)
	}
	for _, w := range d.Staff {
		ids = append(ids, w.ID)
	}
	for id := range d.Seen {
		ids = append(ids, id)
	}
	return ids
}

func (d door) expiries() []badge.Expiry {
	es := []badge.Expiry{d.Closes}
	for _, w := range d.Staff {
		if w.Until != nil {
			es = append(es, *w.Until)
		}
	}
	for _, e := range d.Seen {
		es = append(es, e)
	}
	return es
}

// A library exports its Rules, and Derive then draws only valid values of its
// types, wherever a struct of the program uses them. So do their shrinks.
func TestDeriveDrawsTheTypesOfALibrary(t *testing.T) {
	derived := gen.Derive[door](doors)
	check := func(d door) {
		t.Helper()
		for _, id := range d.ids() {
			if _, err := badge.ParseID(id.String()); err != nil {
				t.Fatalf("%+v: %v", d, err)
			}
		}
		for _, e := range d.expiries() {
			if e.Year() < 2020 || e.Year() > 2039 || e.Month() < 1 || e.Month() > 12 {
				t.Fatalf("%+v holds the expiry %v", d, e)
			}
		}
		for _, w := range d.Staff {
			if w.Desk < 1 || w.Desk > 9 || w.Role != "guard" && w.Role != "cook" {
				t.Fatalf("drew %+v", w)
			}
		}
	}
	for i := range 200 {
		tree := derived.Draw(stream(1, i), i)
		check(tree.Value())
		for smaller := range tree.Shrinks() {
			check(smaller.Value())
		}
		if back := mustBack(t, derived, tree.Value()).Value(); !reflect.DeepEqual(back, tree.Value()) {
			t.Fatalf("%+v came back as %+v", tree.Value(), back)
		}
	}
}

// What Derive draws is a value like any other, here for a JSON round trip.
func TestDerivedValuesOfALibrarySurviveJSON(t *testing.T) {
	type pass struct {
		Holder  badge.ID
		Expires *badge.Expiry
		Doors   map[badge.ID][]badge.Expiry
		Notes   []string
	}
	for _, p := range gen.SampleSeed(gen.Derive[pass](badgetest.Rules), 1, 500) {
		text, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		var back pass
		if err := json.Unmarshal(text, &back); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(back, p) {
			t.Fatalf("%+v came back as %+v", p, back)
		}
	}
}

func TestDeriveNamesTheTypesOfALibraryThatNeedARule(t *testing.T) {
	const want = `gen.Derive[gen_test.door]: no rule for
	badge.ID at door.Owner: a named type may not allow every array
	gen_test.role at door.Staff[].Role: a named type may not allow every string
	badge.Expiry at door.Staff[].Until: its field year is unexported`
	if got := panics(func() { gen.Derive[door]() }); got != want {
		t.Errorf("got panic %v, want %s", got, want)
	}
	derived := gen.Derive[door](doors)
	const refused = "gen.MapBack at Owner: its inverse does not map back to the same value"
	if _, err := derived.TakeBack(door{Owner: badge.ID{1, 1, 1, 9}}); err == nil || err.Error() != refused {
		t.Errorf("got %v, want %s", err, refused)
	}
}

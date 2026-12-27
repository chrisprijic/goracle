package gen_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

func matches(pattern string) func(string) error {
	re := regexp.MustCompile("^(?:" + pattern + ")$")
	return func(s string) error {
		if !re.MatchString(s) {
			return fmt.Errorf("it does not match %s", re)
		}
		return nil
	}
}

func TestUUIDDrawsTheVersionsAskedFor(t *testing.T) {
	const form = `[0-9a-f]{8}-[0-9a-f]{4}-%s[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}`
	for _, c := range []struct {
		versions []int
		digits   string
	}{{nil, "12345678"}, {[]int{4}, "4"}, {[]int{7, 4}, "47"}, {[]int{15, 10, 1}, "1af"}} {
		a := gen.UUID(c.versions...)
		roundTrips(t, a, matches(fmt.Sprintf(form, "["+c.digits+"]")))
		seen := map[byte]int{}
		for i := range 2000 {
			seen[a.Draw(stream(1, i), i).Value()[14]]++
		}
		for _, d := range []byte(c.digits) {
			if least := 2000 / len(c.digits) / 2; seen[d] < least {
				t.Errorf("versions %v: %c drawn %d times, want %d or more", c.versions, d, seen[d], least)
			}
		}
	}
}

func TestUUIDKeepsItsOwnVersions(t *testing.T) {
	versions := []int{4}
	a := gen.UUID(versions...)
	versions[0] = 7
	if s := a.Draw(stream(1, 0), 0).Value(); s[14] != '4' {
		t.Errorf("drew %s, want version 4", s)
	}
}

func TestUUIDTakesBackOnlyWhatItDraws(t *testing.T) {
	const v7 = "018f4e5c-7b1a-7c3d-9e2f-0123456789ab"
	if got := mustBack(t, gen.UUID(4, 7), v7).Value(); got != v7 {
		t.Errorf("%s comes back as %s", v7, got)
	}
	refuses(t, gen.UUID(4, 1), "gen.UUID", v7)
	refuses(t, gen.UUID(), "gen.UUID", "",
		strings.ToUpper(v7),
		strings.ReplaceAll(v7, "-", ""),
		"{"+v7+"}",
		v7[:35],
		v7+"0",
		strings.Replace(v7, "-9e2f", "-ce2f", 1), // another variant
		strings.Replace(v7, "-7c3d", "-0c3d", 1), // no version
		strings.Replace(v7, "-", "_", 1),
		strings.Replace(v7, "018f", "018g", 1),
	)
}

func TestUUIDPanicsOnABadVersion(t *testing.T) {
	for want, versions := range map[string][]int{
		"gen.UUID: version 0 is outside [1, 15]":  {0},
		"gen.UUID: version 16 is outside [1, 15]": {4, 16},
		"gen.UUID: version 4 is there twice":      {4, 7, 4},
	} {
		if got := panics(func() { gen.UUID(versions...) }); got != want {
			t.Errorf("got panic %v, want %s", got, want)
		}
	}
}

func TestULIDDrawsAnyULID(t *testing.T) {
	roundTrips(t, gen.ULID(), matches(`[0-7][0-9A-HJKMNP-TV-Z]{25}`))
	for _, s := range []string{"01ARZ3NDEKTSV4RRFFQ69G5FAV", "7ZZZZZZZZZZZZZZZZZZZZZZZZZ"} {
		if got := mustBack(t, gen.ULID(), s).Value(); got != s {
			t.Errorf("%s comes back as %s", s, got)
		}
	}
	refuses(t, gen.ULID(), "gen.ULID", "", "80000000000000000000000000", "01arz3ndektsv4rrffq69g5fav", "0000000000000000000000000U", strings.Repeat("0", 25), strings.Repeat("0", 27))
}

func TestIdentifiersShrinkTowardZeros(t *testing.T) {
	always := func(string) bool { return true }
	for _, c := range []struct {
		a     gen.Arbitrary[string]
		fails func(string) bool
		want  string
	}{
		{gen.UUID(), always, "00000000-0000-1000-8000-000000000000"},
		{gen.UUID(7, 4), always, "00000000-0000-7000-8000-000000000000"},
		{gen.UUID(), func(s string) bool { return s[14] == '7' }, "00000000-0000-7000-8000-000000000000"},
		{gen.UUID(), func(s string) bool { return s[28:] >= "00000003" }, "00000000-0000-1000-8000-000000000003"},
		{gen.ULID(), always, "00000000000000000000000000"},
		{gen.ULID(), func(s string) bool { return s[:10] >= "000000000A" }, "000000000A0000000000000000"},
	} {
		tree, _ := failing(t, c.a, c.fails)
		if got, _ := shrink(tree, c.fails); got.Value() != c.want {
			t.Errorf("shrinks to %s, want %s", got.Value(), c.want)
		}
	}
}

// ULIDs sort by their time, and the edge draws reach both ends of it.
func TestULIDReachesTheFirstAndLastTimes(t *testing.T) {
	var times []string
	for i := range 2000 {
		times = append(times, gen.ULID().Draw(stream(1, i), i).Value()[:10])
	}
	if first, last := slices.Min(times), slices.Max(times); first > "000000000Z" || last < "7ZZZZZZZZ0" {
		t.Errorf("times drawn from %s to %s", first, last)
	}
}

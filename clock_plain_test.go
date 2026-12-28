package goracle

import (
	"slices"
	"testing"
)

// TestClockInPlainGo checks what TestClock does, but compares in plain Go, on
// every short list of events with a spin, and on each of its situations.
func TestClockInPlainGo(t *testing.T) {
	compare := func(test pretendTest) {
		t.Helper()
		if got, err := blameOf(t, test); err != nil || got != expectedBlame(test) {
			t.Fatalf("%+v: got %+v (%v), want %+v", test, got, err, expectedBlame(test))
		}
	}
	for _, s := range clockSituations {
		compare(s.build(pretendTest{}))
	}
	for events := range listsOf(3, everyEvent) {
		if !slices.Contains(events, spinsClock) || slices.Contains(events, recordsTooDeep) && len(events) > 2 {
			continue // A value too deep to record is slow.
		}
		for property := range pretendProperties {
			for clock := range spins {
				property.Clock = clock
				for property := range property.waysToFail(events) {
					compare(pretendTest{Property: property, Events: events})
				}
			}
		}
	}
}

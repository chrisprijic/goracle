package goracle_test

import (
	"slices"
	"testing"

	"github.com/chrisprijic/goracle"
)

func TestScheduledCallbacks(t *testing.T) {
	for _, choices := range [][]uint{{1, 1}, {3, 1}} {
		s := goracle.ScheduleFrom(choices)
		var order []string
		s.Schedule("a", "first", func() { order = append(order, "a1") })
		s.Schedule("b", "first", func() {
			order = append(order, "b1")
			s.Schedule("b", "second", func() { order = append(order, "b2") })
		})
		s.Schedule("a", "second", func() { order = append(order, "a2") })
		if err := s.Drain(3); err == nil {
			t.Fatal("expected one pending task")
		}
		if err := s.Drain(1); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(order, []string{"b1", "b2", "a1", "a2"}) {
			t.Fatal(order)
		}
		if !slices.Equal(s.Released(), []string{"first", "second", "first", "second"}) {
			t.Fatal(s.Released())
		}
	}
}

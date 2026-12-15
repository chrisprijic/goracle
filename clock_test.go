package goracle_test

import (
	"slices"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

func TestClockOrderAndBound(t *testing.T) {
	c := goracle.NewClock(time.Unix(0, 0), 3)
	var fired []string
	c.AfterFunc(time.Second, func() { fired = append(fired, "first") })
	c.AfterFunc(time.Second, func() { fired = append(fired, "dropped") }).Stop()
	c.Every(time.Second, func() { fired = append(fired, "repeat") })
	if err := c.Drain(); err == nil || !slices.Equal(fired, []string{"first", "repeat", "repeat"}) {
		t.Fatalf("%v: %v", fired, err)
	}
}

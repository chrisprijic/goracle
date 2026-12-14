package goracle

import (
	"container/heap"
	"fmt"
	"runtime"
	"time"
)

// Clock advances only when the driver calls Advance or Drain. Timer callbacks
// run on that goroutine. Equal deadlines fire in insertion order.
type Clock struct {
	now          time.Time
	queue        timers
	next         uint64
	limit, fired int
	failure      *Failure
	onLimit      func()
}

type Timer struct {
	due     time.Time
	period  time.Duration
	order   uint64
	call    func()
	stopped bool
}

func (t *Timer) Stop() bool {
	active := !t.stopped
	t.stopped = true
	return active
}

type timers []*Timer

func (q timers) Len() int { return len(q) }
func (q timers) Less(i, j int) bool {
	if q[i].due.Equal(q[j].due) {
		return q[i].order < q[j].order
	}
	return q[i].due.Before(q[j].due)
}
func (q timers) Swap(i, j int) { q[i], q[j] = q[j], q[i] }
func (q *timers) Push(x any)   { *q = append(*q, x.(*Timer)) }
func (q *timers) Pop() any {
	n := len(*q) - 1
	t := (*q)[n]
	(*q)[n] = nil
	*q = (*q)[:n]
	return t
}

// NewClock starts a controlled clock. Zero selects the default 1,000 callbacks.
func NewClock(start time.Time, maxTimers int) *Clock {
	if maxTimers < 0 {
		panic("negative timer limit")
	}
	if maxTimers == 0 {
		maxTimers = 1000
	}
	return &Clock{now: start, limit: maxTimers}
}

func (c *Clock) Now() time.Time { return c.now }

func (c *Clock) add(t *Timer, d time.Duration) {
	c.next++
	t.order = c.next
	t.due = c.now.Add(max(0, d))
	heap.Push(&c.queue, t)
}

func (c *Clock) AfterFunc(d time.Duration, fn func()) *Timer {
	t := &Timer{call: fn}
	c.add(t, d)
	return t
}

func (c *Clock) Every(period time.Duration, fn func()) *Timer {
	if period <= 0 {
		panic("nonpositive timer period")
	}
	t := &Timer{period: period, call: fn}
	c.add(t, period)
	return t
}

func (c *Clock) Advance(d time.Duration) error {
	if d < 0 {
		return fmt.Errorf("cannot move a controlled clock backwards")
	}
	target := c.now.Add(d)
	for len(c.queue) > 0 && !c.queue[0].due.After(target) && c.failure == nil {
		t := heap.Pop(&c.queue).(*Timer)
		if t.stopped {
			continue
		}
		c.now = t.due
		if c.fired >= c.limit {
			c.failure = &Failure{Kind: LawViolation, Violation: Violation{
				Law: "bounded clock", Checkpoint: "clock",
				Difference: fmt.Sprintf("more than %d timers", c.limit),
			}}
			if c.onLimit != nil {
				c.onLimit()
			}
			break
		}
		c.fired++
		if t.period > 0 {
			c.add(t, t.period)
		} else {
			t.stopped = true
		}
		t.call()
	}
	if c.failure != nil {
		return c.failure
	}
	if c.now.Before(target) {
		c.now = target
	}
	return nil
}

func (c *Clock) Drain() error {
	for len(c.queue) > 0 {
		if err := c.Advance(c.queue[0].due.Sub(c.now)); err != nil {
			return err
		}
	}
	if c.failure != nil {
		return c.failure
	}
	return nil
}

// Clock returns the history's clock. A bound violation is recorded even if
// the driver discards the error from Advance or Drain.
func (r *Recorder[V]) Clock() *Clock { return r.clock }

// WithinTurns checks completion before and after each scheduler yield.
// The bound counts yields. It makes no guarantee about goroutine scheduling.
func WithinTurns(done <-chan struct{}, turns int) bool {
	if turns < 0 {
		panic("negative turns")
	}
	for i := 0; ; i++ {
		select {
		case <-done:
			return true
		default:
		}
		if i == turns {
			return false
		}
		runtime.Gosched()
	}
}

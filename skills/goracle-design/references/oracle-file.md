# A worked oracle file

A complete oracle for a small ring buffer: the production file, then the
oracle file. Copy the shape, not the domain. `goracle-design` explains
each part; this page shows them together. A test in `skills/` builds both
files in a scratch module and runs them, so they match the current API.

The production package keeps the most recent values up to a capacity.

```go ring.go
// Package ring keeps the most recent values up to a fixed capacity.
package ring

// Buffer holds at most its capacity of values, oldest first.
type Buffer struct {
	slots       []int
	start, size int
}

// New returns an empty buffer. A zero capacity keeps nothing.
func New(capacity int) *Buffer { return &Buffer{slots: make([]int, capacity)} }

// Push appends v. When the buffer is full it drops the oldest value.
func (b *Buffer) Push(v int) {
	if len(b.slots) == 0 {
		return
	}
	b.slots[(b.start+b.size)%len(b.slots)] = v
	if b.size < len(b.slots) {
		b.size++
	} else {
		b.start = (b.start + 1) % len(b.slots)
	}
}

// Items returns the kept values, oldest first.
func (b *Buffer) Items() []int {
	out := make([]int, 0, b.size)
	for i := range b.size {
		out = append(out, b.slots[(b.start+i)%len(b.slots)])
	}
	return out
}
```

The oracle file. Its opening comment is the law block: what it owns, the
contract block, the hook, the mechanism, the law, how the oracle knows, and
its limits. The code follows the same order: history, observation, model,
driver, then the property that binds them.

```go ring_oracle_test.go
// This oracle owns the ring buffer's promise to keep the most recent values:
// after every Push, Items returns the last min(n, capacity) pushed values,
// oldest first. It owns ring.go#Buffer.Push and ring.go#Buffer.Items.
//
//	b := ring.New(2)
//	b.Push(1); b.Push(2); b.Items() // → [1 2]
//	b.Push(3); b.Items()            // → [2 3]: the oldest value goes first
//	ring.New(0).Items()             // → []: zero capacity keeps nothing
//
// Why does the third push lose 1 and not 3? The buffer is a window over the
// push history: the window slides when it is full, so a push past capacity
// evicts the oldest value, never the newest. The window's length is
// min(pushes, capacity); its contents are the newest pushes in push order.
//
// The law: for every capacity from 0 to 4 and every sequence of up to 12
// pushes, Items after each push equals the last min(n, capacity) values
// pushed, in push order (doc comments on New, Push, and Items). A caller who
// sees a wrong window reads stale or reordered values.
//
// The model keeps a plain slice of the window and trims it from the front.
// The driver pushes each value through the real Buffer and records Items, or
// the panic that Push or Items raised, after every push. The check compares
// each recorded window with the model's, in order.
//
// Limits: a negative capacity panics in New; the docs do not decide it.
package ring_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"example.com/ring"
	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/gen"
)

type history struct {
	Capacity int
	Pushes   []int
}

// window is the public result after one push. Panic holds a recovered panic,
// so a crash is an observation the check can reject.
type window struct {
	Items []int
	Panic string `json:",omitempty"`
}

// expect slides a window of the last Capacity pushes. It shares no code with
// Buffer: no slots, no start index, no modulo.
func expect(h history, _ goracle.Trace) goracle.Trace {
	var want goracle.Trace
	kept := []int{}
	for _, v := range h.Pushes {
		kept = append(kept, v)
		if len(kept) > h.Capacity {
			kept = kept[1:]
		}
		want = append(want, goracle.Observation{Checkpoint: "items", Value: window{Items: slices.Clone(kept)}})
	}
	return want
}

// drive records the window after each push.
func drive(_ context.Context, h history, observe goracle.Observe) error {
	b := ring.New(h.Capacity)
	for _, v := range h.Pushes {
		observe("items", push(b, v))
	}
	return nil
}

func push(b *ring.Buffer, v int) (w window) {
	defer func() {
		if p := recover(); p != nil {
			w = window{Panic: fmt.Sprint(p)}
		}
	}()
	b.Push(v)
	return window{Items: b.Items()}
}

// reached comes from the history: a push past capacity evicts, and capacity
// zero keeps nothing.
func reached(h history, _, _ goracle.Trace) []string {
	switch {
	case h.Capacity == 0:
		return []string{"zero capacity"}
	case len(h.Pushes) > h.Capacity:
		return []string{"evicting"}
	}
	return nil
}

var recent = goracle.Property[history, goracle.Trace]{
	ID: "recent",
	Law: goracle.Law{
		Statement: "For every capacity 0-4 and up to 12 pushes, Items after each push is the last min(n, capacity) pushes in push order.",
		Authority: "Doc comments on ring.New, Buffer.Push, and Buffer.Items.",
		Limits:    "Negative capacity is undecided. Values 0-9 only; the law does not depend on the values.",
	},
	Owns: []string{"ring.go#Buffer.Push", "ring.go#Buffer.Items"},
	Histories: goracle.Generated[history]{
		Fixed: []goracle.FixedHistory[history]{
			{Name: "slide", History: history{Capacity: 2, Pushes: []int{1, 2, 3}}},
		},
		// Capacity and values are drawn independently, so equal values and every
		// wrap position occur. The bounds are the law's stated domain.
		Arbitrary: gen.Struct(
			gen.Field(func(h *history) *int { return &h.Capacity }, gen.Integer(0, 4)),
			gen.Field(func(h *history) *[]int { return &h.Pushes }, gen.Slice(gen.Integer(0, 9), 0, 12)),
		),
		Runs:       100,
		FixedSeeds: []uint64{1},
		States:     []goracle.State{{Name: "evicting"}, {Name: "zero capacity"}},
		Constructed: []goracle.ConstructedHistory[history]{
			// Keep the generated values and capacity in 1-4, then push past it.
			{Name: "overflow", Enters: []string{"evicting"}, Build: func(h history) history {
				h.Capacity = 1 + h.Capacity%4
				for len(h.Pushes) <= h.Capacity {
					h.Pushes = append(h.Pushes, len(h.Pushes))
				}
				return h
			}},
			{Name: "empty", Enters: []string{"zero capacity"}, Build: func(h history) history {
				h.Capacity = 0
				return h
			}},
		},
	},
	Model:   expect,
	Driver:  drive,
	Check:   goracle.Exact[history],
	Reached: reached,
	Calibrations: []goracle.Calibration[history]{
		// Keeping the oldest value instead of the newest is the classic slip.
		{Name: "keep oldest", History: goracle.Fixed("slide"), Law: "items", Fault: goracle.Corrupt(func(tr goracle.Trace, _ history) (goracle.Trace, bool) {
			tr[2].Value = window{Items: []int{1, 2}}
			return tr, true
		})},
	},
}

func TestRecentWindow(t *testing.T) { goracle.Run(t, recent) }
```

What to notice:

- One property for one law. A second law (say, a `Len` method) would be a
  second property sharing `history`, `Generated.Arbitrary`, and the driver.
- The model shares nothing with `Buffer`: no slots, no start index, no
  modulo. A mutant in the modulo arithmetic cannot fool it.
- The driver recovers panics into the observation. A mutant that indexes
  out of range becomes a law violation the gap check can count as a kill,
  not a crash.
- Reach is a predicate over the history (`len(h.Pushes) > h.Capacity`),
  and each declared state has a construction that enters it on every base.
  The fixed case `slide` is a regression and the calibration's target, not
  reach.
- `kept := []int{}` matches `Items`, which never returns nil.
  The framework tells a nil slice from an empty one, so the model
  follows the contract's representation.

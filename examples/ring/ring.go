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

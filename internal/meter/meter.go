// Package meter is the site window of one instrumented test process. A unit
// takes the process-wide window lock with Begin, before it publishes its
// evidence, and gives it back with Release only after it has written its
// last record. So a unit's work and hits are its own, and its records are
// never replaced or removed by another unit, even when tests start units
// from several goroutines, which -test.parallel=1 does not serialize. Hits
// outside every window are startup hits, kept apart, as upstream keeps a
// file's background hits (oracle-gaps/capture-setup.mjs lines 647 to 650).
package meter

import (
	"fmt"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/chrisprijic/goracle/internal/protocol"
)

// Stats is a detached snapshot of what instrumented code recorded in one
// window, or outside every window.
type Stats struct {
	// Seq numbers the process's windows from 1 in Begin order.
	Seq uint64
	// Work counts function entries, loop passes and site evaluations.
	Work uint64
	// Clocked is true when the window made an opaque call, or when a
	// goroutine outlived it or an earlier window of the process, so its
	// work may follow a clock.
	Clocked bool
	// Leaked is true for the first window of the process that a goroutine
	// outlived.
	Leaked bool
	// Hits records the sites reached.
	Hits map[string]bool
	// Infected records the sites where the mutation would change a value.
	Infected map[string]bool
	// Branches records the observed branch directions.
	Branches map[string]uint8
	// Operands holds the first operands each comparison saw.
	Operands map[string][]string
}

// BudgetExceeded is the panic that cuts a unit whose work passed its limit.
type BudgetExceeded struct{ Limit uint64 }

func (e BudgetExceeded) Error() string { return fmt.Sprintf("work exceeded %d operations", e.Limit) }

// mark is what one reached site recorded.
type mark struct {
	infected bool
	branches uint8
	operands []string
}

// tally is what a window, or the time outside every window, recorded. One
// map of marks costs one lookup per hit.
type tally struct {
	work    uint64
	clocked bool
	marks   map[string]*mark
}

var mutant = os.Getenv(string(protocol.Mutant))

// units is the window lock, held from Begin to Release. Its holder alone
// reads and writes routines and leaked, and alone writes window.open, so
// it reads that without the window's lock.
var units sync.Mutex

var (
	// routines counts the goroutines that ran when the window opened.
	routines int
	// leaked says a goroutine outlived a window. It may still run, so the
	// work of every later window may follow a clock.
	leaked bool
)

// ending bounds the time End gives goroutines that are ending, such as a
// worker a WaitGroup joined, which the runtime still counts for a moment.
// Such a worker ends within a fraction of a millisecond. End doubles its
// wait from a microsecond, so it waits about 65 milliseconds in all before
// it calls a goroutine leaked.
const ending = 50 * time.Millisecond

var window = struct {
	sync.Mutex // guards the rest
	open       bool
	cut        bool // the limit has cut the open window
	seq, limit uint64
	unit       tally
	startup    tally
	beforeCut  func(Stats)
	// saved is closed once the cut's beforeCut has returned. Later ticks
	// past the limit, and closing a window that was cut, wait for it, so no
	// tick ends the process before the cut is saved, and no cut is saved
	// after its unit ended. Begin makes it, outside any testing/synctest
	// bubble, because a channel made in a bubble belongs to the bubble and
	// End waits on it from outside.
	saved chan struct{}
}{startup: tally{marks: map[string]*mark{}}}

// Begin waits for the window lock, then opens the window for one unit with
// a work limit, zero for none, and returns the window's Seq. beforeCut runs
// once before the limit cuts the unit, so it can persist the cut: on a
// goroutine with no recover the cut ends the process. Every other tick
// past the limit waits for it to return. It runs outside the window's
// lock, so it may record hits, but it must not tick, since that tick would
// wait for itself. The caller defers Release.
func Begin(limit uint64, beforeCut func(Stats)) uint64 {
	units.Lock()
	window.Lock()
	defer window.Unlock()
	window.seq++
	window.open, window.cut, window.limit, window.beforeCut, window.saved = true, false, limit, beforeCut, make(chan struct{})
	window.unit = tally{clocked: leaked, marks: map[string]*mark{}}
	routines = runtime.NumGoroutine()
	return window.seq
}

// End closes the window and returns its snapshot once its cut, if any, is
// saved. The lock stays held.
func End() Stats {
	window.Lock()
	window.open = false
	s := window.unit.stats(window.seq)
	cut, saved := window.cut, window.saved
	window.Unlock()
	if cut {
		<-saved
	}
	for wait := time.Microsecond; !leaked && runtime.NumGoroutine() > routines; wait *= 2 {
		if wait > ending {
			leaked, s.Leaked = true, true
		} else {
			time.Sleep(wait)
		}
	}
	s.Clocked = s.Clocked || leaked
	return s
}

// Cut reports whether the limit has cut the open window.
func Cut() bool {
	window.Lock()
	defer window.Unlock()
	return window.cut
}

// Release closes the window if End did not, as after a unit that panicked,
// and gives the window lock back.
func Release() {
	if window.open {
		End()
	}
	units.Unlock()
}

// Startup returns a snapshot of the hits outside every window.
func Startup() Stats {
	window.Lock()
	defer window.Unlock()
	return window.startup.stats(0)
}

// Hit records one evaluation of site id, which changes a value under the
// mutation when infected is set, and reports whether id is the process's
// mutation. In a window the evaluation is work, as upstream counts each
// site evaluation (check.mjs lines 2855 to 2858). Only Tick cuts, since
// every loop pass and call ticks. branch, when not zero, is the direction
// an if took. operands, when not nil, renders a comparison's operands: the
// first pair each window sees is kept in a run with no mutation, as
// upstream keeps the first pair of each test and none outside one
// (capture-setup.mjs line 809).
func Hit(id string, infected bool, branch uint8, operands func() string) bool {
	window.Lock()
	t := &window.startup
	if window.open {
		t = &window.unit
		t.work++
	}
	m := t.marks[id]
	if m == nil {
		m = new(mark)
		t.marks[id] = m
	}
	m.infected = m.infected || infected
	m.branches |= branch
	if operands != nil && mutant == "" && window.open && m.operands == nil {
		m.operands = []string{operands()}
	}
	window.Unlock()
	return mutant == id
}

// Tick counts one unit of work in the open window, and marks the window
// Clocked when the work is opaque. Past the window's limit it cuts the
// unit: the first time it runs the beforeCut function, and every time,
// once that has returned, it panics with BudgetExceeded.
func Tick(opaque bool) {
	window.Lock()
	t := &window.unit
	if !window.open {
		window.Unlock()
		return
	}
	t.clocked = t.clocked || opaque
	t.work++
	limit := window.limit
	if limit == 0 || t.work <= limit {
		window.Unlock()
		return
	}
	saved := window.saved
	if window.cut {
		window.Unlock()
		<-saved
		panic(BudgetExceeded{limit})
	}
	window.cut = true
	defer close(saved)
	cut, s := window.beforeCut, t.stats(window.seq)
	window.Unlock()
	cut(s)
	panic(BudgetExceeded{limit})
}

func (t *tally) stats(seq uint64) Stats {
	s := Stats{
		Seq: seq, Work: t.work, Clocked: t.clocked,
		Hits: make(map[string]bool, len(t.marks)), Infected: map[string]bool{}, Branches: map[string]uint8{}, Operands: map[string][]string{},
	}
	for id, m := range t.marks {
		s.Hits[id] = true
		if m.infected {
			s.Infected[id] = true
		}
		if m.branches != 0 {
			s.Branches[id] = m.branches
		}
		if m.operands != nil {
			s.Operands[id] = m.operands
		}
	}
	return s
}

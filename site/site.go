// Package site is the runtime for goracle gaps build overlays.
// Its functions are called by generated Go expressions.
package site

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"reflect"
	"runtime"
	"slices"
	"sync"

	"github.com/chrisprijic/goracle/internal/protocol"
)

// Stats is what one unit recorded: its work, whether a clock or a goroutine
// made its work unreliable, the sites it reached and infected, the branch
// outcomes it saw, and the first operands of each comparison.
type Stats struct {
	Work           uint64
	Clocked        bool
	Hits, Infected map[string]bool
	Branches       map[string]uint8
	Operands       map[string][]string
}

// BudgetExceeded is the panic that cuts a unit whose work passed its limit.
type BudgetExceeded struct{ Limit uint64 }

func (e BudgetExceeded) Error() string { return fmt.Sprintf("work exceeded %d operations", e.Limit) }

var startup = Stats{Hits: map[string]bool{}, Infected: map[string]bool{}, Branches: map[string]uint8{}, Operands: map[string][]string{}}

var active = os.Getenv(string(protocol.Mutant))
var window struct {
	sync.Mutex
	stats    *Stats
	limit    uint64
	cut      func(Stats)
	routines int
	started  bool
}

// Begin opens a unit with a work limit, 0 for none. Units do not overlap.
func Begin(limit uint64) {
	window.Lock()
	defer window.Unlock()
	if window.stats != nil {
		panic("overlapping goracle gaps units")
	}
	window.limit = limit
	window.cut = nil
	window.routines = runtime.NumGoroutine()
	window.started = true
	window.stats = &Stats{Hits: maps.Clone(startup.Hits), Infected: maps.Clone(startup.Infected), Branches: maps.Clone(startup.Branches), Operands: maps.Clone(startup.Operands)}
	for id, o := range window.stats.Operands {
		window.stats.Operands[id] = slices.Clone(o)
	}
}

// End closes the unit that Begin opened and returns what it recorded.
func End() Stats {
	window.Lock()
	defer window.Unlock()
	s := window.stats
	if s == nil {
		panic("goracle gaps: site.End without site.Begin")
	}
	window.stats = nil
	if runtime.NumGoroutine() > window.routines {
		s.Clocked = true
	}
	return *s
}

// BeforeCut registers f to run once, before the panic that cuts the open unit
// at its work limit. On a goroutine with no recover that panic ends the
// process, so f is the last chance to save the verdict. f runs outside the
// lock with a copy of the unit's stats, so it may reach sites itself.
func BeforeCut(f func(Stats)) {
	window.Lock()
	defer window.Unlock()
	window.cut = f
}

// Tick counts a function entry or loop pass. An opaque operation disqualifies
// this unit from deterministic work comparisons.
func Tick(opaque bool) {
	window.Lock()
	s := window.stats
	if s == nil {
		window.Unlock()
		return
	}
	s.Clocked = s.Clocked || opaque
	s.Work++
	limit := window.limit
	if limit == 0 || s.Work <= limit {
		window.Unlock()
		return
	}
	cut := window.cut
	window.cut = nil
	stats := s.clone()
	window.Unlock()
	if cut != nil {
		cut(stats)
	}
	panic(BudgetExceeded{limit})
}

// clone copies the stats with their maps, so the copy can be read while
// the unit goes on recording.
func (s *Stats) clone() Stats {
	c := *s
	c.Hits, c.Infected, c.Branches, c.Operands = maps.Clone(s.Hits), maps.Clone(s.Infected), maps.Clone(s.Branches), maps.Clone(s.Operands)
	return c
}

// hit records that the unit reached site id, and reports whether id is the
// active mutant. operands, when given, shows a comparison's operands. The
// first pair each unit sees is kept, in a run with no mutant active, as
// upstream keeps the first pair of each test (capture-setup.mjs line 809).
func hit(id string, infected bool, branch uint8, operands func() string) bool {
	window.Lock()
	defer window.Unlock()
	s := window.stats
	if !window.started {
		s = &startup
	}
	if s != nil {
		s.Hits[id] = true
		if infected {
			s.Infected[id] = true
		}
		if branch != 0 {
			s.Branches[id] |= branch
		}
		if operands != nil && active == "" && s.Operands[id] == nil {
			s.Operands[id] = []string{operands()}
		}
	}
	return active == id
}

// Active records that site id was reached and reports whether it is the
// active mutant.
func Active(id string) bool { return hit(id, false, 0, nil) }

// Infect is Active for a mutant that changes a value wherever it is reached,
// so that reaching it records an infection.
func Infect(id string) bool { return hit(id, true, 0, nil) }

// Flip negates v when id is the active mutant. Reaching it infects.
func Flip[B ~bool](id string, v B) B {
	if hit(id, true, 0, nil) {
		return !v
	}
	return v
}

// Branch records an if's outcome, and forces it true when yes is the active
// mutant and false when no is.
func Branch[B ~bool](yes, no string, v B) B {
	branch := uint8(1)
	if v {
		branch = 2
	}
	force := hit(yes, !bool(v), branch, nil)
	if hit(no, bool(v), branch, nil) {
		return false
	}
	if force {
		return true
	}
	return v
}

// Order compares once in the original type. Ties distinguish the two operators.
func Order[T cmp.Ordered](id, op string, x, y T) bool {
	swapped := hit(id, x == y, 0, func() string { return scalar(x) + ", " + scalar(y) })
	switch op {
	case "<":
		if swapped {
			return x <= y
		}
		return x < y
	case "<=":
		if swapped {
			return x < y
		}
		return x <= y
	case ">":
		if swapped {
			return x >= y
		}
		return x > y
	default:
		if swapped {
			return x > y
		}
		return x >= y
	}
}

// scalar avoids invoking String or Format methods on production values.
func scalar(x any) string {
	v := reflect.ValueOf(x)
	switch v.Kind() {
	case reflect.String:
		s := v.String()
		if len(s) > 80 {
			s = s[:80] + "…"
		}
		return fmt.Sprintf("%q", s)
	case reflect.Float32, reflect.Float64:
		return fmt.Sprint(v.Float())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return fmt.Sprint(v.Int())
	default:
		return fmt.Sprint(v.Uint())
	}
}

// Logic evaluates x && y or x || y, swapped when id is the active mutant.
func Logic[B ~bool](id string, and bool, x B, y func() B) B {
	if Active(id) {
		and = !and
	}
	if and {
		return x && y()
	}
	return x || y()
}

// Value evaluates eval, or gives the zero value when id is the active mutant.
func Value[T any](id string, eval func() T) (z T) {
	if Active(id) {
		return z
	}
	return eval()
}

// Return gives v, or the zero value when id is the active mutant.
func Return[T any](id string, v T) (z T) {
	if Active(id) {
		return z
	}
	return v
}

type number interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 | ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr | ~float32 | ~float64 | ~complex64 | ~complex128
}

// Arithmetic computes x + y or x - y, swapped when id is the active mutant.
// It infects where the swap changes the value.
func Arithmetic[T number](id string, add bool, x, y T) T {
	if hit(id, x+y != x-y, 0, nil) {
		add = !add
	}
	if add {
		return x + y
	}
	return x - y
}

// Step increments or decrements *p, the other way when id is the active
// mutant. Reaching it infects.
func Step[T number](id string, increase bool, p *T) {
	if Infect(id) {
		increase = !increase
	}
	if increase {
		(*p)++
	} else {
		(*p)--
	}
}

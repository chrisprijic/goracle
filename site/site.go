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
)

type Stats struct {
	Work           uint64
	Clocked        bool
	Hits, Infected map[string]bool
	Branches       map[string]uint8
	Operands       map[string][]string
}

type BudgetExceeded struct{ Limit uint64 }

func (e BudgetExceeded) Error() string { return fmt.Sprintf("work exceeded %d operations", e.Limit) }

var startup = Stats{Hits: map[string]bool{}, Infected: map[string]bool{}, Branches: map[string]uint8{}, Operands: map[string][]string{}}

var active = os.Getenv("GORACLE_MUTANT")
var window struct {
	sync.Mutex
	stats    *Stats
	limit    uint64
	cut      func(Stats)
	routines int
	started  bool
}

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

func End() Stats {
	window.Lock()
	defer window.Unlock()
	s := window.stats
	window.stats = nil
	if runtime.NumGoroutine() > window.routines {
		s.Clocked = true
	}
	return *s
}

// BeforeCut registers f to run once, before the panic that cuts the open unit
// at its work limit. On a goroutine with no recover that panic ends the
// process, so f is the last chance to save the verdict.
func BeforeCut(f func(Stats)) {
	window.Lock()
	defer window.Unlock()
	window.cut = f
}

// Tick counts a function entry or loop pass. An opaque operation disqualifies
// this unit from deterministic work comparisons.
func Tick(opaque bool) {
	window.Lock()
	defer window.Unlock()
	s := window.stats
	if s == nil {
		return
	}
	s.Clocked = s.Clocked || opaque
	s.Work++
	if window.limit != 0 && s.Work > window.limit {
		if cut := window.cut; cut != nil {
			window.cut = nil
			cut(*s)
		}
		panic(BudgetExceeded{window.limit})
	}
}

func hit(id string, infected bool, branch uint8, operands string) bool {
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
		if operands != "" && len(s.Operands[id]) < 3 && !slices.Contains(s.Operands[id], operands) {
			s.Operands[id] = append(s.Operands[id], operands)
		}
	}
	return active == id
}

func Active(id string) bool { return hit(id, false, 0, "") }

// Infect is Active for a mutant that changes a value wherever it is reached,
// so that reaching it records an infection.
func Infect(id string) bool { return hit(id, true, 0, "") }

func Flip[B ~bool](id string, v B) B {
	if hit(id, true, 0, "") {
		return !v
	}
	return v
}

func Branch[B ~bool](yes, no string, v B) B {
	branch := uint8(1)
	if v {
		branch = 2
	}
	force := hit(yes, !bool(v), branch, "")
	if hit(no, bool(v), branch, "") {
		return false
	}
	if force {
		return true
	}
	return v
}

// Order compares once in the original type. Ties distinguish the two operators.
func Order[T cmp.Ordered](id, op string, x, y T) bool {
	var pair string
	if active == "" {
		pair = scalar(x) + ", " + scalar(y)
	}
	swapped := hit(id, x == y, 0, pair)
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

func Logic[B ~bool](id string, and bool, x B, y func() B) B {
	if Active(id) {
		and = !and
	}
	if and {
		return x && y()
	}
	return x || y()
}

func Value[T any](id string, eval func() T) (z T) {
	if Active(id) {
		return z
	}
	return eval()
}

func Return[T any](id string, v T) (z T) {
	if Active(id) {
		return z
	}
	return v
}

type number interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 | ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr | ~float32 | ~float64 | ~complex64 | ~complex128
}

func Arithmetic[T number](id string, add bool, x, y T) T {
	if hit(id, x+y != x-y, 0, "") {
		add = !add
	}
	if add {
		return x + y
	}
	return x - y
}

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

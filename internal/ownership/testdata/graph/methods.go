package graph

import (
	"fmt"
	"sort"
)

type Counter struct{ n int }

func (c *Counter) Add(k int) { c.n += c.check(k) }

func (c Counter) check(k int) int { return k }

func (c Counter) Reset() Counter { return Counter{} }

// Value and Pointer refer to methods as values and method expressions.
func Value(c *Counter) func(int) { return c.Add }

func Expression() func(Counter) Counter { return Counter.Reset }

// Inner's method is promoted through Outer.
type Inner struct{}

func (Inner) Hello() string { return "hi" }

type Outer struct{ Inner }

func Greet(o Outer) string { return o.Hello() }

// Name reads a field and leaves Person's methods unowned.
type Person struct{ name string }

func (p Person) Shout() string { return p.name + "!" }

func Name(p Person) string { return p.name }

// byLen escapes to sort.Interface, so code outside the package may call
// every method in its method set.
type byLen []string

func (s byLen) Len() int           { return len(s) }
func (s byLen) Less(i, j int) bool { return len(s[i]) < len(s[j]) }
func (s byLen) Swap(i, j int)      { s[i], s[j] = s[j], s[i] }

func Sorted(xs []string) []string {
	sort.Sort(byLen(xs))
	return xs
}

type celsius float64

func (c celsius) String() string { return fmt.Sprintf("%.1fC", float64(c)) }

func Format(c celsius) string { return fmt.Sprint(c) }

func Boxed(c celsius) any { return c }

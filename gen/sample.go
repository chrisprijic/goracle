package gen

import (
	"io"
	"iter"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Sample draws n values of a, to see what it draws. Each call picks a
// random seed. It panics when n is negative.
func Sample[T any](a Arbitrary[T], n int) []T {
	return slices.AppendSeq([]T{}, sampled(a, rand.Uint64(), n, "gen.Sample"))
}

// SampleSeed is Sample with a seed, so that it gives the same values each
// time. They are the first n draws that a goracle property makes with that
// seed.
func SampleSeed[T any](a Arbitrary[T], seed uint64, n int) []T {
	return slices.AppendSeq([]T{}, sampled(a, seed, n, "gen.SampleSeed"))
}

// sampled yields draws 0 to n-1 of the seed.
func sampled[T any](a Arbitrary[T], seed uint64, n int, who string) iter.Seq[T] {
	panicIfUnfit(a, who+": a")
	if n < 0 {
		panic(who + ": n " + strconv.Itoa(n) + " is negative")
	}
	return func(yield func(T) bool) {
		for i := range n {
			if !yield(a.Draw(rand.New(rand.NewPCG(seed, uint64(i))), i).Value()) {
				return
			}
		}
	}
}

// Statistics draws n values of a and writes to w the share of them that has
// each label, the largest first. A nil w stands for os.Stdout. The labels
// of a value are what classify returns: a string, or a slice of none or
// more.
//
//	gen.Statistics(nil, gen.Integer(0, 999), func(n int) string {
//		if n < 100 {
//			return "below 100"
//		}
//		return "100 or more"
//	}, 1000)
//
// writes a line for each label, such as
//
//	100 or more..73.40%
//	below 100....26.60%
//
// Each call picks a random seed. It returns the error of w, and panics when
// n is negative.
func Statistics[T any, L string | []string](w io.Writer, a Arbitrary[T], classify func(T) L, n int) error {
	return statistics(w, n, sampled(a, rand.Uint64(), n, "gen.Statistics"), classify)
}

// StatisticsSeed is Statistics for the values that SampleSeed gives.
func StatisticsSeed[T any, L string | []string](w io.Writer, a Arbitrary[T], classify func(T) L, seed uint64, n int) error {
	return statistics(w, n, sampled(a, seed, n, "gen.StatisticsSeed"), classify)
}

func statistics[T any, L string | []string](w io.Writer, n int, values iter.Seq[T], classify func(T) L) error {
	var labels []string // in the order that they first came
	counts := map[string]int{}
	for v := range values {
		var of []string
		switch l := any(classify(v)).(type) {
		case string:
			of = []string{l}
		case []string:
			of = l
		}
		for _, label := range of {
			if counts[label] == 0 {
				labels = append(labels, label)
			}
			counts[label]++
		}
	}
	slices.SortStableFunc(labels, func(a, b string) int { return counts[b] - counts[a] })
	widest := 0
	for _, label := range labels {
		widest = max(widest, utf8.RuneCountInString(label))
	}
	percent := func(label string) string {
		return strconv.FormatFloat(math.Round(10_000*float64(counts[label])/float64(n))/100, 'f', 2, 64) + "%"
	}
	var lines strings.Builder
	for _, label := range labels {
		dots := widest - utf8.RuneCountInString(label) + 2 + len(percent(labels[0])) - len(percent(label))
		lines.WriteString(label + strings.Repeat(".", dots) + percent(label) + "\n")
	}
	if w == nil {
		w = os.Stdout
	}
	_, err := io.WriteString(w, lines.String())
	return err
}

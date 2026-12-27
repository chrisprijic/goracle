package gen_test

import (
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

var numbers = gen.Integer(0, 1_000_000)

func TestSampleSeedGivesTheDrawsOfThatSeed(t *testing.T) {
	var want []int
	for i := range 40 {
		want = append(want, numbers.Draw(stream(7, i), i).Value())
	}
	for _, n := range []int{0, 1, 40} {
		if got := gen.SampleSeed(numbers, 7, n); !slices.Equal(got, want[:n]) {
			t.Errorf("%d values are %v, want %v", n, got, want[:n])
		}
	}
}

func TestSamplePicksAnotherSeedEachTime(t *testing.T) {
	first, second := gen.Sample(numbers, 40), gen.Sample(numbers, 40)
	if len(first) != 40 || len(second) != 40 {
		t.Errorf("drew %d and %d values, want 40", len(first), len(second))
	}
	if slices.Equal(first, second) {
		t.Errorf("two samples are both %v", first)
	}
}

// size gives one label, tags give none or more.
func size(n int) string {
	if n < 250_000 {
		return "bébé"
	}
	return "a large number"
}

func tags(n int) []string {
	var of []string
	if n%2 == 0 {
		of = append(of, "even")
	}
	if n%4 == 0 {
		of = append(of, "by four")
	}
	return of
}

// ramp draws the numbers 0 to 1999 in order, over and over.
func ramp() gen.Arbitrary[int] {
	next := -1
	return gen.Map(gen.Constant(0), func(int) int { next++; return next % 2000 })
}

func TestStatisticsWritesTheShareOfEachLabel(t *testing.T) {
	small := func(n int) string { return size(n * 1000) }
	for name, c := range map[string]struct {
		write func(io.Writer) error
		want  string
	}{
		"one label": {
			func(w io.Writer) error { return gen.Statistics(w, ramp(), small, 2000) },
			"a large number..87.50%\nbébé............12.50%\n",
		},
		"none or more labels": {
			func(w io.Writer) error { return gen.Statistics(w, ramp(), tags, 2000) },
			"even.....50.00%\nby four..25.00%\n",
		},
		"shares of another width": {
			func(w io.Writer) error {
				return gen.Statistics(w, ramp(), func(n int) []string {
					if n%50 == 0 {
						return []string{"every", "rare"}
					}
					return []string{"every"}
				}, 2000)
			},
			"every..100.00%\nrare.....2.00%\n",
		},
		"equal shares, in the order they came": {
			func(w io.Writer) error {
				return gen.Statistics(w, ramp(), func(n int) string { return string(rune('z' - n)) }, 3)
			},
			"z..33.33%\ny..33.33%\nx..33.33%\n",
		},
		"no labels": {func(w io.Writer) error { return gen.Statistics(w, ramp(), func(int) []string { return nil }, 5) }, ""},
		"no values": {func(w io.Writer) error { return gen.Statistics(w, ramp(), small, 0) }, ""},
	} {
		var got strings.Builder
		if err := c.write(&got); err != nil || got.String() != c.want {
			t.Errorf("%s: wrote\n%s(error %v), want\n%s", name, got.String(), err, c.want)
		}
	}
}

func TestStatisticsSeedClassifiesTheValuesOfSampleSeed(t *testing.T) {
	var got []int
	err := gen.StatisticsSeed(io.Discard, numbers, func(n int) string { got = append(got, n); return "" }, 7, 40)
	if want := gen.SampleSeed(numbers, 7, 40); err != nil || !slices.Equal(got, want) {
		t.Errorf("classified %v (error %v), want %v", got, err, want)
	}
	first, second := got, []int{}
	_ = gen.Statistics(io.Discard, numbers, func(n int) string { second = append(second, n); return "" }, 40)
	if slices.Equal(first, second) {
		t.Errorf("Statistics drew the values of seed 7 too")
	}
}

func TestStatisticsClassifiesEachValueBeforeItDrawsTheNext(t *testing.T) {
	drawn, classified := 0, 0
	counted := gen.Map(gen.Bool(), func(bool) int { drawn++; return drawn })
	_ = gen.Statistics(io.Discard, counted, func(int) string {
		if classified++; drawn != classified {
			t.Fatalf("drew %d values before it classified value %d", drawn, classified)
		}
		return ""
	}, 100)
}

// fast-check 4.10.2 prints these shares. Two of them are not the nearest
// hundredth, because it multiplies a share that is already rounded.
func TestStatisticsRoundsSharesAsFastCheckDoes(t *testing.T) {
	for want, c := range map[string]struct{ count, of int }{
		"no...96.88%\nyes...3.13%\n": {1, 32},
		"no...99.43%\nyes...0.57%\n": {23, 4000},
		"no...98.98%\nyes...1.02%\n": {41, 4000},
	} {
		var got strings.Builder
		seen := 0
		_ = gen.Statistics(&got, gen.Bool(), func(bool) string {
			if seen++; seen <= c.count {
				return "yes"
			}
			return "no"
		}, c.of)
		if got.String() != want {
			t.Errorf("%d of %d: wrote\n%swant\n%s", c.count, c.of, got.String(), want)
		}
	}
}

// full takes one line and then fails.
type full struct{ lines []string }

func (f *full) Write(line []byte) (int, error) {
	f.lines = append(f.lines, string(line))
	if len(f.lines) > 1 {
		return 0, errors.New("disk full")
	}
	return len(line), nil
}

func TestStatisticsWritesALineAtATimeUntilItsWriterFails(t *testing.T) {
	var w full
	err := gen.Statistics(&w, ramp(), func(n int) string { return string(rune('z' - n)) }, 4)
	if want := []string{"z..25.00%\n", "y..25.00%\n"}; err == nil || err.Error() != "disk full" || !slices.Equal(w.lines, want) {
		t.Errorf("wrote %q (error %v), want %q and disk full", w.lines, err, want)
	}
}

func TestStatisticsWritesToTheConsoleByDefault(t *testing.T) {
	console := os.Stdout
	defer func() { os.Stdout = console }()
	file, err := os.Create(t.TempDir() + "/console")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	os.Stdout = file
	if err := gen.Statistics(nil, gen.Constant(1), size, 5); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(file.Name()); err != nil || string(got) != "bébé..100.00%\n" {
		t.Errorf("wrote %q (error %v)", got, err)
	}
}

func TestSamplesPanicOnABadCall(t *testing.T) {
	var zero gen.Arbitrary[int]
	for want, call := range map[string]func(){
		"gen.Sample: n -1 is negative":         func() { gen.Sample(numbers, -1) },
		"gen.SampleSeed: n -1 is negative":     func() { gen.SampleSeed(numbers, 1, -1) },
		"gen.Statistics: n -1 is negative":     func() { _ = gen.Statistics(nil, numbers, size, -1) },
		"gen.StatisticsSeed: n -1 is negative": func() { _ = gen.StatisticsSeed(nil, numbers, size, 1, -1) },
	} {
		if got := panics(call); got != want {
			t.Errorf("got panic %v, want %s", got, want)
		}
	}
	if got, _ := panics(func() { gen.Sample(zero, 1) }).(string); !strings.HasPrefix(got, "gen.Sample: a ") {
		t.Errorf("got panic %q on the zero Arbitrary", got)
	}
}

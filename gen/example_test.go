package gen_test

import (
	"fmt"
	"math"
	"math/rand/v2"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/chrisprijic/goracle/gen"
)

func ExampleStructOf() {
	type size struct {
		Width, Height int
		Unit          string
	}
	sizes := gen.StructOf[size](gen.Integer(1, 100), gen.Integer(1, 100), gen.ConstantFrom("px", "em"))
	fmt.Printf("%+v\n", gen.SampleSeed(sizes, 1, 1)[0])
	// Output:
	// {Width:9 Height:5 Unit:px}
}

func ExampleWeight() {
	requests := gen.OneOf(
		gen.Weight(9, gen.Constant("read")),
		gen.Constant("delete"),
	)
	deletes := 0
	for _, r := range gen.SampleSeed(requests, 1, 1000) {
		if r == "delete" {
			deletes++
		}
	}
	fmt.Println(deletes, "of 1000")
	// Output:
	// 111 of 1000
}

func ExampleSubset() {
	permissions := gen.Subset([]string{"read", "write", "admin"}, 0, 3)
	for _, v := range gen.SampleSeed(permissions, 1, 5) {
		fmt.Println(v)
	}
	// Output:
	// [read write]
	// [write]
	// []
	// [write]
	// [read write admin]
}

func ExampleShuffle() {
	events := gen.Shuffle([]string{"created", "paid", "shipped"}, 3, 3)
	for _, v := range gen.SampleSeed(events, 1, 3) {
		fmt.Println(v)
	}
	// Output:
	// [paid shipped created]
	// [paid shipped created]
	// [shipped created paid]
}

func ExampleStringMatching() {
	version := regexp.MustCompile(`^v\d+\.\d+\.\d+$`)
	versions := gen.StringMatching(version, 12)
	for _, v := range gen.SampleSeed(versions, 1, 5) {
		fmt.Println(v)
	}
	// Output:
	// v5.4.27
	// v9.2393.8
	// v41.9.50
	// v889.3.2
	// v8.3.4591
}

// A job's seed never explains a failure by being small, so it stays as drawn
// and the shrink spends its time on the size.
func ExampleNoShrink() {
	type job struct {
		Seed uint32
		Size int
	}
	jobs := gen.StructOf[job](
		gen.NoShrink(gen.Integer[uint32](0, math.MaxUint32)),
		gen.Integer(0, 100),
	)
	drawn := jobs.Draw(rand.New(rand.NewPCG(1, 0)), 0)
	fmt.Println(drawn.Value())
	for smaller := range drawn.Shrinks() {
		fmt.Println("  or", smaller.Value())
	}
	// Output:
	// {1247826774 4}
	//   or {1247826774 0}
	//   or {1247826774 2}
	//   or {1247826774 3}
}

// HTTP header names ignore case, so a server must find each of these.
func ExampleMixedCase() {
	headers := gen.MixedCase(gen.ConstantFrom("content-type", "etag"))
	for _, v := range gen.SampleSeed(headers, 1, 4) {
		fmt.Println(v)
	}
	// Output:
	// etag
	// cOnTEnt-TypE
	// cOnTeNt-type
	// coNteNt-typE
}

func ExampleUUID() {
	ids := gen.UUID(4, 7)
	for _, v := range gen.SampleSeed(ids, 1, 4) {
		fmt.Println(v)
	}
	// Output:
	// 4a605356-0014-4000-bfff-fff3d284df9c
	// 0000000c-001b-4000-8000-00100000000a
	// 00000008-0001-4000-ab1c-2f8e947094b0
	// ffffffe8-0002-4000-8294-a9f4ffffffec
}

// One address has many spellings. A filter that compares text misses some.
func ExampleIPv6() {
	for _, s := range gen.SampleSeed(gen.IPv6(), 1, 5) {
		fmt.Println(s, "is", netip.MustParseAddr(s))
	}
	// Output:
	// ::c:8b3:6a6 is ::c:8b3:6a6
	// 5:2d3:d:fed:: is 5:2d3:d:fed::
	// 0a:eb::110.119.70.251 is a:eb::6e77:46fb
	// a01:c:c8e6:6bd6::d36:229.1.233.175 is a01:c:c8e6:6bd6:0:d36:e501:e9af
	// ::20:0:3ba7:a393:273a:253.251.89.3 is 0:20:0:3ba7:a393:273a:fdfb:5903
}

func ExampleEmailAddress() {
	for _, v := range gen.SampleSeed(gen.EmailAddress(), 1, 4) {
		fmt.Println(v)
	}
	// Output:
	// b$4-6qh1@3r5.ewd
	// 86xyq~*#lx.efgcbc.rbye.f~jq.e.lt$%zm198/'.$=6$bpr!.qu._%`@7o0e9jzibfj.59.fa
	// y@q8eo21sc.ayy
	// ?.dn.`s3.`u29.c^.zlc|69.!pv$!~46v.z4.dfed.bc72a/2m/*.$0m!{7@d.va
}

func ExampleWebURL() {
	links := gen.WebURL(gen.WebURLOptions{
		Authority:           gen.WebAuthorityOptions{WithPort: true},
		WithQueryParameters: true,
	})
	for _, v := range gen.SampleSeed(links, 1, 5) {
		fmt.Println(v)
	}
	// Output:
	// https://e.ze:55610?'
	// http://a5efnj.td:65531//?,%F2%9E%AF%B0g@bd
	// http://gqe9bx.is:16476?%F2%BE%93%A0E&4Z=
	// http://5dijdnnbb7r.qth:64604//R//&
	// https://r51.zm:11/k/7//H//-/,?%F4%8F%BF%BFf%F0%AA%86%98%F1%80%81%8E'%F2%8C%A6%BD
}

func ExampleJSON() {
	for _, v := range gen.SampleSeed(gen.JSON(2), 3, 5) {
		fmt.Println(v)
	}
	// Output:
	// null
	// false
	// []
	// null
	// {",I 3 ":null,"jR!Qs:ZDPT":{},"{.&e":null}
}

// A shop in New York opens at nine, whatever the clocks do that day.
func ExampleDate() {
	newYork, err := time.LoadLocation("America/New_York")
	if err != nil {
		panic(err)
	}
	year := func(y int) time.Time { return time.Date(y, 1, 1, 0, 0, 0, 0, newYork) }
	days := gen.Map(gen.Date(year(2024), year(2026)), func(t time.Time) time.Time {
		y, m, d := t.In(newYork).Date()
		return time.Date(y, m, d, 9, 0, 0, 0, newYork)
	})
	for _, v := range gen.SampleSeed(days, 1, 4) {
		fmt.Println(v)
	}
	// Output:
	// 2024-03-15 09:00:00 -0400 EDT
	// 2024-01-01 09:00:00 -0500 EST
	// 2024-01-01 09:00:00 -0500 EST
	// 2025-12-31 09:00:00 -0500 EST
}

// A sort must keep every element, whatever the order it is given.
func ExampleCompareFunc() {
	for _, compare := range gen.SampleSeed(gen.CompareFunc[string](), 1, 3) {
		names := []string{"ann", "bob", "cid", "dee"}
		slices.SortFunc(names, compare)
		fmt.Println(names)
	}
	// Output:
	// [cid bob dee ann]
	// [cid ann dee bob]
	// [bob cid ann dee]
}

func ExampleLorem() {
	for _, text := range gen.SampleSeed(gen.Lorem(5), 1, 4) {
		fmt.Println(text)
	}
	// Output:
	// lorem
	// augue enim nibh nisl non
	// sed ut sed
	// enim cursus in in et
}

// Statistics shows whether a generator reaches the cases that matter. A
// function that drops repeated names is tested only by a list that has some.
func ExampleStatisticsSeed() {
	repeats := func(names []string) string {
		seen := map[string]bool{}
		for _, name := range names {
			if seen[name] {
				return "repeats a name"
			}
			seen[name] = true
		}
		return "all different"
	}
	anyText := gen.Slice(gen.String(gen.PrintableASCII(), 1, 8), 0, 5)
	fewNames := gen.Slice(gen.ConstantFrom("ann", "bob", "cid", "dee"), 0, 5)
	_ = gen.StatisticsSeed(nil, anyText, repeats, 1, 1000)
	_ = gen.StatisticsSeed(nil, fewNames, repeats, 1, 1000)
	// Output:
	// all different...99.90%
	// repeats a name...0.10%
	// all different...54.60%
	// repeats a name..45.40%
}

func ExampleSampleSeed() {
	fmt.Println(gen.SampleSeed(gen.Integer(-50, 50), 1, 8))
	// Output:
	// [-41 4 3 50 -27 50 15 0]
}

// Two sorts of the same names, each of which changes its input, need a copy
// each.
func ExampleClone() {
	names := gen.Clone(gen.Slice(gen.ConstantFrom("ann", "bob", "cid", "dee"), 4, 4), 2)
	for _, copies := range gen.SampleSeed(names, 1, 2) {
		fmt.Print(copies[0], " ")
		slices.Sort(copies[0])
		slices.SortFunc(copies[1], strings.Compare)
		fmt.Println(slices.Equal(copies[0], copies[1]))
	}
	// Output:
	// [cid bob bob bob] true
	// [cid cid ann bob] true
}

func ExamplePrintableRune() {
	names := gen.String(gen.PrintableRune(), 3, 6)
	for _, name := range gen.SampleSeed(names, 1, 3) {
		fmt.Printf("%s has %d characters in %d bytes\n", name, len([]rune(name)), len(name))
	}
	// Output:
	// ぃば繨ד‑ has 5 characters in 14 bytes
	// 𝟜🌚Û has 3 characters in 10 bytes
	// 愵Oง has 3 characters in 7 bytes
}

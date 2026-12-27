package gen_test

import (
	"fmt"
	"net/netip"
	"time"

	"github.com/chrisprijic/goracle/gen"
)

type Method string

type Request struct {
	Method Method
	Status int
	Cached bool
}

type Visit struct {
	From     netip.Addr
	At       time.Time
	Requests []Request
	Proxy    *netip.Addr // nil for a direct visit
}

// Addrs draws addresses of the net/netip package, whose fields are not
// exported.
func Addrs() gen.Arbitrary[netip.Addr] {
	return gen.MapBack(gen.IPv4(), netip.MustParseAddr,
		func(a netip.Addr) (string, bool) { return a.String(), true })
}

// The rules cover what the types do not tell. Derive draws the rest: the
// requests, whether one was cached, and whether there is a proxy.
func ExampleDerive() {
	day := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	web := gen.Rules{
		Addrs(),
		gen.Date(day, day.AddDate(0, 0, 1)),
		gen.ConstantFrom[Method]("GET", "POST"),
		gen.Override[Request]("Status", gen.ConstantFrom(200, 404, 500)),
	}
	for _, v := range gen.SampleSeed(gen.Derive[Visit](web), 2, 2) {
		fmt.Println(v.From, v.At.Format(time.TimeOnly), v.Requests, v.Proxy)
	}

	// The same rules, for a day on which every request failed.
	failed := gen.Override[Request]("Status", gen.Constant(500))
	fmt.Println(gen.SampleSeed(gen.Derive[[]Request](web, failed), 2, 1))
	// Output:
	// 7.248.253.30 08:39:44 [{GET 500 true} {GET 404 false} {GET 200 false} {POST 500 false}] 147.136.68.5
	// 28.2.5.0 23:59:59 [] 112.1.124.146
	// [[{GET 500 true} {GET 500 false} {GET 500 false} {GET 500 true} {POST 500 false}]]
}

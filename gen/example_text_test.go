package gen_test

import (
	"encoding/base64"
	"fmt"

	"github.com/chrisprijic/goracle/gen"
)

func ExampleBase64String() {
	for _, s := range gen.SampleSeed(gen.Base64String(4, 12), 1, 4) {
		b, err := base64.StdEncoding.DecodeString(s)
		fmt.Println(s, len(b), "bytes", err)
	}
	// Output:
	// 8g== 1 bytes <nil>
	// BgMCfkgGBC4= 8 bytes <nil>
	// BA== 1 bytes <nil>
	// APT8BqbdBL4d 9 bytes <nil>
}

func ExampleLoremSentences() {
	for _, text := range gen.SampleSeed(gen.LoremSentences(2), 3, 2) {
		fmt.Println(text)
	}
	// Output:
	// Eu vitae.
	// Convallis in.
}

func ExampleULID() {
	for _, id := range gen.SampleSeed(gen.ULID(), 1, 3) {
		fmt.Println(id)
	}
	// Output:
	// 07HH560MTP0000000WZZZZZZZF
	// 0000000019000000150000000P
	// 000000001500000001C9NHRBWE
}

func ExampleJSONValue() {
	for _, v := range gen.SampleSeed(gen.JSONValue(1), 6, 5) {
		fmt.Printf("%T %v\n", v, v)
	}
	// Output:
	// <nil> <nil>
	// []interface {} []
	// map[string]interface {} map[VYHR``Ky=_:2.5879220219553775e+298 jwx@S:!-v[\b]
	// []interface {} [false false]
	// <nil> <nil>
}

func ExampleIPv4() {
	fmt.Println(gen.SampleSeed(gen.IPv4(), 1, 4))
	// Output:
	// [248.6.4.2 172.6.3.2 250.1.0.74 168.0.244.252]
}

// A browser opens each of these, so a check that blocks 127.0.0.1 by its text
// misses most of its spellings.
func ExampleIPv4Extended() {
	fmt.Println(gen.SampleSeed(gen.IPv4Extended(), 1, 6))
	// Output:
	// [12 253.0x3.234.00 0370.142.2.0x5e 0xfa.9742836 696586748 0x50.253.1.0x1c]
}

func ExampleDomain() {
	fmt.Println(gen.SampleSeed(gen.Domain(), 1, 4))
	// Output:
	// [azu3vlesc.uvo dfq5cdf-v5db.bz q.rl 5.cg]
}

func ExampleWebAuthority() {
	hosts := gen.WebAuthority(gen.WebAuthorityOptions{WithIPv4: true, WithUserInfo: true, WithPort: true})
	for _, h := range gen.SampleSeed(hosts, 1, 4) {
		fmt.Println(h)
	}
	// Output:
	// @sc.uvo:58065
	// %F1%8D%BE%BB%F3%9D%84%8DRD%F1%9F%A3%BEajCv@z8gvd.dd:50558
	// dd@255.6.119.70:65521
	// %F2%9A%96%AD*'%F0%9F%A2%BA%E5%84%A7E&*PB@7.150.229.104:29485
}

func ExampleWebPath() {
	fmt.Printf("%q\n", gen.SampleSeed(gen.WebPath(), 7, 4))
	// Output:
	// ["/J%F0%9B%BB%9BCb(*m:Rn" "/J/*/" "/" "//%E9%B3%A3/"]
}

func ExampleWebSegment() {
	fmt.Printf("%q\n", gen.SampleSeed(gen.WebSegment(), 1, 5))
	// Output:
	// ["" "%F3%BE%86%8DR:gb*+*f" "" "%13*%08u%F2%91%A7%85,b)a%F2%AE%BC%AD" "p%F3%A8%9F%9F"]
}

func ExampleWebQueryParameters() {
	fmt.Printf("%q\n", gen.SampleSeed(gen.WebQueryParameters(), 1, 5))
	// Output:
	// ["" "%F3%BE%86%8DS/gb,;,f" "" "%13,%08v%F2%91%A7%85=b+a%F2%AE%BC%AD" "p%F3%A8%9F%9F"]
}

func ExampleWebFragments() {
	fmt.Printf("%q\n", gen.SampleSeed(gen.WebFragments(), 2, 5))
	// Output:
	// ["v3XBkr8%F3%B0%98%B0Q" "KG%03Af" "J(V+TAkU.T" "c0@" "9B%02"]
}

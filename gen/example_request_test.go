package gen_test

import (
	"bufio"
	"fmt"
	"net/http"
	"strings"

	"github.com/chrisprijic/goracle/gen"
)

// apiCall is what a client sends to a server.
type apiCall struct {
	Method  string
	Path    string
	Headers map[string]string
	Body    string
}

// text is the call as it travels over the network.
func (c apiCall) text() string {
	s := c.Method + " " + c.Path + " HTTP/1.1\r\nHost: shop.example\r\n"
	for name, value := range c.Headers {
		s += name + ": " + value + "\r\n"
	}
	return s + fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(c.Body), c.Body)
}

// Most calls to a shop read from it. The rest send JSON. Clients write the
// names of headers in any case, and some send a request ID.
func apiCalls() gen.Arbitrary[apiCall] {
	paths := gen.Filter(gen.WebPath(), func(p string) bool { return strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") })
	headers := gen.OneOf(
		gen.Constant(map[string]string{}),
		gen.MapOf(gen.MixedCase(gen.Constant("x-request-id")), gen.UUID(4), 1, 1),
	)
	return gen.OneOf(
		gen.Weight(3, gen.StructOf[apiCall](gen.Constant("GET"), paths, headers, gen.Constant(""))),
		gen.StructOf[apiCall](gen.ConstantFrom("POST", "PUT"), paths, headers, gen.JSON(2)),
	)
}

// A server must read back what the client meant, however it is spelled.
func Example_request() {
	for _, c := range gen.SampleSeed(apiCalls(), 5, 5) {
		r, err := http.ReadRequest(bufio.NewReader(strings.NewReader(c.text())))
		if err != nil {
			fmt.Println(err)
			return
		}
		fmt.Printf("%s %s id=%q, %d bytes\n", r.Method, r.URL.EscapedPath(), r.Header.Get("X-Request-ID"), r.ContentLength)
	}
	// Output:
	// POST /n id="0000000a-0003-4000-98bd-cca4ffffffe4", 9 bytes
	// POST / id="", 100 bytes
	// POST /* id="", 44 bytes
	// GET /OT!xPEa id="", 0 bytes
	// GET /jwen%F2%82%AD%B5 id="", 0 bytes
}

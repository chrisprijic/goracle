package gen_test

import (
	"fmt"
	"net/netip"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

func TestIPv4DrawsAddressesInTheirOneForm(t *testing.T) {
	roundTrips(t, gen.IPv4(), func(s string) error {
		addr, err := netip.ParseAddr(s)
		if err == nil && (!addr.Is4() || addr.String() != s) {
			err = fmt.Errorf("it is %v", addr)
		}
		return err
	})
	refuses(t, gen.IPv4(), "gen.IPv4", "", "1.2.3", "1.2.3.4.5", "1.2.3.256", "1.2.3.04", "::ffff:1.2.3.4", "1.2.3.4 ")
}

// parseExtended reads an address as the WHATWG URL Standard says.
func parseExtended(s string) (uint32, error) {
	parts := strings.Split(s, ".")
	if len(parts) > 4 {
		return 0, fmt.Errorf("%d parts", len(parts))
	}
	var addr uint64
	for i, p := range parts {
		var n uint64
		var err error
		switch {
		case strings.HasPrefix(p, "0x"):
			_, err = fmt.Sscanf(p[2:]+" ", "%x ", &n)
		case len(p) > 1 && p[0] == '0':
			_, err = fmt.Sscanf(p[1:]+" ", "%o ", &n)
		default:
			_, err = fmt.Sscanf(p+" ", "%d ", &n)
		}
		if err != nil {
			return 0, err
		}
		left := 1 // how many bytes this part stands for
		if i == len(parts)-1 {
			left = 4 - i
		}
		if n >= 1<<(8*left) {
			return 0, fmt.Errorf("%s is too large for %d bytes", p, left)
		}
		addr = addr<<(8*left) | n
	}
	return uint32(addr), nil
}

func TestIPv4ExtendedDrawsEveryFormBrowsersAccept(t *testing.T) {
	forms := map[string]bool{}
	roundTrips(t, gen.IPv4Extended(), func(s string) error {
		forms[fmt.Sprint("parts ", strings.Count(s, ".")+1)] = true
		last := s[strings.LastIndex(s, ".")+1:]
		switch {
		case strings.HasPrefix(last, "0x"):
			forms["hexadecimal"] = true
		case len(last) > 1 && last[0] == '0':
			forms["octal"] = true
		default:
			forms["decimal"] = true
		}
		_, err := parseExtended(s)
		return err
	})
	if len(forms) != 7 {
		t.Errorf("forms drawn: %v, want 1 to 4 parts in 3 bases", forms)
	}
	for _, s := range []string{"127.1", "0x7f000001", "017700000001", "192.168.0x101", "0.0.0.0", "00", "0x0", "4294967295", "1.16777215", "1.2.65535"} {
		if got := mustBack(t, gen.IPv4Extended(), s).Value(); got != s {
			t.Errorf("%s comes back as %s", s, got)
		}
	}
	refuses(t, gen.IPv4Extended(), "gen.IPv4Extended", "", ".", "1.", "1.2.3.4.5", "256.1", "1.2.65536", "1.16777216", "4294967296",
		"08", "0x", "0xFF", "0x0f", "007", "+1", "-1", "1_0", " 1")
}

func TestIPv6DrawsEveryFormThatParses(t *testing.T) {
	forms := map[string]bool{}
	roundTrips(t, gen.IPv6(), func(s string) error {
		before, _, short := strings.Cut(s, "::")
		groups := 0
		if before != "" {
			groups = strings.Count(before, ":") + 1
		}
		forms[fmt.Sprint(short, short && s[len(s)-1] == ':', strings.Contains(s, "."))] = true
		if short {
			forms[fmt.Sprint("before ", groups)] = true
		}
		addr, err := netip.ParseAddr(s)
		if err == nil && !addr.Is6() {
			err = fmt.Errorf("it is %v", addr)
		}
		return err
	})
	if len(forms) != 5+8 {
		t.Errorf("%d forms drawn, want 13: %v", len(forms), forms)
	}
}

func TestIPv6TakesBackEveryForm(t *testing.T) {
	for _, s := range []string{"::", "::1", "1::", "2001:db8::1", "2001:0db8:0000:0000:0000:0000:0000:0001", "::ffff:192.0.2.1",
		"1:2:3:4:5:6:7::", "1:2:3:4:5:6::8", "::2:3:4:5:6:7:8", "1:2:3:4:5:6:1.2.3.4", "fe80::1:2"} {
		if _, err := netip.ParseAddr(s); err != nil {
			t.Fatal(err)
		}
		if got := mustBack(t, gen.IPv6(), s).Value(); got != s {
			t.Errorf("%s comes back as %s", s, got)
		}
	}
	refuses(t, gen.IPv6(), "gen.IPv6", "", ":", ":::", "1::2::3", "1:2:3:4:5:6:7", "1:2:3:4:5:6:7:8::", "::1:2:3:4:5:6:7:8", "1:2:3:4:5:6:7:8:9",
		"12345::", "::g", "::A", "1.2.3.4", "::1.2.3.4:1", "::1.2.3.256", "fe80::1%eth0", "1:2:3:4:5:6:7:1.2.3.4")
}

func TestAddressesShrinkTowardZero(t *testing.T) {
	always := func(string) bool { return true }
	for _, c := range []struct {
		a     gen.Arbitrary[string]
		fails func(string) bool
		want  []string
	}{
		{gen.IPv4(), always, []string{"0.0.0.0"}},
		{gen.IPv4(), func(s string) bool { a := netip.MustParseAddr(s).As4(); return a[2] > 200 }, []string{"0.0.201.0"}},
		{gen.IPv4Extended(), always, []string{"0", "0.0", "0.0.0", "0.0.0.0"}},
		{gen.IPv6(), always, []string{"::", "::0", "::0:0", "::0.0.0.0", "::0:0:0", "::0:0.0.0.0", "::0:0:0:0", "::0:0:0.0.0.0", "::0:0:0:0:0", "::0:0:0:0.0.0.0",
			"::0:0:0:0:0:0", "::0:0:0:0:0.0.0.0", "::0:0:0:0:0:0:0", "::0:0:0:0:0:0.0.0.0", "0:0:0:0:0:0:0:0", "0:0:0:0:0:0:0.0.0.0"}},
	} {
		ends := map[string]bool{}
		for seed := range uint64(300) {
			tree := c.a.Draw(stream(seed, 0), 0)
			if c.fails(tree.Value()) {
				got, _ := shrink(tree, c.fails)
				ends[got.Value()] = true
			}
		}
		for _, w := range c.want {
			if !ends[w] {
				t.Errorf("no draw shrinks to %s", w)
			}
			delete(ends, w)
		}
		if len(ends) != 0 {
			t.Errorf("draws shrink to %v too", ends)
		}
	}
}

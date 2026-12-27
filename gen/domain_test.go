package gen_test

import (
	"fmt"
	"net/mail"
	"net/url"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

const domainForm = `([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}`

func TestDomainDrawsHostNames(t *testing.T) {
	seen := map[string]bool{}
	form := matches(domainForm)
	roundTrips(t, gen.Domain(), func(s string) error {
		seen[fmt.Sprint(strings.Count(s, "."), " dots")] = true
		seen[fmt.Sprint("dash ", strings.Contains(s, "-"))] = true
		if u, err := url.Parse("https://" + s); err != nil || u.Hostname() != s {
			return fmt.Errorf("net/url reads the host %v, %v", u, err)
		}
		return form(s)
	})
	if len(seen) != 4 {
		t.Errorf("drew only %v", seen)
	}
}

func TestDomainTakesBackUpToTheLimitsOfTheDNS(t *testing.T) {
	label := strings.Repeat("a", 62) + "9"
	longest := strings.Repeat(label+".", 3) + strings.Repeat("a", 57) + ".com" // 253 characters
	for _, s := range []string{"example.com", "www.my-shop.co.uk", "1.2.3.example.museum", "a--b.org", label + "." + strings.Repeat("z", 63), longest} {
		if got := mustBack(t, gen.Domain(), s).Value(); got != s {
			t.Errorf("%s comes back as %s", s, got)
		}
	}
	refuses(t, gen.Domain(), "gen.Domain", "", "com", ".com", "a..com", "a.com.", "a.c", "a.c0m", "-a.com", "a-.com", "a_b.com", "A.com", "é.com",
		"xn--caf-dma.com", "a.b@c.com", "a"+label+".com", "a.a"+strings.Repeat("z", 63), strings.TrimSuffix(longest, "com")+"info")
}

func TestEmailAddressDrawsWhatAMailParserReads(t *testing.T) {
	form := matches("[a-z0-9!#$%&'*+/=?^_`{|}~-]+(\\.[a-z0-9!#$%&'*+/=?^_`{|}~-]+)*@" + domainForm)
	marks := map[rune]bool{}
	longest := 0
	roundTrips(t, gen.EmailAddress(), func(s string) error {
		local, _, _ := strings.Cut(s, "@")
		longest = max(longest, len(local))
		for _, c := range local {
			if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyz0123456789", c) {
				marks[c] = true
			}
		}
		if len(local) > 64 {
			return fmt.Errorf("%d characters before the @", len(local))
		}
		a, err := mail.ParseAddress(s)
		if err == nil && a.Address != s {
			err = fmt.Errorf("it reads as %s", a.Address)
		}
		if err != nil {
			return err
		}
		return form(s)
	})
	if len(marks) != 20 || longest < 60 {
		t.Errorf("%d marks and up to %d characters before the @, want 20 and nearly 64", len(marks), longest)
	}
}

func TestEmailAddressTakesBackPlainAddresses(t *testing.T) {
	name := strings.Repeat("n", 64)
	for _, s := range []string{"first.last+tag@example.com", "a@mail.example.co.uk", name + "@a.org"} {
		if got := mustBack(t, gen.EmailAddress(), s).Value(); got != s {
			t.Errorf("%s comes back as %s", s, got)
		}
	}
	refuses(t, gen.EmailAddress(), "gen.EmailAddress", "", "a", "@a.org", "a@", "a@b", "a@b@c.org", ".a@b.org", "a.@b.org", "a..b@c.org",
		`"a b"@c.org`, "a b@c.org", "A@b.org", "Ann <a@b.org>", "a@[1.2.3.4]", name+"n@a.org")
}

func TestDomainsAndAddressesShrinkToTheShortest(t *testing.T) {
	always := func(string) bool { return true }
	for _, c := range []struct {
		a     gen.Arbitrary[string]
		fails func(string) bool
		want  string
	}{
		{gen.Domain(), always, "a.aa"},
		{gen.Domain(), func(s string) bool { return strings.Count(s, ".") == 2 }, "a.a.aa"},
		{gen.Domain(), func(s string) bool { return strings.Contains(s, "-") }, "a-a.aa"},
		{gen.EmailAddress(), always, "a@a.aa"},
		{gen.EmailAddress(), func(s string) bool { return strings.Contains(s, "+") }, "+@a.aa"},
		{gen.EmailAddress(), func(s string) bool { return strings.Index(s, "@") > 20 }, ""},
	} {
		for seed := range uint64(100) {
			tree := c.a.Draw(stream(seed, 0), 0)
			if !c.fails(tree.Value()) {
				continue
			}
			got, _ := shrink(tree, c.fails)
			if c.want == "" { // several words may share the 21 characters
				if strings.Index(got.Value(), "@") != 21 || strings.Trim(got.Value(), "a.") != "@" {
					t.Errorf("seed %d shrinks to %s, want 21 characters of a and dots before the @", seed, got.Value())
				}
			} else if got.Value() != c.want {
				t.Errorf("seed %d shrinks to %s, want %s", seed, got.Value(), c.want)
			}
		}
	}
}

package gen_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/gen"
)

var everything = gen.WebURLOptions{
	Authority:           gen.WebAuthorityOptions{WithIPv4: true, WithIPv6: true, WithIPv4Extended: true, WithUserInfo: true, WithPort: true},
	WithQueryParameters: true,
	WithFragments:       true,
}

// saw counts what a test wants to see drawn.
type saw map[string]int

func (s saw) note(what string, yes bool) {
	if yes {
		s[what]++
	}
}

func TestWebURLDrawsWhatNetURLReads(t *testing.T) {
	seen := saw{}
	roundTrips(t, gen.WebURL(everything), func(s string) error {
		u, err := url.Parse(s)
		if err != nil {
			return err
		}
		if u.Scheme != "http" && u.Scheme != "https" || u.Host == "" || u.Opaque != "" {
			return fmt.Errorf("it reads as %#v", u)
		}
		seen.note(u.Scheme, true)
		seen.note("user", u.User != nil)
		seen.note("no user", u.User == nil)
		seen.note("port", u.Port() != "")
		seen.note("no port", u.Port() == "")
		seen.note("path", u.Path != "")
		seen.note("no path", u.Path == "")
		seen.note("query", strings.Contains(s, "?"))
		seen.note("no query", !strings.Contains(s, "?"))
		seen.note("fragment", strings.Contains(s, "#"))
		seen.note("no fragment", !strings.Contains(s, "#"))
		seen.note("IPv6", strings.Contains(u.Host, "["))
		seen.note("hexadecimal", strings.HasPrefix(u.Hostname(), "0x"))
		seen.note("domain", strings.Contains("abcdefghijklmnopqrstuvwxyz", u.Hostname()[len(u.Hostname())-1:]) && !strings.Contains(u.Host, "[") && !strings.Contains(u.Host, "0x"))
		return nil
	})
	if len(seen) != 15 {
		t.Errorf("drew only %d of 15 kinds: %v", len(seen), seen)
	}
}

func TestWebURLDrawsOnlyWhatItsOptionsAllow(t *testing.T) {
	plain := matches(`https?://` + domainForm + `(/[^?#]*)?`)
	roundTrips(t, gen.WebURL(gen.WebURLOptions{}), plain)
	roundTrips(t, gen.WebURL(gen.WebURLOptions{ValidSchemes: []string{"ftp", "Git+ssh"}, WithFragments: true}),
		matches(`(ftp|Git\+ssh)://`+domainForm+`(/[^?#]*)?(#[^#]*)?`))
	for _, c := range []struct {
		options gen.WebAuthorityOptions
		form    string
	}{
		{gen.WebAuthorityOptions{}, domainForm},
		{gen.WebAuthorityOptions{WithIPv4: true}, domainForm + `|\d+\.\d+\.\d+\.\d+`},
		{gen.WebAuthorityOptions{WithIPv6: true}, domainForm + `|\[[0-9a-f:.]+\]`},
		{gen.WebAuthorityOptions{WithIPv4Extended: true}, domainForm + `|[0-9a-fx.]+`},
		{gen.WebAuthorityOptions{WithUserInfo: true}, `([^@]*@)?` + domainForm},
		{gen.WebAuthorityOptions{WithPort: true}, domainForm + `(:\d+)?`},
	} {
		all, plain := matches(c.form), matches(domainForm)
		other := false
		roundTrips(t, gen.WebAuthority(c.options), func(s string) error {
			other = other || plain(s) != nil
			return all(s)
		})
		if other == (c.options == gen.WebAuthorityOptions{}) {
			t.Errorf("%+v draws more than domains: %v", c.options, other)
		}
	}
	refuses(t, gen.WebURL(gen.WebURLOptions{}), "gen.WebURL", "", "a.org", "ftp://a.org", "http:/a.org", "http://", "http:///a", "http://a.org?a", "http://a.org#a",
		"http://a.org:80", "http://me@a.org", "http://1.2.3.4", "HTTP://a.org")
}

func TestWebURLTakesBackRealURLs(t *testing.T) {
	a := gen.WebURL(everything)
	for _, s := range []string{
		"https://example.com",
		"https://example.com/",
		"https://user:pass@example.com:8080/a//b.html?q=caf%C3%A9&x=1/2?3#top?/",
		"http://[2001:db8::1]:80/%F0%9F%98%80",
		"http://0x7f.1?#",
		"http://@1.2.3.4:0",
	} {
		if got := mustBack(t, a, s).Value(); got != s {
			t.Errorf("%s comes back as %s", s, got)
		}
	}
	refuses(t, a, "gen.WebURL", "http://a.org/%", "http://a.org/%4", "http://a.org/%zz", "http://a.org/%c3%a9", "http://a.org/%C3", "http://a.org/%FF",
		"http://a.org/a b", "http://a.org/é", "http://a.org/[", "http://a.org#a#b", "http://a.org:65536", "http://a.org:080", "http://a.org:", "http://a@b@c.org",
		"http://[::1", "http://[[::1]]", "http://::1", "http://a.org\n")
}

func TestWebURLPanicsOnABadScheme(t *testing.T) {
	for _, scheme := range []string{"", "1a", "http:", "a b", "é", "a\u212a"} {
		if got, want := panics(func() { gen.WebURL(gen.WebURLOptions{ValidSchemes: []string{"http", scheme}}) }), fmt.Sprintf("gen.WebURL: %q is not a scheme", scheme); got != want {
			t.Errorf("got panic %v, want %s", got, want)
		}
	}
}

func TestWebPartsDrawEveryCharacterTheyMay(t *testing.T) {
	const alphanumeric = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	for who, c := range map[string]struct {
		a     gen.Arbitrary[string]
		marks string
	}{
		"gen.WebSegment":         {gen.WebSegment(), "-._~!$&'()*+,;=:@"},
		"gen.WebPath":            {gen.WebPath(), "-._~!$&'()*+,;=:@/"},
		"gen.WebQueryParameters": {gen.WebQueryParameters(), "-._~!$&'()*+,;=:@/?"},
		"gen.WebFragments":       {gen.WebFragments(), "-._~!$&'()*+,;=:@/?"},
	} {
		chars := map[rune]bool{}
		for i := range 3000 {
			s := c.a.Draw(stream(1, i), i).Value()
			if _, err := url.PathUnescape(s); err != nil {
				t.Fatalf("%s drew %q: %v", who, s, err)
			}
			for _, r := range s {
				chars[r] = true
			}
		}
		if want := len(alphanumeric) + len(c.marks) + 1; len(chars) != want { // 1 for %
			t.Errorf("%s drew %d characters, want %d", who, len(chars), want)
		}
		for r := range chars {
			if !strings.ContainsRune(alphanumeric+c.marks+"%", r) {
				t.Errorf("%s drew %q", who, r)
			}
		}
		roundTrips(t, c.a, func(string) error { return nil })
		long := strings.TrimPrefix(strings.Repeat("/abc%20", 20), "/")
		if who == "gen.WebPath" {
			long = "/" + long
		} else if who == "gen.WebSegment" {
			long = strings.ReplaceAll(long, "/", "")
		}
		if got := mustBack(t, c.a, long).Value(); got != long {
			t.Errorf("%s takes back %q as %q", who, long, got)
		}
		refuses(t, c.a, who, "a#", "%", "é")
	}
	refuses(t, gen.WebSegment(), "gen.WebSegment", "a/b", "a?")
	refuses(t, gen.WebPath(), "gen.WebPath", "a", "a/b", "/a?")
}

func TestWebURLShrinksToTheShortest(t *testing.T) {
	a := gen.WebURL(gen.WebURLOptions{WithQueryParameters: true, WithFragments: true, Authority: gen.WebAuthorityOptions{WithPort: true, WithUserInfo: true}})
	for want, fails := range map[string]func(string) bool{
		"http://a.aa":      func(string) bool { return true },
		"http://a.aa:1000": func(s string) bool { u, _ := url.Parse(s); return len(u.Port()) > 3 },
		"http://a.aa/%00":  func(s string) bool { u, _ := url.Parse(s); return strings.Contains(u.RawPath+u.EscapedPath(), "%") },
		"http://a.aa?":     func(s string) bool { return strings.Contains(s, "?") && !strings.Contains(s, "#") },
		"http://@a.aa#": func(s string) bool {
			return strings.Contains(s, "@a") && strings.Contains(s, "#") && !strings.Contains(s, "?")
		},
		"http://a.a.aa//": func(s string) bool {
			u, _ := url.Parse(s)
			return strings.Count(u.Host, ".") == 2 && strings.Count(u.EscapedPath(), "/") == 2
		},
		"https://a.aa": func(s string) bool { return strings.HasPrefix(s, "https") },
	} {
		tree, seed := failing(t, a, fails)
		if got, _ := shrink(tree, fails); got.Value() != want {
			t.Errorf("seed %d shrinks %s to %s, want %s", seed, tree.Value(), got.Value(), want)
		}
	}
}

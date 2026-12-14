package instrument

import "testing"

func TestImportable(t *testing.T) {
	for _, c := range []struct {
		from, path string
		want       bool
	}{
		{"example.org/a", "iter", true},
		{"example.org/a", "example.org/b", true},
		{"example.org/a/x", "example.org/a/internal/y", true},
		{"example.org/a", "example.org/a/internal", true},
		{"example.org/ab", "example.org/a/internal/y", false},
		{"example.org/a", "internal/abi", false},
		{"example.org/a", "example.org/a/vendor/example.org/b", false},
		{"example.org/a", "vendor/golang.org/x/net/idna", false},
	} {
		if got := importable(c.from, c.path); got != c.want {
			t.Errorf("importable(%q, %q) = %t", c.from, c.path, got)
		}
	}
}

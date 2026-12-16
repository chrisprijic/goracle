package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuthoredMutation(t *testing.T) {
	const src = `package quote
// Keep a <= b here.
func (*List[T]) Accept(a, b int) bool {
	return a <= b && "a <= b" != ""
}
`
	dir := t.TempDir()
	file := filepath.Join(dir, "a.json")
	if err := os.WriteFile(file, []byte(`[
{"id":"lt","source":"quote.go","find":"return a <= b","replace":"return a < b","intent":"reject ties","author":"review"},
{"id":"ambiguous","source":"quote.go","find":"a <= b","replace":"a < b","intent":"reject ties","author":"review"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	ms, err := readAuthored(dir, map[string][]byte{"quote.go": []byte(src)})
	if err != nil || len(ms) != 2 {
		t.Fatalf("%v %v", ms, err)
	}
	if ms[0].Function != "List.Accept" || string(ms[0].patch) != strings.Replace(src, "return a <= b", "return a < b", 1) || ms[1].patch != nil {
		t.Fatal(ms)
	}
}

// An authored edit belongs to the declaration its first changed byte is in,
// wherever its find text starts.
func TestAuthoredDeclaration(t *testing.T) {
	const src = "package p\n\nvar Max = 5 // seconds\n\nvar Low, High = 0, 7\n\n// Allowed is a limit.\nfunc Allowed() int { return 1 }\n\nconst (\n\tA = 2\n\tB = 3\n)\n\nvar _, Both = pair(1)\n\nconst (\n\t_ = iota + 1\n\tOne\n)\n\nconst (\n\t_ = iota * 4\n\tFour\n)\n"
	for _, c := range []struct{ find, replace, want string }{
		{"var Max = 5", "var Max = 6", "Max"},
		{"var Max", "const Max", "Max"},
		{"7", "8", "High"},
		{"var Low, High = 0", "var Low, High = 1", "Low"},
		{"// Allowed is a limit.\nfunc Allowed() int { return 1", "// Allowed is a limit.\nfunc Allowed() int { return 2", "Allowed"},
		{"A = 2\n\tB = 3", "A = 2\n\tB = 4", "B"},
		{"return 1", "return 10", "Allowed"},
		{"Max = 5 ", "Max = 50 ", "Max"},
		{"Max = 5 // seconds", "Max = 5 * 2 // seconds", "Max"},
		{"pair(1)", "pair(2)", "Both"},
		{"iota + 1", "iota + 2", "One"},
		{"iota * 4", "iota * 5", "Four"},
	} {
		dir := t.TempDir()
		b, _ := json.Marshal(map[string]string{"id": "a", "source": "p.go", "find": c.find, "replace": c.replace, "intent": "i", "author": "review"})
		if err := os.WriteFile(filepath.Join(dir, "a.json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
		ms, err := readAuthored(dir, map[string][]byte{"p.go": []byte(src)})
		if err != nil || len(ms) != 1 || ms[0].Function != c.want {
			t.Errorf("%q to %q: %+v, %v; want %s", c.find, c.replace, ms, err, c.want)
		}
	}
}

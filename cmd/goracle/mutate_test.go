package main

import (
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

func TestSemanticSelection(t *testing.T) {
	o, err := parse([]string{"--source", "mutate.go", "--only", "a,b", "--only", "file#c,d"}, os.Stderr)
	if err != nil {
		t.Fatal(err)
	}
	ms, err := o.selectMutations([]mutation{{ID: "a"}, {ID: "b"}, {ID: "c", Key: "file#c,d"}, {ID: "d"}})
	if err != nil || len(ms) != 3 {
		t.Fatalf("%v %v", ms, err)
	}
}

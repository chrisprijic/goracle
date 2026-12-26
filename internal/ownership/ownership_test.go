package ownership

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func analyze(t *testing.T, dir string) *Graph {
	t.Helper()
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	g, err := Analyze(t.Context(), abs)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

type owns struct {
	entry, file, symbol string
	want                bool
}

func checkOwns(t *testing.T, g *Graph, cases []owns) {
	t.Helper()
	for _, c := range cases {
		if got := g.Owns([]string{c.entry}, c.file, c.symbol); got != c.want {
			t.Errorf("Owns(%q, %s#%s) = %v, want %v", c.entry, c.file, c.symbol, got, c.want)
		}
	}
}

func TestOwnsCallTree(t *testing.T) {
	g := analyze(t, "testdata/graph")
	t.Run("calls", func(t *testing.T) {
		checkOwns(t, g, []owns{
			{"calls.go#Entry", "calls.go", "Entry", true},
			{"calls.go#Entry", "leaf.go", "Helper", true},
			{"calls.go#Entry", "leaf.go", "Leaf", true},
			{"calls.go#Entry", "calls.go", "Nested", true},
			{"calls.go#Entry", "calls.go", "Unrelated", false},
			{"calls.go#Entry", "leaf.go", "registry", false},
			{"calls.go#Ping", "calls.go", "Pong", true},
			{"calls.go#Pong", "calls.go", "Ping", true},
			{"calls.go#Ping", "calls.go", "Entry", false},
			{"calls.go#init", "calls.go", "Entry", true},
			{"calls.go#init", "leaf.go", "Leaf", true},
			{"calls.go#init", "leaf.go", "registry", true},
			{"leaf.go#Leaf", "calls.go", "Entry", false},
		})
	})
	t.Run("package data", func(t *testing.T) {
		checkOwns(t, g, []owns{
			{"calls.go#Entry", "leaf.go", "limit", true},
			{"calls.go#Entry", "leaf.go", "base", true},
			{"leaf.go#limit", "leaf.go", "limit", true},
			{"leaf.go#limit", "leaf.go", "base", true},
			{"leaf.go#limit", "leaf.go", "Leaf", false},
			{"leaf.go#high", "leaf.go", "low", true},
			{"leaf.go#second", "leaf.go", "first", true},
			{"leaf.go#twenty", "leaf.go", "twenty", true},
			{"leaf.go#twenty", "leaf.go", "ten", false},
			{"leaf.go#twenty", "leaf.go", "_", false},
		})
	})
	t.Run("methods", func(t *testing.T) {
		checkOwns(t, g, []owns{
			{"methods.go#Counter.Add", "methods.go", "Counter.check", true},
			{"methods.go#Counter.Add", "methods.go", "Counter.Reset", false},
			{"methods.go#Value", "methods.go", "Counter.Add", true},
			{"methods.go#Value", "methods.go", "Counter.check", true},
			{"methods.go#Expression", "methods.go", "Counter.Reset", true},
			{"methods.go#Expression", "methods.go", "Counter.Add", false},
			{"methods.go#Greet", "methods.go", "Inner.Hello", true},
			{"methods.go#Name", "methods.go", "Person.Shout", false},
		})
	})
	t.Run("interface escape", func(t *testing.T) {
		checkOwns(t, g, []owns{
			{"methods.go#Sorted", "methods.go", "byLen.Len", true},
			{"methods.go#Sorted", "methods.go", "byLen.Less", true},
			{"methods.go#Sorted", "methods.go", "byLen.Swap", true},
			{"methods.go#Format", "methods.go", "celsius.String", true},
			{"methods.go#Boxed", "methods.go", "celsius.String", true},
			{"methods.go#Sorted", "methods.go", "celsius.String", false},
		})
	})
	t.Run("dispatch", func(t *testing.T) {
		checkOwns(t, g, []owns{
			{"dispatch.go#Total", "dispatch.go", "Square.Area", true},
			{"dispatch.go#Total", "dispatch.go", "Circle.Area", true},
			{"dispatch.go#Total", "dispatch.go", "Weird.Area", false},
			{"dispatch.go#Total", "dispatch.go", "Line.Length", false},
			{"dispatch.go#Largest", "dispatch.go", "Square.Area", true},
			{"dispatch.go#Largest", "dispatch.go", "Circle.Area", true},
			{"dispatch.go#Largest", "dispatch.go", "Weird.Area", false},
		})
	})
	t.Run("generics", func(t *testing.T) {
		checkOwns(t, g, []owns{
			{"generic.go#PushOne", "generic.go", "Stack.Push", true},
			{"generic.go#PushOne", "generic.go", "Stack.Pop", false},
			{"generic.go#Doubled", "generic.go", "Map", true},
			{"generic.go#Doubled", "generic.go", "Double", true},
			{"generic.go#Doubled", "generic.go", "Triple", false},
			{"generic.go#Stack.Pop", "generic.go", "Stack.Push", false},
		})
	})
	t.Run("tables and aliases", func(t *testing.T) {
		checkOwns(t, g, []owns{
			{"tables.go#Apply", "tables.go", "ops", true},
			{"tables.go#Apply", "tables.go", "Inc", true},
			{"tables.go#Apply", "tables.go", "Dec", true},
			{"tables.go#Apply", "tables.go", "Orphan", false},
			{"tables.go#CallAlias", "tables.go", "Alias", true},
			{"tables.go#CallAlias", "tables.go", "Inc", true},
			{"tables.go#CallAlias", "tables.go", "Impl.Do", true},
			{"tables.go#CallAlias", "tables.go", "Dec", false},
			{"tables.go#ops", "tables.go", "Dec", true},
		})
	})
}

func TestOwnsWholeFileIsDirect(t *testing.T) {
	g := analyze(t, "testdata/graph")
	checkOwns(t, g, []owns{
		{"leaf.go", "leaf.go", "Helper", true},
		{"leaf.go", "leaf.go", "", true},
		{"leaf.go", "leaf.go", "anything", true},
		{"calls.go", "leaf.go", "Helper", false},
		{"calls.go#Entry", "calls.go", "", false},
		{"missing.go#Entry", "calls.go", "Entry", false},
	})
	if !g.Owns([]string{"tables.go", "calls.go#Ping"}, "calls.go", "Pong") {
		t.Error("one owning entry among several should own")
	}
	if g.Owns(nil, "calls.go", "Entry") {
		t.Error("no entries should own nothing")
	}
}

func TestListsOnlyTheNamedText(t *testing.T) {
	g := analyze(t, "testdata/graph")
	for _, c := range []owns{
		{"calls.go#Entry", "calls.go", "Entry", true},
		{"calls.go#Entry", "leaf.go", "Helper", false},
		{"calls.go#Entry", "calls.go", "Nested", false},
		{"calls.go#Entry", "calls.go", "", false},
		{"calls.go#init", "calls.go", "init", true},
		{"leaf.go#high", "leaf.go", "low", true},
		{"leaf.go#low", "leaf.go", "low", true},
		{"leaf.go#second", "leaf.go", "first", true},
		{"leaf.go#limit", "leaf.go", "base", false},
		{"leaf.go", "leaf.go", "Helper", true},
		{"leaf.go", "leaf.go", "", true},
		{"leaf.go", "calls.go", "Entry", false},
		{"missing.go#Entry", "calls.go", "Entry", false},
	} {
		if got := g.Lists([]string{c.entry}, c.file, c.symbol); got != c.want {
			t.Errorf("Lists(%q, %s#%s) = %v, want %v", c.entry, c.file, c.symbol, got, c.want)
		}
		if c.want && !g.Owns([]string{c.entry}, c.file, c.symbol) {
			t.Errorf("Lists(%q, %s#%s) without Owns", c.entry, c.file, c.symbol)
		}
	}
}

func TestOwnsConcurrently(t *testing.T) {
	g := analyze(t, "testdata/graph")
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if !g.Owns([]string{"calls.go#Entry"}, "leaf.go", "Leaf") || g.Owns([]string{"calls.go#Entry"}, "calls.go", "Unrelated") {
				t.Error("concurrent Owns disagrees with the call tree")
			}
		}()
	}
	wg.Wait()
}

func TestValidate(t *testing.T) {
	g := analyze(t, "testdata/graph")
	valid := []string{"calls.go", "calls.go#Entry", "calls.go#init", "methods.go#Counter.Add", "generic.go#Stack.Push", "leaf.go#limit", "leaf.go#base", "tables.go#Alias"}
	if err := g.Validate(valid); err != nil {
		t.Errorf("Validate(valid) = %v", err)
	}
	invalid := []string{"", "missing.go", "ignored.go#Ignored", "missing.go#Entry", "calls.go#Missing", "methods.go#Counter", "methods.go#Add", "calls.go#", "graph/calls.go#Entry", "graph_test.go", "graph_test.go#TestEntry"}
	for _, entry := range invalid {
		if err := g.Validate([]string{entry}); err == nil {
			t.Errorf("Validate(%q) = nil, want a refusal", entry)
		}
	}
	err := g.Validate(append(valid, invalid[1:]...))
	if err == nil {
		t.Fatal("Validate(mixed) = nil")
	}
	for _, entry := range invalid[1:] {
		if !strings.Contains(err.Error(), "owns entry \""+entry+"\"") {
			t.Errorf("Validate(mixed) does not report %q:\n%v", entry, err)
		}
	}
	for _, entry := range valid {
		if strings.Contains(err.Error(), "owns entry \""+entry+"\"") {
			t.Errorf("Validate(mixed) reports valid entry %q", entry)
		}
	}
}

// An entry that names a directory refuses, naming it as one.
func TestValidateDirectory(t *testing.T) {
	g := analyze(t, module(t, map[string]string{"p.go": "package p\n\nfunc F() {}\n", "sub/q.go": "package sub\n"}))
	for _, entry := range []string{"sub", "sub/", "sub#F", "."} {
		if err := g.Validate([]string{entry}); err == nil || !strings.Contains(err.Error(), "names a directory") {
			t.Errorf("Validate(%q) = %v, want a directory refusal", entry, err)
		}
	}
	if err := g.Validate([]string{"sub/q.go"}); err == nil || strings.Contains(err.Error(), "names a directory") {
		t.Errorf("Validate(sub/q.go) = %v, want the base name refusal", err)
	}
}

func TestAnalyzeExample(t *testing.T) {
	g := analyze(t, "../../examples/quota")
	if err := g.Validate([]string{"quota.go#Quota.Spend"}); err != nil {
		t.Fatal(err)
	}
	if !g.Owns([]string{"quota.go#Quota.Spend"}, "quota.go", "Quota.Spend") {
		t.Error("the example's own entry does not own Quota.Spend")
	}
	got := g.Declarations()
	want := []string{"quota.go#Quota.Spend"}
	if len(got) != 2 || !equal(got["TestSpend"], want) || !equal(got["TestLegacyQuota"], want) {
		t.Errorf("Declarations() = %v, want TestSpend and TestLegacyQuota: %v", got, want)
	}
}

func TestAnalyzeRefuses(t *testing.T) {
	if _, err := Analyze(t.Context(), "testdata/graph"); err == nil {
		t.Error("Analyze(relative) = nil error")
	}
	for name, files := range map[string]map[string]string{
		"type error": {"p.go": "package p\n\nfunc F() int { return missing() }\n"},
		"syntax":     {"p.go": "package p\n\nfunc F( {\n"},
		"no package": {"README": "nothing\n"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Analyze(t.Context(), module(t, files)); err == nil {
				t.Error("Analyze = nil error")
			}
		})
	}
}

// module writes files into a new module named fixture and returns its
// directory.
func module(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files["go.mod"] = "module fixture\n\ngo 1.23\n"
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func equal(a, b []string) bool { return strings.Join(a, "\n") == strings.Join(b, "\n") }

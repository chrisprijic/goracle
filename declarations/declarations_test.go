package declarations

import (
	"reflect"
	"testing"
)

// Read gives each top-level test's entries as plain data.
func TestRead(t *testing.T) {
	d, err := Read("../testdata/meter")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{"TestWork": {"meter.go#Sum"}, "TestProgress": {"meter.go#Stop"}}
	if len(d.Problems) != 0 || !reflect.DeepEqual(d.Tests, want) {
		t.Fatalf("%+v", d)
	}
}

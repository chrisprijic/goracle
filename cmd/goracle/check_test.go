package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// --audit-reuse audits about its fraction of the stored mutants. It audited
// a 256th of that before.
func TestAuditFraction(t *testing.T) {
	n := 0
	for i := range 2000 {
		if audited(fmt.Sprint("key", i), 0.25) {
			n++
		}
	}
	if n < 400 || n > 600 {
		t.Fatalf("0.25 audited %d of 2000", n)
	}
	if !audited("key", 1) {
		t.Fatal("1 audits every stored mutant")
	}
}

// The first error ends the check, and the mutants after it do not run. Each
// mutant run here leaves a record that cannot be read, so with one context
// only the first mutant runs after the three baseline runs.
func TestFirstErrorStops(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, body := range map[string]string{
		"go.mod":   "module example.org/stops\n\ngo 1.26.0\nrequire github.com/chrisprijic/goracle v0.0.0\nreplace github.com/chrisprijic/goracle => " + strconv.Quote(root) + "\n",
		"stops.go": "package stops\n\nfunc Span(a, b int) (int, bool) { return b - a + 1, a > b || a < 0 }\n",
		"stops_test.go": `package stops

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	goracle "github.com/chrisprijic/goracle/next"
)

func TestSpan(t *testing.T) {
	f, err := os.OpenFile(os.Getenv("STOPS_RUNS"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(os.Getenv("GORACLE_MUTANT") + "\n")
	f.Close()
	if os.Getenv("GORACLE_MUTANT") != "" {
		os.WriteFile(filepath.Join(os.Getenv("GORACLE_EVIDENCE_DIR"), "broken.json"), []byte("{"), 0o600)
	}
	goracle.Run(t, goracle.Property[[2]int, goracle.Trace]{
		ID:        "span",
		Law:       goracle.Law{Statement: "Span counts a range and flags a bad one.", Authority: "Span documentation", Limits: "Three ranges."},
		Owns:      []string{"stops.go#Span"},
		Histories: goracle.Enumerated[[2]int]{Cases: [][2]int{{1, 3}, {3, 1}, {-1, 2}}},
		Label:     func(h [2]int) string { return fmt.Sprint(h) },
		Model: func(h [2]int, _ goracle.Trace) goracle.Trace {
			n, bad := h[1]-h[0]+1, h[0] > h[1] || h[0] < 0
			if bad {
				n = -n
			}
			return goracle.Trace{{Checkpoint: "span", Value: n}}
		},
		Driver: func(_ context.Context, h [2]int, observe goracle.Observe) error {
			n, bad := Span(h[0], h[1])
			if bad {
				n = -n
			}
			observe("span", n)
			return nil
		},
		Check: goracle.Exact[[2]int],
	})
}
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GOWORK", "off")
	if out, err := exec.Command("go", "-C", dir, "mod", "tidy").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	runs := filepath.Join(dir, "runs")
	t.Setenv("STOPS_RUNS", runs)
	var output bytes.Buffer
	if code := runGaps([]string{"--no-store", "--contexts", "1", "--package", dir, "--source", "stops.go", "--out", filepath.Join(dir, "out")}, &output, &output); code != 3 {
		t.Fatalf("exit %d\n%s", code, output.String())
	}
	b, err := os.ReadFile(runs)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n"); len(lines) != 4 || lines[3] == "" {
		t.Fatalf("runs %q\n%s", lines, output.String())
	}
}

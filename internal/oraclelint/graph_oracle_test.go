// Lint must finish even when a helper calls itself or when several helpers
// share the next callee. This checks the registration and test recognition
// rules through Lint, including the helper summaries in effects.go.
//
//	oraclelint.Lint(opts, "./...") // → finishes for two mutually recursive helpers
//	oraclelint.Lint(opts, "./...") // → finishes for a chain with three calls per level
//
// A file with twelve helpers can describe half a million call paths. The
// caller pays for one lint. The upstream registration and recognition laws
// allow two seconds for it. The driver uses a real module per input. It
// measures elapsed time including setup and exercises Go function cycles
// because Go rejects import cycles. The diagnostic laws run separately.
package oraclelint_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	g "github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/internal/oraclelint"
)

type helperGraph struct {
	Depth   int
	Cycle   bool
	Handles handleFile
	Entries entryFile
}

func (h helperGraph) files() map[string]string {
	var b strings.Builder
	b.WriteString("package fixture\nimport \"testing\"\n")
	for i := range h.Depth {
		fmt.Fprintf(&b, "func h%d(t *testing.T) { h%d(t); h%d(t); h%d(t) }\n", i, i+1, i+1, i+1)
	}
	fmt.Fprintf(&b, "func h%d(t *testing.T) {", h.Depth)
	if h.Cycle {
		b.WriteString("h0(t)")
	}
	b.WriteString("}\n")
	return map[string]string{
		"helpers_test.go":      b.String(),
		"graph_oracle_test.go": "package fixture\nimport \"testing\"\nfunc TestGraph(t *testing.T) { h0(t) }\n",
	}
}

func TestLintTermination(t *testing.T) {
	p := g.Property[helperGraph, bool]{
		ID:   "lint.termination",
		Owns: []string{"effects.go#loader.summarize", "rule_unittest.go#checkNoUnitTest", "oraclelint.go#testEntry"},
		Law:  g.Law{Name: "budget", Statement: "Each lint of a helper graph, test entry file or testing handle file finishes within two seconds.", Authority: "Registration-only and test-source-recognition budget checks at ef99779", Limits: "Wall time for a local fixture. At most twelve levels with fan-out three."},
		Cases: []g.Case[helperGraph]{
			{Name: "shared", History: helperGraph{Depth: 12}},
			{Name: "cycle", History: helperGraph{Depth: 1, Cycle: true}},
		},
		Generate: func(t *g.Tape) helperGraph {
			return helperGraph{Depth: 1 + t.Intn(12), Cycle: t.Intn(2) == 0, Handles: generateHandles(t), Entries: generateEntries(t)}
		},
		Seeds: []uint64{17}, Runs: 12,
		Model: func(helperGraph) g.Trace[bool] { return g.Trace[bool]{{Checkpoint: "budget", Value: true}} },
		Driver: func(h helperGraph, r *g.Recorder[bool]) error {
			for _, files := range []map[string]string{h.files(), h.Handles.files(), h.Entries.files()} {
				start := time.Now()
				if _, err := lintFixture("fixture", files, oraclelint.Options{}, ofRule("no-unit-test", false)); err != nil {
					return err
				}
				if time.Since(start) > 2*time.Second {
					r.Observe("budget", false)
					return nil
				}
			}
			r.Observe("budget", true)
			return nil
		},
		Calibrations: []g.Calibration[helperGraph, bool]{{Name: "revisit every path", Case: "shared", Law: "budget", Corrupt: func(t g.Trace[bool]) g.Trace[bool] { t[0].Value = false; return t }}},
	}
	p.Run(t)
}

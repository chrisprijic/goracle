// This oracle owns the public entry to static ownership:
// declarations.Analyze reads the same package, and so answers the same,
// however its directory is spelled. It owns declarations.go#Analyze.
//
//	declarations.Analyze("/tmp/real/p")             // → the graph of package p
//	declarations.Analyze("../../tmp/link/./sub/..") // → the same declarations, owners and refusals
//
// Why can one package have many spellings? A caller passes a path relative
// to its working directory, through a symlink such as macOS's /var, or with
// dot segments and a trailing slash, and all of them name one directory.
//
// Two parts decide the answer: the spelling resolves to one real directory,
// and the analysis of that directory gives the declarations of each test,
// the problems, which units each entry owns and which entries it refuses.
//
// The law, from the Analyze documentation in declarations.go and
// docs/port.md, Declarations, call trees and test discovery: spelling
// independence (any spelling of a package directory gives the analysis of
// the directory itself). Upstream path-spelling has the matching law for
// report paths. Its forward-slash spelling has no Go counterpart, since Go
// paths keep the host separator.
//
// This is a relation, not a model: what the analysis says of a package is
// owned by the ownership oracles, and here both sides come from the real
// Analyze. The driver writes one package and analyzes its real directory,
// then the spelled one.
//
// Limits: one package with a call chain and up to three declaring tests.
// Spellings are relative, symlinked, dot-segmented and trailing-slashed, or
// any mix. Windows volume and UNC spellings are not drawn.
package declarations_test

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
	"github.com/chrisprijic/goracle/declarations"
	"github.com/chrisprijic/goracle/internal/ownership"
)

type spelled struct {
	Funcs    int   // F0 to F(Funcs-1), each calling the next
	Owns     []int // TestXi declares a.go#F(Owns[i])
	Relative bool
	Symlink  bool
	Dots     bool
	Trailing bool
}

type analysis struct {
	Declared []string `json:",omitempty"`
	Problems []string `json:",omitempty"`
	Owned    []string `json:",omitempty"`
	Refused  []string `json:",omitempty"`
	Error    string   `json:",omitempty"`
}

func genSpelled(t *goracle.Tape) spelled {
	h := spelled{Funcs: 1 + t.Intn(4), Relative: t.Bool(), Symlink: t.Bool(), Dots: t.Bool(), Trailing: t.Bool()}
	for range t.Intn(4) {
		h.Owns = append(h.Owns, t.Intn(h.Funcs+1)) // F(Funcs) names nothing
	}
	return h
}

func files(h spelled) map[string]string {
	a := "package p\n"
	for i := range h.Funcs {
		next := ""
		if i+1 < h.Funcs {
			next = fmt.Sprintf("F%d()", i+1)
		}
		a += fmt.Sprintf("\nfunc F%d() { %s }\n", i, next)
	}
	t := "package p\n\nimport \"testing\"\n\ntype prop struct{ Owns []string }\n"
	for i, f := range h.Owns {
		t += fmt.Sprintf("\nfunc TestX%d(t *testing.T) { _ = prop{Owns: []string{\"a.go#F%d\"}} }\n", i, f)
	}
	t += "\nfunc TestOpaque(t *testing.T) { _ = prop{Owns: append([]string(nil), os())} }\n\nfunc os() string { return \"a.go\" }\n"
	return map[string]string{"go.mod": "module example.org/p\n\ngo 1.26.0\n", "a.go": a, "p_test.go": t}
}

// spell writes the spelling of real that h draws, making the symlink it
// needs under root.
func spell(h spelled, root, real string) (string, error) {
	dir := real
	if h.Symlink {
		dir = filepath.Join(root, "link")
		if err := os.Symlink(real, dir); err != nil {
			return "", err
		}
	}
	if h.Relative {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		if dir, err = filepath.Rel(wd, dir); err != nil {
			return "", err
		}
	}
	if h.Dots {
		dir += string(filepath.Separator) + "." + string(filepath.Separator) + "sub" + string(filepath.Separator) + ".."
	}
	if h.Trailing {
		dir += string(filepath.Separator)
	}
	return dir, nil
}

func view(g *ownership.Graph, err error, dirs ...string) analysis {
	if err != nil {
		msg := err.Error()
		for _, d := range dirs {
			msg = strings.ReplaceAll(msg, d, "$DIR")
		}
		return analysis{Error: msg}
	}
	var v analysis
	declared := g.Declarations()
	for _, test := range slices.Sorted(maps.Keys(declared)) {
		v.Declared = append(v.Declared, test+" = "+strings.Join(declared[test], ","))
	}
	for _, p := range g.Problems() {
		v.Problems = append(v.Problems, p.Error())
	}
	for i := range 5 {
		entry := fmt.Sprintf("a.go#F%d", i)
		if g.Validate([]string{entry}) != nil {
			v.Refused = append(v.Refused, entry)
		}
		for j := range 5 {
			if g.Owns([]string{entry}, "a.go", fmt.Sprintf("F%d", j)) {
				v.Owned = append(v.Owned, fmt.Sprintf("%s > F%d", entry, j))
			}
		}
	}
	return v
}

// spellWith returns a driver that analyzes through analyze, so a
// calibration can substitute one that skips the spelling's resolution.
func spellWith(analyze func(string) (*ownership.Graph, error)) func(spelled, *goracle.Recorder[analysis]) error {
	return func(h spelled, r *goracle.Recorder[analysis]) error {
		tmp, err := os.MkdirTemp("", "declarations-oracle-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		root, err := filepath.EvalSymlinks(tmp)
		if err != nil {
			return err
		}
		real := filepath.Join(root, "real")
		if err := os.MkdirAll(filepath.Join(real, "sub"), 0o700); err != nil {
			return err
		}
		for name, text := range files(h) {
			if err := os.WriteFile(filepath.Join(real, name), []byte(text), 0o600); err != nil {
				return err
			}
		}
		dir, err := spell(h, tmp, real)
		if err != nil {
			return err
		}
		g, err := declarations.Analyze(real)
		r.Observe("real", view(g, err, real))
		g, err = analyze(dir)
		r.Observe("spelled", view(g, err, real, dir, tmp))
		return nil
	}
}

func reachedSpelled(h spelled, _, _ goracle.Trace[analysis]) []string {
	var out []string
	for _, s := range []struct {
		ok   bool
		name string
	}{{h.Relative, "relative"}, {h.Symlink, "symlink"}, {h.Dots, "dot segments"}, {h.Trailing, "trailing separator"}} {
		if s.ok {
			out = append(out, s.name)
		}
	}
	return out
}

var spelling = goracle.Property[spelled, analysis]{
	ID: "declarations-spelling",
	Law: goracle.Law{Name: "spelling independence",
		Statement: "For every package of the grammar and every spelling of its directory, relative, through a symlink, with dot segments or a trailing separator, Analyze gives the same declarations, problems, owners and refusals as for the real directory.",
		Authority: "declarations.go, Analyze. docs/port.md, Declarations, call trees and test discovery. Upstream oracle-gaps path-spelling.",
		Limits:    "One package with a call chain of up to four functions and up to three declaring tests. Windows volume and UNC spellings are not drawn."},
	Owns: []string{"declarations.go#Analyze"},
	Cases: []goracle.Case[spelled]{{Name: "contract example", History: spelled{Funcs: 3, Owns: []int{0, 3}, Relative: true, Symlink: true, Dots: true}},
		{Name: "absolute symlink", History: spelled{Funcs: 2, Owns: []int{1}, Symlink: true}}},
	Generate: genSpelled,
	Runs:     12,
	Seeds:    []uint64{20261213},
	Bases:    1,
	States:   []string{"relative", "symlink", "dot segments", "trailing separator"},
	Constructed: []goracle.Construction[spelled]{
		{Name: "every spelling", Enters: []string{"relative", "symlink", "dot segments", "trailing separator"}, Build: func(h spelled) spelled {
			h.Relative, h.Symlink, h.Dots, h.Trailing = true, true, true, true
			return h
		}},
	},
	Reached: reachedSpelled,
	Driver:  spellWith(declarations.Analyze),
	Relation: func(_ spelled, real, spelled goracle.Observation[analysis]) *goracle.Violation {
		return goracle.Differs(spelled.Checkpoint, "", spelled.Value, real.Value)
	},
	Calibrations: []goracle.Calibration[spelled, analysis]{
		{Name: "symlink loses a declaration", Case: "contract example", Law: "spelling independence", Corrupt: func(t goracle.Trace[analysis]) goracle.Trace[analysis] {
			t[1].Value.Declared = t[1].Value.Declared[1:]
			return t
		}},
		{Name: "spelling passed through", Case: "contract example", Law: "spelling independence", Driver: spellWith(ownership.Analyze)},
	},
}

func TestSpellingOracle(t *testing.T) { spelling.Run(t) }

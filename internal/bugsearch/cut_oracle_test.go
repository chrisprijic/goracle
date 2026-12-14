// This oracle owns the cut of what the judge is shown: the first 1,500 code
// points of a repro and the first 400 of its finding row, as judgeEntry
// reads them from disk. It owns judge.go#judgeEntry and text.go#codePointSlice.
//
//	judgeEntry({Repro: f}, lines).Repro   // → the first 1,500 code points of f
//	judgeEntry({Repro: f}, lines).Finding // → the first 400 code points of f's row in out/<family>.md
//	codePointSlice("aé😀b", 3)            // → "aé😀": whole code points, never bytes
//
// Where does a careless cut go wrong? Go strings are bytes. A cut at byte
// 1,500 splits a two, three or four byte code point and leaves a broken
// rune; a cut that counts bytes takes too few code points when the text is
// not ASCII. Both differ only at the cut, where the judge's view of a request
// (and so its verdict cache key) changes.
//
// The law (cut): for every repro text and finding row, the judge is shown
// the first 1,500 code points of the repro and the first 400 of the row,
// whole code points, whatever their width in bytes. An invalid byte reads as
// one U+FFFD code point first.
//
// The model takes the text as code points ([]rune) and keeps the first n. The
// driver writes a repro file under <run>/<repo>/repros/<family>/ and its row
// in <run>/<repo>/out/<family>.md, calls judgeEntry, and records Repro and
// Finding. Histories put a wide code point at the cut, and lengths just under,
// at and past it.
//
// Limits: texts of up to five code point kinds around the two cuts; the
// candidates' lines are the judge oracle's.
package bugsearch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

// cutRunes are the widths the cut must not care about: 1, 2, 3 and 4 bytes,
// U+FFFF (the last of three), and an invalid byte that reads as U+FFFD.
var cutRunes = []struct{ raw, seen string }{
	{"a", "a"}, {"é", "é"}, {"€", "€"}, {"😀", "😀"}, {"\uffff", "\uffff"}, {"\xff", "\ufffd"}, {"\xef\xbb", "\ufffd"},
}

// cutText is a repro and a finding: a filler code point repeated, an edge one
// at the cut's last place, and a tail. Delta moves the length around the cut.
type cutText struct {
	Fill, Edge, Tail int
	Delta            int
}

type cutHistory struct {
	Repro, Finding cutText
}

type cutShown struct{ Repro, Finding string }

func (c cutText) build(n int) (raw, seen string) {
	var r, s strings.Builder
	total := max(1, n+c.Delta)
	for i := range total {
		k := c.Fill
		if i == n-1 {
			k = c.Edge
		} else if i >= n {
			k = c.Tail
		}
		r.WriteString(cutRunes[k].raw)
		s.WriteString(cutRunes[k].seen)
	}
	return r.String(), s.String()
}

const cutRowName = "abc123def456"

// firstRunes is the law's view: the text as code points, the first n kept.
func firstRunes(s string, n int) string {
	rs := []rune(s)
	return string(rs[:min(n, len(rs))])
}

func cutModel(h cutHistory) goracle.Trace[cutShown] {
	_, repro := h.Repro.build(1500)
	_, finding := h.Finding.build(400)
	row := "| " + cutRowName + " | " + finding + " |"
	return goracle.Trace[cutShown]{{Checkpoint: "shown", Value: cutShown{Repro: firstRunes(repro, 1500), Finding: firstRunes(row, 400)}}}
}

func cutDriver(h cutHistory, r *goracle.Recorder[cutShown]) error {
	run, err := os.MkdirTemp("", "cut-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(run)
	repro, _ := h.Repro.build(1500)
	finding, _ := h.Finding.build(400)
	file := filepath.Join(run, "lib", "repros", "B1", cutRowName+".txt")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(run, "lib", "out"), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(file, []byte(repro), 0o644); err != nil {
		return err
	}
	row := "00:00:00 noise\n| " + cutRowName + " | " + finding + " |\n"
	if err := os.WriteFile(filepath.Join(run, "lib", "out", "B1.md"), []byte(row), 0o644); err != nil {
		return err
	}
	if h.Edge() > 2 {
		r.Reach("wide code point at the cut")
	}
	if h.Repro.Delta < 0 {
		r.Reach("shorter than the cut")
	}
	e, err := judgeEntry(PendingItem{Repro: file, Candidates: []BugID{"B1"}}, map[BugID]string{"B1": "B1 | x"})
	if err != nil {
		r.Observe("error", cutShown{Repro: err.Error()})
		return nil
	}
	r.Observe("shown", cutShown{Repro: e.Repro, Finding: e.Finding})
	return nil
}

// Edge is the widest code point at either cut, in bytes (5 is the invalid byte).
func (h cutHistory) Edge() int { return max(h.Repro.Edge, h.Finding.Edge) }

var cutProperty = goracle.Property[cutHistory, cutShown]{
	ID: "bug-search.judge.cut",
	Law: goracle.Law{
		Name:      "cut",
		Statement: "For every text, the judge is shown its first 1,500 code points of a repro and 400 of a finding row: whole code points, whatever their width in bytes.",
		Authority: "docs/bug-search.md (the judge sees the first 1,500 code points of each repro and the first 400 of each finding line); upstream bug-search.judge.cut.",
		Limits:    "Texts of one filler code point, one edge code point at the cut and one tail kind, lengths within two of the cut.",
	},
	Owns: []string{"judge.go#judgeEntry", "text.go#codePointSlice"},
	Cases: []goracle.Case[cutHistory]{
		{Name: "truncated prefixes before the cut", History: cutHistory{Repro: cutText{Fill: 6, Delta: -1}, Finding: cutText{Fill: 6, Delta: -1}}},
		{Name: "emoji ends the cut", History: cutHistory{Repro: cutText{Fill: 0, Edge: 3, Tail: 0, Delta: 2}, Finding: cutText{Fill: 0, Edge: 3, Tail: 3, Delta: 2}}, Enters: []string{"wide code point at the cut"}},
		{Name: "uFFFF ends the cut", History: cutHistory{Repro: cutText{Fill: 0, Edge: 4, Tail: 1, Delta: 2}, Finding: cutText{Fill: 2, Edge: 4, Delta: 1}}, Enters: []string{"wide code point at the cut"}},
		{Name: "shorter than the cut", History: cutHistory{Repro: cutText{Fill: 1, Edge: 1, Delta: -1}, Finding: cutText{Fill: 0, Delta: -3}}, Enters: []string{"shorter than the cut"}},
		{Name: "invalid byte at the cut", History: cutHistory{Repro: cutText{Fill: 2, Edge: 5, Tail: 5, Delta: 2}, Finding: cutText{Fill: 3, Edge: 5, Delta: 2}}, Enters: []string{"wide code point at the cut"}},
	},
	Generate: func(t *goracle.Tape) cutHistory {
		text := func() cutText {
			return cutText{Fill: t.Intn(len(cutRunes)), Edge: t.Intn(len(cutRunes)), Tail: t.Intn(len(cutRunes)), Delta: t.Intn(5) - 2}
		}
		return cutHistory{Repro: text(), Finding: text()}
	},
	Runs:   30,
	Seeds:  []uint64{20261124},
	States: []string{"wide code point at the cut", "shorter than the cut"},
	Constructed: []goracle.Construction[cutHistory]{
		{Name: "astral edge", Enters: []string{"wide code point at the cut"}, Build: func(h cutHistory) cutHistory {
			h.Repro.Edge, h.Finding.Edge = 3, 3
			return h
		}},
		{Name: "short repro", Enters: []string{"shorter than the cut"}, Build: func(h cutHistory) cutHistory {
			h.Repro.Delta = -1 - h.Repro.Fill%2
			return h
		}},
	},
	Model:  cutModel,
	Driver: cutDriver,
	Calibrations: []goracle.Calibration[cutHistory, cutShown]{
		// A byte cut splits the emoji: the shown text ends with a broken rune.
		{Name: "byte cut", Case: "emoji ends the cut", Law: "cut", Corrupt: func(tr goracle.Trace[cutShown]) goracle.Trace[cutShown] {
			tr[0].Value.Repro = tr[0].Value.Repro[:1500]
			return tr
		}},
		// One code point too many past U+FFFF.
		{Name: "one past the cut", Case: "uFFFF ends the cut", Law: "cut", Corrupt: func(tr goracle.Trace[cutShown]) goracle.Trace[cutShown] {
			tr[0].Value.Finding += "é"
			return tr
		}},
	},
}

func TestJudgeCut(t *testing.T) { cutProperty.Run(t) }

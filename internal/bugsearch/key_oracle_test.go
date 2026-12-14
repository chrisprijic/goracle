// This oracle owns how an answer key is read: which lines are bug lines,
// which only look like one, which bugs a line flags, which key is refused,
// and which fix commits each bug names. It owns key.go#ReadKey and
// key.go#keyClasses.
//
//	ReadKey(f) // → bugs A1, B2 in file order; "  C3 | x" is a lookalike, not a bug
//	ReadKey(f) // → error naming E5 when E5 has two lines
//	ReadKey(f).Bugs[0].Flags // → [weak] when a column is "weak (configuration only)"
//	keyClasses(repo, order, trees, bugs, lines) // → A1 has fix 7c1d2e3 with its parent
//	keyClasses(repo, order, trees, bugs, lines) // → F6 unusable: only a root commit
//
// Why does the first bug vanish from a key saved with a byte order mark? The
// BOM sits before the first id, so a reader that keeps it sees no id at the
// start of that line, and the benchmark is scored without its first bug with
// nothing to report the loss.
//
// The line is the unit: a bug line starts with its id (a capital and ASCII
// digits), optional whitespace and a bar; a lookalike is the same shape behind
// indentation, a bullet or bold. The words after the bar give the fixes and
// the flag columns.
//
// The laws. For every key file, each bug line is one bug in file order with
// its stripped text, also after a BOM, CRLF or lone CR endings and invalid
// bytes; a lookalike is listed apart (bug lines). For every bug, it is flagged
// weak or contaminated when a column holds that word, bare or with a reason in
// parentheses (flags). For every key with a repeated id, reading fails naming
// each repeated id (repeated id). For every bug, its fixes are its 7 to 40
// character lowercase hex words that start a commit of the clone, first
// appearance first, each paired with its parent's tree; a bug with none, or
// only root fixes, is unusable with its reason (fixes).
//
// The model reads the plan the file is written from: each line's kind, id,
// title and column tokens, whose hex words and flags are listed beside them.
// The driver writes the bytes, calls ReadKey, and for fixes passes the bugs to
// keyClasses with a parent map standing in for git. Checks are exact.
//
// Limits: flag columns use the case-insensitive spelling of upstream key.ts. The
// manifest's weak and contaminated lists are not merged into any key result
// in this port, so that half of upstream's flag law has no Go entry point. A
// word that prefixes two commits is not generated.
package bugsearch

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

var keyIDs = []string{"A1", "A2", "B2", "C3", "D4", "E5", "F6", "G7"}

// keyTokens are title and column words with the hex words the law reads in them.
var keyTokens = []struct {
	raw  string
	hex  []string
	seen string
}{
	{"first", nil, "first"}, {"defaced", []string{"defaced"}, "defaced"}, {"abc1234", []string{"abc1234"}, "abc1234"},
	{"abc123", nil, "abc123"}, {"ABCDEF1", nil, "ABCDEF1"}, {"deadbeefx", nil, "deadbeefx"}, {"abc_1234567", nil, "abc_1234567"},
	{"(cafe123),", []string{"cafe123"}, "(cafe123),"}, {"feed1234.beef567", []string{"feed1234", "beef567"}, "feed1234.beef567"},
	{strings.Repeat("ab", 20), []string{strings.Repeat("ab", 20)}, strings.Repeat("ab", 20)}, {strings.Repeat("a", 41), nil, strings.Repeat("a", 41)},
	{"١٢٣abcdef0", nil, "١٢٣abcdef0"}, {"caf\xffe1234", nil, "caf\ufffde1234"}, {"\xef\xbbA", nil, "\ufffdA"},
}

// keyFlagCols are flag columns and the flags each carries.
var keyFlagCols = []struct {
	raw   string
	flags []KeyFlag
}{
	{"", nil}, {"weak", []KeyFlag{Weak}}, {"contaminated", []KeyFlag{Contaminated}}, {"weak (configuration only)", []KeyFlag{Weak}},
	{"  contaminated (seen in training)  ", []KeyFlag{Contaminated}}, {"weak (a (nested) reason)", nil}, {"weakly", nil}, {"notes", nil}, {"Weak", []KeyFlag{Weak}}, {"CONTAMINATED", []KeyFlag{Contaminated}},
}

var keyLookShapes = []string{"  %s | x", "\t%s | x", "- %s | x", "* %s | x", "**%s** | x", "+ %s| x"}
var keyOthers = []string{"# Answer key", "", "Some prose | with a bar", "AB1 | two capitals", "a1 | lowercase", "A١ | arabic digit", "A | no digits", "bad \xff byte"}
var keyGaps = []string{"", " ", "\t", " \t "}

type keyLine struct {
	Kind        int // 0 bug, 1 lookalike, 2 other
	ID, Shape   int
	Gap         int
	Title, Word int
	Flags       []int
}

type keyPlan struct {
	Lines  []keyLine
	BOM    bool
	EOL    int // \n, \r\n, \r
	Unique bool
}

// render is a line as written; seen is it as the reader decodes it.
func (l keyLine) render() (raw, seen string) {
	switch l.Kind {
	case 1:
		s := fmt.Sprintf(keyLookShapes[l.Shape], keyIDs[l.ID])
		return s, strings.TrimLeft(s, " \t")
	case 2:
		o := keyOthers[l.Shape]
		return o, strings.ToValidUTF8(o, "\ufffd")
	}
	raw = keyIDs[l.ID] + keyGaps[l.Gap] + "| " + keyTokens[l.Title].raw + " " + keyTokens[l.Word].raw
	seen = keyIDs[l.ID] + keyGaps[l.Gap] + "| " + keyTokens[l.Title].seen + " " + keyTokens[l.Word].seen
	for _, f := range l.Flags {
		raw += " |" + keyFlagCols[f].raw
		seen += " |" + keyFlagCols[f].raw
	}
	return raw, strings.TrimRight(seen, " ")
}

func (p keyPlan) text() string {
	var lines []string
	for _, l := range p.Lines {
		raw, _ := l.render()
		lines = append(lines, raw)
	}
	text := strings.Join(lines, []string{"\n", "\r\n", "\r"}[p.EOL]) + "\n"
	if p.BOM {
		text = "\ufeff" + text
	}
	return text
}

func genKeyPlan(t *goracle.Tape, unique bool) keyPlan {
	p := keyPlan{BOM: t.Bool(), EOL: t.Intn(3), Unique: unique}
	used := map[int]bool{}
	for range t.Intn(7) {
		l := keyLine{Kind: t.Intn(3), ID: t.Intn(len(keyIDs)), Gap: t.Intn(len(keyGaps)), Title: t.Intn(len(keyTokens)), Word: t.Intn(len(keyTokens))}
		switch l.Kind {
		case 1:
			l.Shape = t.Intn(len(keyLookShapes))
		case 2:
			l.Shape = t.Intn(len(keyOthers))
		}
		for range t.Intn(3) {
			l.Flags = append(l.Flags, t.Intn(len(keyFlagCols)))
		}
		if l.Kind == 0 && unique {
			// At most six lines over eight ids: a free id always exists.
			for used[l.ID] {
				l.ID = (l.ID + 1) % len(keyIDs)
			}
			used[l.ID] = true
		}
		p.Lines = append(p.Lines, l)
	}
	return p
}

// readPlan writes the key's bytes and reads them with ReadKey.
func readPlan(p keyPlan) (Key, error) {
	dir, err := os.MkdirTemp("", "key-")
	if err != nil {
		return Key{}, err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "ANSWER-KEY.md")
	if err := os.WriteFile(file, []byte(p.text()), 0o644); err != nil {
		return Key{}, err
	}
	return ReadKey(file)
}

type keyRead struct {
	IDs, Lines, Lookalikes []string
	Flags                  [][]KeyFlag
	Error                  string
}

func keyReach(p keyPlan, r interface{ Reach(string) }) {
	if p.BOM && len(p.Lines) > 0 && p.Lines[0].Kind == 0 {
		r.Reach("BOM before a bug line")
	}
	if slices.ContainsFunc(p.Lines, func(l keyLine) bool { return l.Kind == 1 }) {
		r.Reach("lookalike")
	}
	if p.EOL > 0 {
		r.Reach("CR endings")
	}
}

func bugLinesModel(p keyPlan) goracle.Trace[keyRead] {
	want := keyRead{IDs: []string{}, Lines: []string{}, Lookalikes: []string{}}
	for _, l := range p.Lines {
		_, seen := l.render()
		switch l.Kind {
		case 0:
			want.IDs = append(want.IDs, keyIDs[l.ID])
			want.Lines = append(want.Lines, seen)
		case 1:
			want.Lookalikes = append(want.Lookalikes, seen)
		}
	}
	return goracle.Trace[keyRead]{{Checkpoint: "read", Value: want}}
}

func bugLinesDriver(p keyPlan, r *goracle.Recorder[keyRead]) error {
	keyReach(p, r)
	k, err := readPlan(p)
	got := keyRead{IDs: []string{}, Lines: []string{}, Lookalikes: append([]string{}, k.Lookalikes...)}
	for _, b := range k.Bugs {
		got.IDs = append(got.IDs, string(b.ID))
		got.Lines = append(got.Lines, b.Line)
	}
	if err != nil {
		got.Error = err.Error()
	}
	r.Observe("read", got)
	return nil
}

func corruptRead(f func(*keyRead)) func(goracle.Trace[keyRead]) goracle.Trace[keyRead] {
	return func(tr goracle.Trace[keyRead]) goracle.Trace[keyRead] {
		f(&tr[0].Value)
		return tr
	}
}

var bomKey = keyPlan{BOM: true, EOL: 1, Unique: true, Lines: []keyLine{
	{Kind: 0, ID: 0, Title: 0, Word: 2}, {Kind: 1, ID: 3, Shape: 0}, {Kind: 2, Shape: 5}, {Kind: 0, ID: 2, Gap: 2, Title: 1, Word: 12},
}}

var keyBugLines = goracle.Property[keyPlan, keyRead]{
	ID: "bug-search.key.bug-lines",
	Law: goracle.Law{Name: "bug lines",
		Statement: "For every key file, each line that starts with a bug id (one capital letter and ASCII digits) followed by | is one bug, in file order, also when the file starts with a BOM; a line that looks like a bug line but is indented or bulleted is a lookalike, not a bug; a line whose id has other digits is neither.",
		Authority: "docs/bug-search.md, Answer keys (one line per bug, <ID> | ...; read as UTF-8 with the BOM removed, invalid bytes U+FFFD, CRLF and CR as LF); upstream bug-search.key.bug-lines.",
		Limits:    "Up to six lines over eight ids; whitespace before the bar is spaces and tabs."},
	Owns: []string{"key.go#ReadKey"},
	Cases: []goracle.Case[keyPlan]{
		{Name: "truncated prefix in title", History: keyPlan{Unique: true, Lines: []keyLine{{ID: 0, Title: 13}}}},
		{Name: "bom key", History: bomKey, Enters: []string{"BOM before a bug line", "lookalike", "CR endings"}}},
	Generate: func(t *goracle.Tape) keyPlan { return genKeyPlan(t, true) },
	Runs:     100, Seeds: []uint64{20261124},
	States: []string{"BOM before a bug line", "lookalike", "CR endings"},
	Constructed: []goracle.Construction[keyPlan]{
		{Name: "bom first", Enters: []string{"BOM before a bug line"}, Build: func(p keyPlan) keyPlan {
			p.BOM = true
			p.Lines = append([]keyLine{{Kind: 0, ID: 7, Title: 2}}, slices.DeleteFunc(slices.Clone(p.Lines), func(l keyLine) bool { return l.Kind == 0 && l.ID == 7 })...)
			return p
		}},
		{Name: "add lookalike", Enters: []string{"lookalike"}, Build: func(p keyPlan) keyPlan {
			p.Lines = append(p.Lines, keyLine{Kind: 1, ID: 1, Shape: len(p.Lines) % len(keyLookShapes)})
			return p
		}},
		{Name: "crlf", Enters: []string{"CR endings"}, Build: func(p keyPlan) keyPlan { p.EOL = 1 + p.EOL%2; return p }},
	},
	Model: bugLinesModel, Driver: bugLinesDriver,
	Calibrations: []goracle.Calibration[keyPlan, keyRead]{
		{Name: "BOM hides the first bug", Case: "bom key", Law: "bug lines", Corrupt: corruptRead(func(v *keyRead) { v.IDs, v.Lines = v.IDs[1:], v.Lines[1:] })},
		{Name: "lookalike read as a bug", Case: "bom key", Law: "bug lines", Corrupt: corruptRead(func(v *keyRead) { v.IDs = append(v.IDs, "C3"); v.Lookalikes = nil })},
	},
}

func flagsModel(p keyPlan) goracle.Trace[keyRead] {
	want := keyRead{Flags: [][]KeyFlag{}}
	for _, l := range p.Lines {
		if l.Kind != 0 {
			continue
		}
		var flags []KeyFlag
		for _, c := range l.Flags {
			for _, f := range keyFlagCols[c].flags {
				if !slices.Contains(flags, f) {
					flags = append(flags, f)
				}
			}
		}
		want.Flags = append(want.Flags, flags)
	}
	return goracle.Trace[keyRead]{{Checkpoint: "flags", Value: want}}
}

func flagsDriver(p keyPlan, r *goracle.Recorder[keyRead]) error {
	if slices.ContainsFunc(p.Lines, func(l keyLine) bool {
		return slices.ContainsFunc(l.Flags, func(c int) bool { return c == 3 || c == 4 })
	}) {
		r.Reach("a reason in parentheses")
	}
	k, err := readPlan(p)
	got := keyRead{Flags: [][]KeyFlag{}}
	for _, b := range k.Bugs {
		got.Flags = append(got.Flags, b.Flags)
	}
	if err != nil {
		got.Error = err.Error()
	}
	r.Observe("flags", got)
	return nil
}

var keyFlags = goracle.Property[keyPlan, keyRead]{
	ID: "bug-search.key.flags",
	Law: goracle.Law{Name: "flags",
		Statement: "For every bug, it is flagged weak or contaminated when its line carries that word in a column, bare or followed by a reason in parentheses.",
		Authority: "docs/bug-search.md, Answer keys (a column weak or contaminated, with an optional (note), flags the bug); upstream bug-search.key.flags.",
		Limits:    "The manifest's weak and contaminated lists are not merged into key results by this port: that clause of upstream's law has no Go counterpart."},
	Owns: []string{"key.go#ReadKey"},
	Cases: []goracle.Case[keyPlan]{{Name: "reasons", Enters: []string{"a reason in parentheses"}, History: keyPlan{Unique: true, Lines: []keyLine{
		{Kind: 0, ID: 0, Flags: []int{3, 2, 1}}, {Kind: 0, ID: 1, Flags: []int{5, 6}}, {Kind: 0, ID: 2, Flags: []int{4}}, {Kind: 0, ID: 3, Flags: []int{8, 9}},
	}}}},
	Generate: func(t *goracle.Tape) keyPlan { return genKeyPlan(t, true) },
	Runs:     100, Seeds: []uint64{20261124},
	States: []string{"a reason in parentheses"},
	Constructed: []goracle.Construction[keyPlan]{{Name: "reasoned flag", Enters: []string{"a reason in parentheses"}, Build: func(p keyPlan) keyPlan {
		p.Lines = append(slices.DeleteFunc(slices.Clone(p.Lines), func(l keyLine) bool { return l.ID == 6 }), keyLine{Kind: 0, ID: 6, Flags: []int{3}})
		return p
	}}},
	Model: flagsModel, Driver: flagsDriver,
	Calibrations: []goracle.Calibration[keyPlan, keyRead]{
		{Name: "reason drops the flag", Case: "reasons", Law: "flags", Corrupt: corruptRead(func(v *keyRead) { v.Flags[0] = []KeyFlag{Contaminated, Weak} })},
		{Name: "nested parentheses flag", Case: "reasons", Law: "flags", Corrupt: corruptRead(func(v *keyRead) { v.Flags[1] = []KeyFlag{Weak} })},
	},
}

type repeatSeen struct {
	Failed bool
	Named  []string
}

// repeatedModel: the ids with two bug lines fail the read, each named.
func repeatedModel(p keyPlan) goracle.Trace[repeatSeen] {
	count := map[string]int{}
	var order []string
	for _, l := range p.Lines {
		if l.Kind == 0 {
			if count[keyIDs[l.ID]] == 1 {
				order = append(order, keyIDs[l.ID])
			}
			count[keyIDs[l.ID]]++
		}
	}
	slices.Sort(order)
	return goracle.Trace[repeatSeen]{{Checkpoint: "read", Value: repeatSeen{Failed: len(order) > 0, Named: order}}}
}

// repeatedDriver records whether the read failed and which ids its error
// names, in id order (the temp path holds no capital letters).
func repeatedDriver(p keyPlan, r *goracle.Recorder[repeatSeen]) error {
	n := map[int]int{}
	for _, l := range p.Lines {
		if l.Kind == 0 {
			n[l.ID]++
		}
	}
	reps := 0
	for _, c := range n {
		if c > 1 {
			reps++
		}
	}
	if reps > 0 {
		r.Reach("a repeated id")
	}
	if reps > 1 {
		r.Reach("two repeated ids")
	}
	_, err := readPlan(p)
	got := repeatSeen{Failed: err != nil}
	if err != nil {
		for _, id := range keyIDs {
			if strings.Contains(err.Error(), id) {
				got.Named = append(got.Named, id)
			}
		}
	}
	r.Observe("read", got)
	return nil
}

var twoRepeats = keyPlan{Lines: []keyLine{{Kind: 0, ID: 5}, {Kind: 0, ID: 1}, {Kind: 1, ID: 5}, {Kind: 0, ID: 5}, {Kind: 0, ID: 1}, {Kind: 0, ID: 5}}}

var keyRepeated = goracle.Property[keyPlan, repeatSeen]{
	ID: "bug-search.key.repeated-id",
	Law: goracle.Law{Name: "repeated id",
		Statement: "For every key with a repeated bug id, reading it fails and names each repeated id; a key without one reads.",
		Authority: "key.go ParseKey doc (a repeated id is an error); upstream bug-search.key.repeated-id.",
		Limits:    "A lookalike with a bug's id is not a repeat. The message's wording beyond the ids is not judged."},
	Owns:     []string{"key.go#ReadKey"},
	Cases:    []goracle.Case[keyPlan]{{Name: "two repeats", History: twoRepeats, Enters: []string{"a repeated id", "two repeated ids"}}},
	Generate: func(t *goracle.Tape) keyPlan { return genKeyPlan(t, false) },
	Runs:     100, Seeds: []uint64{20261124},
	States: []string{"a repeated id", "two repeated ids"},
	Constructed: []goracle.Construction[keyPlan]{
		{Name: "repeat one", Enters: []string{"a repeated id"}, Build: func(p keyPlan) keyPlan {
			p.Lines = append(p.Lines, keyLine{Kind: 0, ID: 4}, keyLine{Kind: 0, ID: 4})
			return p
		}},
		{Name: "repeat two", Enters: []string{"a repeated id", "two repeated ids"}, Build: func(p keyPlan) keyPlan {
			p.Lines = append(p.Lines, keyLine{Kind: 0, ID: 2}, keyLine{Kind: 0, ID: 3}, keyLine{Kind: 0, ID: 2}, keyLine{Kind: 0, ID: 3})
			return p
		}},
	},
	Model: repeatedModel, Driver: repeatedDriver,
	Calibrations: []goracle.Calibration[keyPlan, repeatSeen]{
		{Name: "names only the first repeat", Case: "two repeats", Law: "repeated id", Corrupt: func(tr goracle.Trace[repeatSeen]) goracle.Trace[repeatSeen] {
			tr[0].Value.Named = tr[0].Value.Named[:1]
			return tr
		}},
	},
}

func TestKeyBugLines(t *testing.T)   { keyBugLines.Run(t) }
func TestKeyFlags(t *testing.T)      { keyFlags.Run(t) }
func TestKeyRepeatedID(t *testing.T) { keyRepeated.Run(t) }

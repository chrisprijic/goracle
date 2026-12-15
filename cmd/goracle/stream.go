package main

import (
	"cmp"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/internal/protocol"
)

// The lines a check prints, in upstream's forms (stream.mjs, and
// renderStdout in report.mjs). Every line starts "goracle gaps: " and its
// kind, so one grep finds them on stdout and stderr alike. The stream goes
// to stderr as the check runs, and the summary of a completed check goes
// to stdout.

// streamLine is a line of the stream: its kind after the prefix, then its
// text on one line.
func streamLine(kind, text string) string {
	return "goracle gaps: " + kind + " " + oneLine(text)
}

var space = regexp.MustCompile(`\s+`)

// short is text on one short line: its whitespace collapsed, and past 60
// characters cut to 57 and "...". results.json keeps the full text.
func short(text string) string {
	r := []rune(space.ReplaceAllString(text, " "))
	if len(r) > 60 {
		return string(r[:57]) + "..."
	}
	return string(r)
}

// change is what a mutant changes: its code, or the authored edit.
func change(m result) string {
	if m.authored() {
		return codeSpan(short(m.Intent)) + " (authored by " + m.Author + ")"
	}
	return codeSpan(short(m.Original)) + " → " + codeSpan(short(m.Replacement))
}

// gapLine is one gap: its kind, line, id and change, and the cut that ended
// a timeout.
func gapLine(m result) string {
	line := "?"
	if m.Line > 0 {
		line = strconv.Itoa(m.Line)
	}
	cut := ""
	if m.Outcome == "timeout" {
		cut = " (cause: " + m.Detail + ")"
	}
	return streamLine("gap", fmt.Sprintf("%s L%s %s %s%s", m.category(), line, m.ID, change(m), cut))
}

// failing reports whether a baseline exclusion is a failure, which blocks
// the test's mutants and makes the report provisional. A nondeterministic
// test is left out and blocks nothing.
func failing(reason string) bool { return reason != "" && reason != "nondeterministic" }

var plainWord = regexp.MustCompile(`^[\w./-]+$`)

// shellWord is a word that a POSIX shell reads back as it is.
func shellWord(word string) string {
	if plainWord.MatchString(word) {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

// baselineLines are the baseline's lines, which lead the stream and the
// summary alike: each oracle test file's result, and for a failing file its
// first failing test, with the law and counterexample of a law violation
// and the line that reruns it, then the verdict, and one blocked line for
// each failing law (stream.mjs baselineLines, verdictLine and blockedLines).
func baselineLines(rep report) []string {
	files := map[string][]evidence.Record{}
	for _, rec := range rep.Baseline {
		file := cmp.Or(rec.File, rec.Test)
		files[file] = append(files[file], rec)
	}
	var lines, blocked []string
	failed := 0
	for _, name := range names(files) {
		var failures []evidence.Record
		for _, rec := range files[name] {
			if failing(rep.Excluded[rec.Test]) {
				failures = append(failures, rec)
				blocked = append(blocked, streamLine("blocked", codeSpan(rec.Test)+" fails with no mutant active, so it judges nothing: a mutant that no passing owner test reached waits for it. Make it pass, then check again."))
			}
		}
		tests := counted(len(files[name]), "test")
		if len(failures) == 0 {
			lines = append(lines, streamLine("baseline", "pass "+name+": "+tests))
			continue
		}
		failed++
		first := failures[0]
		reason := rep.Excluded[first.Test]
		if first.Law == "" {
			detail, _, _ := strings.Cut(first.Detail, "\n")
			reason = cmp.Or(detail, reason)
		}
		lines = append(lines, streamLine("baseline", fmt.Sprintf("fail %s: %d of %s failed", name, len(failures), tests)),
			"  failing: "+codeSpan(first.Test)+": "+codeSpan(oneLine(reason)))
		if first.Law != "" {
			lines = append(lines, "  law: "+codeSpan(first.Law)+" at "+codeSpan(first.Checkpoint)+": "+codeSpan(oneLine(first.Difference)))
		}
		if first.History != "" {
			lines = append(lines, "  counterexample: "+codeSpan(oneLine(first.History)))
		}
		// A campaign's failure replays its history under the check's
		// prefix. Any other failure reruns its test at the check's seed. A
		// rerun announces no prefix, so a zero Config reads the seed under
		// GORACLE and a Config with the check's prefix under that.
		if first.File != "" {
			p, test := rep.Options.EnvPrefix, first.Test
			env := fmt.Sprintf("%s_SEED=%d", protocol.DefaultPrefix, rep.Options.Seed)
			if r := first.Replay; r != nil {
				test, env = r.Test, fmt.Sprintf("%s_SEED=%d %s_PATH=%s %s_PROPERTY=%s %s_UNIT=%s", p, r.Seed, p, r.Path, p, shellWord(first.Property), p, shellWord(r.Unit))
			} else if p != protocol.DefaultPrefix {
				env = fmt.Sprintf("%s_SEED=%d %s", p, rep.Options.Seed, env)
			}
			lines = append(lines, fmt.Sprintf("  replay: %s goracle replay -run %s %s", env, shellWord(evidence.Pattern(test)), shellWord(first.File)))
		}
	}
	for _, name := range rep.Omitted {
		failed++
		lines = append(lines, streamLine("baseline", "fail "+name+": did not load: "+codeSpan(oneLine(rep.loadError))))
	}
	all := counted(len(files)+len(rep.Omitted), "oracle file")
	if failed == 0 {
		lines = append(lines, streamLine("baseline", "all "+all+" pass"))
	} else {
		lines = append(lines, streamLine("baseline", fmt.Sprintf("%d of %s failed (provisional)", failed, all)))
	}
	return append(lines, blocked...)
}

// groupOf is the heading a gap is listed under: its function and source.
func groupOf(m result) string {
	if m.authored() {
		return "authored mutants (" + m.File + ")"
	}
	return "fn " + m.Function + " (" + m.File + ")"
}

// summaryLines are what a completed check prints on stdout: the baseline,
// the totals, a legend line for each gap kind, each function's gaps under
// its owners, the notes, and the done line (report.mjs lines 436 to 518).
func summaryLines(rep report) []string {
	lines := baselineLines(rep)
	killed, gaps, unowned := rep.tally()
	status := ""
	if rep.Provisional {
		status = " (provisional)"
		blocked := 0
		for _, m := range rep.Results {
			if m.Outcome == "blocked" {
				blocked++
			}
		}
		verb := "are"
		if blocked == 1 {
			verb = "is"
		}
		lines = append(lines, streamLine("note", fmt.Sprintf("provisional: %s %s blocked by failing laws; the rest are judged.", counted(blocked, "mutant"), verb)))
	}
	lines = append(lines, streamLine("summary", fmt.Sprintf("%s: %d mutants, %d killed, %d gaps, %d unowned (warnings). %s.", rep.Run.ID, len(rep.Results), killed, gaps, unowned, rep.Run.Inputs)))
	var kinds, order, lonely []string
	groups, unownedIn := map[string][]result{}, map[string]int{}
	for _, m := range rep.Results {
		group := groupOf(m)
		switch {
		case m.Outcome == "unowned":
			if unownedIn[group] == 0 {
				lonely = append(lonely, group)
			}
			unownedIn[group]++
		case m.gap():
			if !slices.Contains(kinds, m.category()) {
				kinds = append(kinds, m.category())
			}
			if groups[group] == nil {
				order = append(order, group)
			}
			groups[group] = append(groups[group], m)
		}
	}
	for _, kind := range kinds {
		lines = append(lines, streamLine("legend", kind+": "+explanations[kind]))
	}
	for _, group := range order {
		var owners []string
		for _, m := range groups[group] {
			owners = append(owners, m.Owners...)
		}
		slices.Sort(owners)
		heading := group
		if owners = slices.Compact(owners); len(owners) > 0 {
			heading += " (owners: " + strings.Join(owners, ", ") + ")"
		}
		lines = append(lines, streamLine("function", heading))
		for _, m := range groups[group] {
			lines = append(lines, gapLine(m))
		}
	}
	for _, group := range lonely {
		lines = append(lines, streamLine("note", fmt.Sprintf("unowned %s: %s", group, counted(unownedIn[group], "mutant"))))
	}
	if len(rep.Omitted) > 0 {
		lines = append(lines, streamLine("note", "left out, failing with no mutant active: "+strings.Join(rep.Omitted, ", ")))
	}
	return append(lines,
		streamLine("note", "results "+filepath.Join(rep.Options.Out, "results.json")),
		streamLine("done", fmt.Sprintf("completed, %s%s, report %s", counted(gaps, "gap"), status, filepath.Join(rep.Options.Out, "summary.md"))))
}

package bugsearch

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// A bug line starts with its id and a bar. A line that looks like one but is
// indented or bulleted is a lookalike: reported, not read. A bug's fixes are
// the 7-to-40 character lowercase hex words after the first bar that start a
// commit of the clone. A line may flag its bug weak or contaminated.

// KeyFlag marks a bug to report apart.
type KeyFlag string

const (
	Weak         KeyFlag = "weak"
	Contaminated KeyFlag = "contaminated"
)

// Bug is one answer-key line.
type Bug struct {
	ID BugID
	// Line is the stripped line, as the judge sees it.
	Line string
	// HexWords are the hex words after the bar, before the commit filter.
	HexWords []string
	Flags    []KeyFlag
}

// Key is a parsed ANSWER-KEY.md.
type Key struct {
	Bugs       []Bug
	Lines      map[BugID]string
	Lookalikes []string
}

var (
	bugLine    = regexp.MustCompile(`^([A-Z][0-9]+)[` + pyWSClass + `]*\|`)
	lookalike  = regexp.MustCompile(`^[` + pyWSClass + `*+-]*([A-Z][0-9]+)\**[` + pyWSClass + `]*\|`)
	flagColumn = regexp.MustCompile(`^(weak|contaminated)( \([^()]*\))?$`)
	hexWord    = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
)

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_' }

// hexWords are the maximal word runs of the text made only of 7 to 40 lowercase hex digits.
func hexWords(text string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(text, func(r rune) bool { return !isWordRune(r) }) {
		if hexWord.MatchString(w) {
			out = append(out, w)
		}
	}
	return out
}

func flagsOf(rest string) []KeyFlag {
	var flags []KeyFlag
	for _, col := range strings.Split(rest, "|") {
		if m := flagColumn.FindStringSubmatch(strings.ToLower(pyStrip(col))); m != nil && !slices.Contains(flags, KeyFlag(m[1])) {
			flags = append(flags, KeyFlag(m[1]))
		}
	}
	return flags
}

// ParseKey reads key text without a byte order mark. A repeated id is an error.
func ParseKey(text string) (Key, error) {
	k := Key{Lines: map[BugID]string{}}
	seen := map[BugID]bool{}
	var repeated []string
	for _, raw := range strings.Split(text, "\n") {
		if m := bugLine.FindStringSubmatch(raw); m != nil {
			id := BugID(m[1])
			rest := raw[len(m[0]):]
			line := pyStrip(raw)
			if seen[id] && !slices.Contains(repeated, string(id)) {
				repeated = append(repeated, string(id))
			}
			seen[id] = true
			k.Lines[id] = line
			k.Bugs = append(k.Bugs, Bug{ID: id, Line: line, HexWords: hexWords(rest), Flags: flagsOf(rest)})
		} else if lookalike.MatchString(raw) {
			k.Lookalikes = append(k.Lookalikes, pyStrip(raw))
		}
	}
	if len(repeated) > 0 {
		return k, fmt.Errorf("key repeats bug ids: %s", strings.Join(repeated, ", "))
	}
	return k, nil
}

// ReadKey reads a key file: UTF-8 with a leading BOM removed and invalid
// bytes replaced, then universal newlines.
func ReadKey(path string) (Key, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		var k Key
		k, err = ParseKey(universalNewlines(decodeLossy(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))))
		if err == nil {
			return k, nil
		}
	}
	return Key{}, fmt.Errorf("%s: %w", path, err)
}

// fixShas are the full shas of a bug's fixes: each hex word that starts a
// commit in order, deduplicated in order of first appearance.
func fixShas(b Bug, order []SHA) []SHA {
	var out []SHA
	for _, w := range b.HexWords {
		for _, c := range order {
			if strings.HasPrefix(string(c), w) {
				if !slices.Contains(out, c) {
					out = append(out, c)
				}
				break
			}
		}
	}
	return out
}

// keyCommits are the clone's commits for a key: HEAD's history and the live
// chain; when some line names none of them, origin's branches after one
// fetch. A failed fetch leaves the local history, with a warning.
func keyCommits(ctx context.Context, full string, key Key, warn func(string)) ([]SHA, error) {
	local, err := revList(ctx, full, false)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(key.Bugs, func(b Bug) bool { return len(fixShas(b, local)) == 0 }) {
		return local, nil
	}
	if _, err := output(ctx, "git fetch in "+full, "git", []string{"-C", full, "fetch", "--quiet", "origin"}, RunOptions{}); err != nil {
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		warn("warning: the key names a fix the clone lacks, and fetching origin failed, so only the local history is read: " + err.Error())
		return local, nil
	}
	return revList(ctx, full, true)
}

// KeyPair is one fix: its sha, the tree of its parent and its own tree.
type KeyPair struct {
	SHA           SHA
	Before, After string
}

// KeyClass is a usable bug: at least one fix with a parent.
type KeyClass struct {
	ID    BugID
	Pairs []KeyPair
}

// Unusable is a bug with no fix in the clone, or only a root fix.
type Unusable struct {
	ID     BugID
	Reason string
}

// KeyClasses is the scorer's view of a key.
type KeyClasses struct {
	Classes  []KeyClass
	Unusable []Unusable
	Lines    map[BugID]string
	// Flags are each flagged bug's key-line flags with the manifest's weak
	// and contaminated lists merged in, sorted (key.ts:185-190).
	Flags map[BugID][]KeyFlag
}

func keyClasses(ctx context.Context, repo *Repo, order []SHA, trees TreeSource, bugs []Bug, lines map[BugID]string) (KeyClasses, error) {
	kc := KeyClasses{Lines: lines, Flags: map[BugID][]KeyFlag{}}
	for _, b := range bugs {
		flags := slices.Clone(b.Flags)
		if slices.Contains(repo.Weak, b.ID) {
			flags = append(flags, Weak)
		}
		if slices.Contains(repo.Contaminated, b.ID) {
			flags = append(flags, Contaminated)
		}
		slices.Sort(flags)
		if flags = slices.Compact(flags); len(flags) > 0 {
			kc.Flags[b.ID] = flags
		}
		shas := fixShas(b, order)
		if len(shas) == 0 {
			kc.Unusable = append(kc.Unusable, Unusable{b.ID, "no fix sha found in the key line"})
			continue
		}
		var pairs []KeyPair
		for _, sha := range shas {
			before, ok, err := trees.Tree(ctx, repo, string(sha)+"^")
			if err != nil {
				return kc, err
			}
			if !ok {
				continue
			}
			after, _, err := trees.Tree(ctx, repo, string(sha))
			if err != nil {
				return kc, err
			}
			pairs = append(pairs, KeyPair{sha, before, after})
		}
		if len(pairs) == 0 {
			kc.Unusable = append(kc.Unusable, Unusable{b.ID, "only a root commit"})
		} else {
			kc.Classes = append(kc.Classes, KeyClass{b.ID, pairs})
		}
	}
	return kc, nil
}

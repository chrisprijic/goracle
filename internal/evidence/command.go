package evidence

import (
	"fmt"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// Command is one printed command in the form each shell reads, as
// upstream's commandOf builds it (oracle-property.ts lines 2357 to 2420).
type Command struct {
	POSIX, PowerShell string
	// Cmd is empty when a value holds ", % or !, which cmd cannot carry.
	Cmd string
}

// Setting is one environment variable a command sets. Quote says whether
// its POSIX form is always quoted, as the property and unit are.
type Setting struct {
	Name, Value string
	Quote       bool
}

// A word that the shell reads as itself needs no quotes. PowerShell reads
// , as an array and @ as a splat, and cmd splits words at , ; and = and
// expands % and !; POSIX shells read all of these as themselves.
var (
	posixPlain = regexp.MustCompile(`^[\w./@%+=:,-]+$`)
	psPlain    = regexp.MustCompile(`^[\w./\\:+=-]+$`)
	cmdPlain   = regexp.MustCompile(`^[\w./\\:+-]+$`)
)

// NewCommand sets env, then runs goracle replay with flags and the -run
// pattern on the test file.
func NewCommand(env []Setting, pattern, file string, flags ...string) Command {
	program := strings.Join(append([]string{"goracle replay"}, flags...), " ") + " -run"
	var posix, ps, cmd []string
	cmdOK := true
	for _, e := range env {
		v := e.Value
		if e.Quote {
			v = posixQuoted(v)
		}
		posix = append(posix, e.Name+"="+v)
		ps = append(ps, "$env:"+e.Name+"="+psQuoted(e.Value)+";")
		cmdOK = cmdOK && !strings.ContainsAny(e.Value, `"%!`)
		cmd = append(cmd, `set "`+e.Name+"="+e.Value+`" &&`)
	}
	posix = append(posix, program, posixQuoted(pattern), plainOr(posixPlain, file, posixQuoted))
	ps = append(ps, program, psQuoted(pattern), plainOr(psPlain, file, psQuoted))
	cmd = append(cmd, program, `"`+pattern+`"`, plainOr(cmdPlain, file, func(s string) string { return `"` + s + `"` }))
	c := Command{POSIX: strings.Join(posix, " "), PowerShell: strings.Join(ps, " ")}
	if cmdOK && !strings.ContainsAny(file, `"%!`) {
		c.Cmd = strings.Join(cmd, " ")
	}
	return c
}

func plainOr(plain *regexp.Regexp, word string, quote func(string) string) string {
	if plain.MatchString(word) {
		return word
	}
	return quote(word)
}

// posixQuoted is text in a POSIX shell's single quotes.
func posixQuoted(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// psQuoted is text in PowerShell's single quotes, where the ASCII quote and
// U+2018 to U+201B each count as a quote and are doubled.
func psQuoted(s string) string {
	var b strings.Builder
	b.WriteByte('\'')
	for _, r := range s {
		if r == '\'' || r >= '‘' && r <= '‛' {
			b.WriteRune(r)
		}
		b.WriteRune(r)
	}
	b.WriteByte('\'')
	return b.String()
}

// Lines prints c under label: the POSIX form, or on Windows a PowerShell
// line and a cmd line.
func (c Command) Lines(label string) string {
	if runtime.GOOS != "windows" {
		return fmt.Sprintf("%s: %s", label, c.POSIX)
	}
	cmd := c.Cmd
	if cmd == "" {
		cmd = "use the PowerShell line for this name"
	}
	return fmt.Sprintf("%s (PowerShell): %s\n%s (cmd): %s", label, c.PowerShell, label, cmd)
}

// shellHex are the characters upstream's rerunPatternOf turns into "."
// because no shell reads them safely in a printed argument
// (oracle-property.ts line 2332). Go writes each as an RE2 hex escape, so
// the pattern stays exact.
const shellHex = "\"%!‘’‚‛"

// Pattern is the -run filter that selects exactly the test named name, a
// leaf's own t.Name(). Go splits names and patterns at /, so each element
// is anchored and quoted on its own.
func Pattern(name string) string {
	elems := strings.Split(name, "/")
	for i, e := range elems {
		var b strings.Builder
		for _, r := range regexp.QuoteMeta(e) {
			switch {
			case r < 0x100 && (strings.ContainsRune(shellHex, r) || !strconv.IsPrint(r)):
				fmt.Fprintf(&b, `\x%02X`, r)
			case strings.ContainsRune(shellHex, r) || !strconv.IsPrint(r):
				fmt.Fprintf(&b, `\x{%04X}`, r)
			default:
				b.WriteRune(r)
			}
		}
		elems[i] = "^" + b.String() + "$"
	}
	return strings.Join(elems, "/")
}

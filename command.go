package goracle

import (
	"fmt"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// command is one printed command in the form each shell reads, as
// upstream's commandOf builds it (oracle-property.ts lines 2357 to 2420).
type command struct {
	posix, powershell string
	// cmd is empty when a value holds ", % or !, which cmd cannot carry.
	cmd string
}

// setting is one environment variable a command sets. quote says whether
// its POSIX form is always quoted, as the property and unit are.
type setting struct {
	name, value string
	quote       bool
}

// A word that the shell reads as itself needs no quotes. PowerShell reads
// , as an array and @ as a splat, and cmd splits words at , ; and = and
// expands % and !; POSIX shells read all of these as themselves.
var (
	posixPlain = regexp.MustCompile(`^[\w./@%+=:,-]+$`)
	psPlain    = regexp.MustCompile(`^[\w./\\:+=-]+$`)
	cmdPlain   = regexp.MustCompile(`^[\w./\\:+-]+$`)
)

// newCommand sets env, then runs goracle replay with flags and the -run
// pattern on the test file.
func newCommand(env []setting, pattern, file string, flags ...string) command {
	program := strings.Join(append([]string{"goracle replay"}, flags...), " ") + " -run"
	var posix, ps, cmd []string
	cmdOK := true
	for _, e := range env {
		v := e.value
		if e.quote {
			v = posixQuoted(v)
		}
		posix = append(posix, e.name+"="+v)
		ps = append(ps, "$env:"+e.name+"="+psQuoted(e.value)+";")
		cmdOK = cmdOK && !strings.ContainsAny(e.value, `"%!`)
		cmd = append(cmd, `set "`+e.name+"="+e.value+`" &&`)
	}
	posix = append(posix, program, posixQuoted(pattern), plainOr(posixPlain, file, posixQuoted))
	ps = append(ps, program, psQuoted(pattern), plainOr(psPlain, file, psQuoted))
	cmd = append(cmd, program, `"`+pattern+`"`, plainOr(cmdPlain, file, func(s string) string { return `"` + s + `"` }))
	c := command{posix: strings.Join(posix, " "), powershell: strings.Join(ps, " ")}
	if cmdOK && !strings.ContainsAny(file, `"%!`) {
		c.cmd = strings.Join(cmd, " ")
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

// lines prints c under label: the POSIX form, or on Windows a PowerShell
// line and a cmd line.
func (c command) lines(label string) string {
	if runtime.GOOS != "windows" {
		return fmt.Sprintf("%s: %s", label, c.posix)
	}
	cmd := c.cmd
	if cmd == "" {
		cmd = "use the PowerShell line for this name"
	}
	return fmt.Sprintf("%s (PowerShell): %s\n%s (cmd): %s", label, c.powershell, label, cmd)
}

// rerunnable adds to err the command that reruns exactly the unit t, and
// its Saved line.
func (col *collection) rerunnable(t *testing.T, err error, saved string) error {
	return fmt.Errorf("%w\n%s\n%s", err, newCommand(nil, pattern(t.Name()), col.file).lines("Rerun"), saved)
}

package goracle

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// A POSIX shell runs each printed command with the environment and the
// pattern it was built from, and the pattern selects exactly the names it
// was built from. The cmd form gives way to the PowerShell line when a value
// holds a character cmd cannot carry.
func TestPOSIXShellRunsThePrintedCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	bin := t.TempDir()
	stub := "#!/bin/sh\nprintf '%s\\0' \"$GORACLE_PROPERTY\" \"$GORACLE_UNIT\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "goracle"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ id, unit string }{
		{"it's", `say "hi"`},
		{"100%", "plain"},
		{"wow!", "plain"},
		{"‘left’ and ‚low‛", "a b/c#d"},
		{"$HOME `pwd`", `back\slash`},
	} {
		name := "TestX/" + final(c.id) + "/" + final(c.unit)
		cmd := newCommand([]setting{
			{name: "GORACLE_PROPERTY", value: c.id, quote: true},
			{name: "GORACLE_UNIT", value: c.unit, quote: true},
		}, pattern(name), "-dir/x_test.go")
		sh := exec.Command("sh", "-c", cmd.posix)
		sh.Env = []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")}
		out, err := sh.Output()
		if err != nil {
			t.Fatalf("%s: %v", cmd.posix, err)
		}
		want := []string{c.id, c.unit, "replay", "-run", pattern(name), "-dir/x_test.go", ""}
		if got := strings.Split(string(out), "\x00"); !slices.Equal(got, want) {
			t.Errorf("%s ran with %q, want %q", cmd.posix, got, want)
		}
		elems := strings.Split(pattern(name), "/")
		for i, e := range strings.Split(name, "/") {
			if !regexp.MustCompile(elems[i]).MatchString(e) {
				t.Errorf("pattern %s does not select %s", elems[i], e)
			}
		}
		if wantCmd := !strings.ContainsAny(c.id+c.unit, `"%!`); (cmd.cmd != "") != wantCmd {
			t.Errorf("%s: cmd form %q, want one: %v", name, cmd.cmd, wantCmd)
		}
	}
}

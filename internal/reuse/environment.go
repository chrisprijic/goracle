package reuse

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/scanner"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// volatile are shell bookkeeping variables, which never count.
var volatile = []string{"_", "OLDPWD", "PWD", "SHLVL"}

// silent are the variables that Go reads without a line in the test log.
var silent = []string{"GODEBUG", "GOGC", "GOMAXPROCS", "GOMEMLIMIT", "GORACE", "GOROOT", "GOTRACEBACK", "TZ", "ZONEINFO"}

// folders are the variables that name the folders of os.TempDir,
// os.UserHomeDir and the like. A call before the tests start names none, and
// the test log misses it.
var folders = []string{"APPDATA", "HOME", "LOCALAPPDATA", "TEMP", "TMP", "TMPDIR", "USERPROFILE", "XDG_CACHE_HOME", "XDG_CONFIG_HOME"}

// inherit are the functions that copy the environment, or start a program
// that gets a copy.
var inherit = []string{"CreateProcess", "CreateProcessAsUser", "Environ", "ForkExec", "GetEnvironmentStrings", "StartProcess"}

// With is the inputs of the package when src replaces one of its Go files.
func (in Inputs) With(src []byte) Inputs {
	in.named = maps.Clone(in.named)
	if addNames(in.named, src) {
		in.All = cmp.Or(in.All, "the changed file")
	}
	return in
}

// Ask adds the variables that Go's test log shows the unmodified tests
// reading to those that count. The log misses a read before the tests start
// or through package syscall, so a variable that the tests' code names in a
// string counts already.
func (in Inputs) Ask(names []string) {
	for _, name := range names {
		in.named[envName(name)] = true
	}
}

// Covers reports whether Variables holds each variable that a mutant's run
// read, so that a change to it would show.
func (in Inputs) Covers(names []string) bool {
	return !slices.ContainsFunc(names, func(name string) bool {
		return !in.counts(name) && !slices.Contains(volatile, envName(name))
	})
}

// counts reports whether a change to the variable gives a run another store
// key.
func (in Inputs) counts(name string) bool {
	name = envName(name)
	switch {
	case name == "" || slices.Contains(volatile, name):
		return false
	case in.All != "" || in.named[name]:
		return true
	}
	return slices.Contains(silent, name) || slices.Contains(folders, name)
}

// Variables is a digest of every variable that counts and its value.
func (in Inputs) Variables() string {
	h := sha256.New()
	vars := os.Environ()
	slices.Sort(vars)
	for _, kv := range vars {
		if name, value, _ := strings.Cut(kv, "="); in.counts(name) {
			fmt.Fprintf(h, "%q\t%q\n", envName(name), in.repo.portable(value))
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// envName is a variable's name in one spelling. Windows ignores case.
func envName(name string) string {
	if runtime.GOOS == "windows" {
		return strings.ToUpper(name)
	}
	return name
}

// readsAll reports whether the package can read any variable without naming
// it: it can start programs, which get a copy of the environment, or it
// holds C. Go's fuzzing support, which each test binary holds, starts
// programs only under go test -fuzz.
func readsAll(p listed) bool {
	return p.ImportPath != "internal/fuzz" && slices.Contains(p.Imports, "os/exec") ||
		!p.Standard && len(p.CgoFiles) > 0
}

// addNames adds each word of the strings in a Go file to named, and reports
// whether the file names a function that inherits the environment. A file
// that has a function of its own by such a name counts too.
func addNames(named map[string]bool, src []byte) (all bool) {
	var s scanner.Scanner
	s.Init(token.NewFileSet().AddFile("", -1, len(src)), src, nil, 0)
	for {
		_, tok, lit := s.Scan()
		switch tok {
		case token.EOF:
			return all
		case token.STRING:
			if text, err := strconv.Unquote(lit); err == nil {
				lit = text
			}
			for word := range strings.FieldsFuncSeq(lit, func(c rune) bool {
				return c != '_' && (c < '0' || c > '9') && (c < 'A' || c > 'Z') && (c < 'a' || c > 'z')
			}) {
				if !named[word] {
					named[strings.Clone(envName(word))] = true
				}
			}
		case token.IDENT:
			all = all || slices.Contains(inherit, lit)
		}
	}
}

// environment fills in what the packages' code says of the variables it
// reads.
func (in *Inputs) environment(pkgs []listed) error {
	in.named = map[string]bool{}
	for _, p := range pkgs {
		// A test of a package lists it once more, as "p [p.test]".
		path, _, _ := strings.Cut(p.ImportPath, " ")
		if readsAll(p) {
			in.All = cmp.Or(in.All, path)
		}
		// A test's main package is generated, and lives in the build cache.
		if p.Standard || strings.HasSuffix(path, ".test") {
			continue
		}
		for _, name := range p.GoFiles {
			src, err := os.ReadFile(filepath.Join(p.Dir, name))
			if err != nil {
				return err
			}
			// golang.org/x/sys only passes on what its callers ask for.
			if addNames(in.named, src) && !strings.HasPrefix(path, "golang.org/x/sys/") {
				in.All = cmp.Or(in.All, path)
			}
		}
	}
	return nil
}

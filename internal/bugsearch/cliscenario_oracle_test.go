// This oracle owns the command line end to end: Main's snapshot, verify and
// prefix commands on one bench, with real git, real go test, Go repros and a
// fake claude. It owns cli.go#Main, cli.go#verifyCommand and
// cli.go#prefixCommand.
//
//	snapshot lib; snapshot lib; snapshot lib --force // → created, up-to-date, created (each past pnpm's warning)
//	verify lib two                                // → # lib ... # two ..., B1 OK, B4 FAIL
//	prefix lib --oracle O --judge none            // → B1 CAUGHT ... oracle catches 3/3 bugs (stable flips, unjudged)
//
// The law. For every bench repo, snapshot creates its snapshot, finds it up
// to date the next time, and rebuilds it with --force, and every command
// passes on the setup's and the tree setup's warnings, verify reports each
// bug whose repro shows it OK, an unusable one FAIL, and heads each repo with
// its name when it checks several, prefix reports each bug whose replays flip
// as caught, with no judge and with a judge shown each flip, counts the
// requests a judge did not answer, lists the unusable bugs, reports the
// placebo pairs with their skipped ones, and reports no key text when quiet,
// before a snapshot names the command that makes it, and refuses a snapshot
// changed since its seal, naming the changed files, and a named repo whose
// manifest is broken fails alone (cli).
//
// The expectations follow from the fixture: the quota library's history with
// Allowed fixed (B1, and B5 on the same fix) and Clamp fixed (B2), a key line
// with no sha (B4), a docs commit right after B1's fix (B6, whose fix^ is
// B1's fix and B2's fix^, so two placebo pairs are skipped), and the bench
// fixture's oracle for Allowed and Clamp.
// claude is this test binary in fake judge mode, saying none for B5. pnpm is a
// stand-in that writes its marker and hangs.
//
// Limits: one repo of five commits and a second repo for the heading, one
// scenario run by the determinism check twice.
package bugsearch

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

const scenarioPnpm = "#!/bin/sh\ncase \"$*\" in *--mode=tree*) rm -f node_modules;; esac\nmkdir -p node_modules && echo x > node_modules/.modules.yaml\nexec sleep 30\n"

type cliStep struct {
	name  string
	args  []string
	code  int
	has   []string // in stdout
	errs  []string // in stderr
	hasnt []string // not in stdout
}

func cliSteps() []cliStep {
	return []cliStep{
		{name: "prefix before a snapshot", args: []string{"prefix", "lib", "--oracle", "<O>", "--judge", "none"}, code: 1, errs: []string{"lib: its snapshot is not finished; run: goracle bug-search snapshot lib"}},
		{name: "snapshot", args: []string{"snapshot", "lib", "two"}, has: []string{"lib: created (", "two: created ("}, errs: []string{"pnpm did not exit within 1s"}},
		{name: "snapshot again", args: []string{"snapshot", "lib"}, has: []string{"lib: up-to-date ("}},
		{name: "snapshot --force", args: []string{"snapshot", "lib", "--force"}, has: []string{"lib: created ("}},
		{name: "verify", args: []string{"verify", "lib"}, code: 1, has: []string{"B1\tOK", "B2\tOK", "B4\tFAIL\tno fix sha found in the key line", "B5\tFAIL\tmissing", "B6\tFAIL\tmissing"}, hasnt: []string{"# lib"}},
		{name: "verify two repos", args: []string{"verify", "lib", "two"}, code: 1, has: []string{"# lib\n", "# two\n", "B1\tOK"}},
		{name: "prefix with an empty judge cache", args: []string{"prefix", "lib", "--oracle", "<O>", "--judge", "cache-only", "--quiet"}, has: []string{"oracle catches 0/4 bugs (judge-confirmed stable flips, 3 unanswered)", "unusable B4: no fix sha found in the key line"}},
		{name: "prefix with no judge", args: []string{"prefix", "lib", "--oracle", "<O>", "--judge", "none"},
			has: []string{"B1\tCAUGHT\tflips=1 ", "B2\tCAUGHT\tflips=1 ", "B5\tCAUGHT\tflips=1 ", "B6\tmissed\tflips=0 ", "oracle catches 3/4 bugs (stable flips, unjudged)", "caught B1,B2,B5", "unusable B4: no fix sha found in the key line", "Allowed admits zero"}},
		{name: "prefix with claude", args: []string{"prefix", "lib", "--oracle", "<O>"},
			has: []string{"B1\tCAUGHT\tflips=1 judged=1/1 ", "B5\tmissed\tflips=1 judged=0/1 ", "oracle catches 2/4 bugs (judge-confirmed stable flips, 0 unanswered)", "caught B1,B2\n"}},
		{name: "prefix with a placebo, quiet", args: []string{"prefix", "lib", "--oracle", "<O>", "--judge", "none", "--placebo", "--quiet"},
			has: []string{"placebo: bugs that flip without their fix: - (from 2 pairs, 0 of which couldn't run; 2 skipped: fix^ is another bug's fix; 0 without fix^^: fix^ is a root commit)"}, hasnt: []string{"Allowed admits zero", "CAUGHT"}},
		{name: "a broken manifest fails alone", args: []string{"verify", "bad"}, code: 1, errs: []string{"bad"}},
		{name: "the others still run", args: []string{"verify", "two"}, has: []string{"B1\tOK"}},
		{name: "a changed snapshot", args: []string{"prefix", "lib", "--oracle", "<O>", "--judge", "none"}, code: 1, errs: []string{"README.md"}},
	}
}

func cliScenarioDriver(_ int, r *goracle.Recorder[[]string]) error {
	r.Reach("one scenario")
	dir, err := os.MkdirTemp("", "cli-scenario-")
	if err != nil {
		return err
	}
	defer removeTree(dir)
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return err
	}
	src := func(a, c bool) upFile { return upFile{Path: "quota/quota.go", Text: quotaSource(a, c, false)} }
	base := []upFile{{Path: "go.mod", Text: fixtureGoMod}, {Path: ".gitignore", Text: "GENERATED.txt\n"}}
	with := func(f ...upFile) []upFile { return append(append([]upFile{}, base...), f...) }
	readme := upFile{Path: "README.md", Text: "# quota\n"}
	shas, err := upstreamRepo(filepath.Join(dir, "up"), with(src(false, false)), with(src(false, false), readme), with(src(true, false), readme),
		with(src(true, false), upFile{Path: "README.md", Text: "# quota\n\nA small library.\n"}), with(src(true, true), upFile{Path: "README.md", Text: "# quota\n\nA small library.\n"}))
	if err != nil {
		return err
	}
	manifest := func(name string) string {
		return fmt.Sprintf(`{"name":%q,"url":%q,"cutoff":%q,"split":"train","kind":"library","area":"quota","hint":"go","tsx":false,"setupTimeoutSec":1,
"setup":["echo generated > GENERATED.txt","pnpm install"],"treeSetup":["cp \"$SNAP/GENERATED.txt\" \"$TREE/GENERATED.txt\"","pnpm install --mode=tree"],"weak":["B2"],"contaminated":[]}`, name, filepath.Join(dir, "up"), shas[1])
	}
	key := "\xef\xbb\xbf# lib answer key\n\n" +
		"B1 | Allowed admits zero | Allowed(0) -> true | " + string(shas[2])[:10] + " | family: boundary\n" +
		"B2 | Clamp exceeds ten | Clamp(11) -> 11 | " + string(shas[4]) + " | family: boundary | weak\n" +
		"B4 | never fixed | a defaced 0123456789abcdef0 line | - |\n" +
		"B5 | Allowed again, no repro | Allowed(0) | " + string(shas[2])[:10] + " |\n" +
		"B6 | a docs fix, no repro | README | " + string(shas[3]) + " |\n"
	files := map[string]string{
		"bench/lib/manifest.json": manifest("lib"), "bench/two/manifest.json": manifest("two"), "bench/bad/manifest.json": `{"name":"bad"}`,
		"keys/lib/key/ANSWER-KEY.md": key, "keys/two/key/ANSWER-KEY.md": "# two\n\nB1 | Allowed admits zero | Allowed(0) -> true | " + string(shas[2]) + " |\n",
		"keys/lib/key/repro/B1.go": goRepro("quota.Allowed(0)", "got"), "keys/lib/key/repro/B2.go": goRepro("quota.Clamp(11)", "got != 10"),
		"keys/two/key/repro/B1.go":          goRepro("quota.Allowed(0)", "got"),
		"oracle/quota/quota_oracle_test.go": quotaOracle, "oracle/quota/helpers_test.go": quotaHelper, "oracle/NOTES.md": "not Go\n",
		"bin/pnpm": scenarioPnpm,
	}
	for p, text := range files {
		if err := errorsJoin(os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755), os.WriteFile(filepath.Join(dir, p), []byte(text), 0o755)); err != nil {
			return err
		}
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "bin", "claude"), []byte(fmt.Sprintf("#!/bin/sh\nexec env BUGSEARCH_FAKE_CLAUDE=1 BUGSEARCH_FAKE_NONE=B5 %q \"$@\"\n", self)), 0o755); err != nil {
		return err
	}
	oldPath := os.Getenv("PATH")
	os.Setenv("PATH", filepath.Join(dir, "bin")+string(os.PathListSeparator)+oldPath)
	defer os.Setenv("PATH", oldPath)
	var seen []string
	for _, s := range cliSteps() {
		if s.name == "a changed snapshot" {
			readme := filepath.Join(dir, "cache", "repos", "lib", "snap", "README.md")
			if err := errorsJoin(os.Chmod(readme, 0o644), os.WriteFile(readme, []byte("# changed\n"), 0o644)); err != nil {
				return err
			}
		}
		var args []string
		for _, a := range s.args {
			args = append(args, strings.ReplaceAll(a, "<O>", filepath.Join(dir, "oracle")))
		}
		var out, errb bytes.Buffer
		code := Main(append(args, "--bench", filepath.Join(dir, "bench"), "--cache", filepath.Join(dir, "cache"), "--keys", filepath.Join(dir, "keys")), &out, &errb, func(string) string { return "" })
		missing := []string{}
		for _, w := range s.has {
			if !strings.Contains(out.String(), w) {
				missing = append(missing, "stdout lacks "+w)
			}
		}
		for _, w := range s.errs {
			if !strings.Contains(errb.String(), w) {
				missing = append(missing, "stderr lacks "+w)
			}
		}
		for _, w := range s.hasnt {
			if strings.Contains(out.String(), w) {
				missing = append(missing, "stdout has "+w)
			}
		}
		seen = append(seen, fmt.Sprintf("%s: exit %d, %v", s.name, code, missing))
	}
	r.Observe("commands", seen)
	return nil
}

var cliScenario = goracle.Property[int, []string]{
	ID: "bug-search.cli",
	Law: goracle.Law{Name: "cli",
		Statement: "For every bench repo, snapshot creates its snapshot, finds it up to date the next time, and rebuilds it with --force, and every command passes on the setup's and the tree setup's warnings, verify reports each bug whose repro shows it OK, an unusable one FAIL, and heads each repo with its name when it checks several, prefix reports each bug whose replays flip as caught, with no judge and with a judge shown each flip, counts the requests a judge did not answer, lists the unusable bugs, reports the placebo pairs with their skipped ones, and reports no key text when quiet, before a snapshot names the command that makes it, and refuses a snapshot changed since its seal, naming the changed files, and a named repo whose manifest is broken fails alone.",
		Authority: "cli.go Main, verifyCommand and prefixCommand. docs/bug-search.md, Commands, verify and prefix.",
		Limits:    "One repo of five commits and a second for the heading. claude is the test binary's fake, saying none for B5. pnpm is a stand-in. Real go test and Go repros."},
	Owns:   []string{"cli.go#Main", "cli.go#verifyCommand", "cli.go#prefixCommand"},
	Cases:  []goracle.Case[int]{{Name: "the quota bench", History: 0, Enters: []string{"one scenario"}}},
	States: []string{"one scenario"},
	Model: func(int) goracle.Trace[[]string] {
		var out []string
		for _, s := range cliSteps() {
			out = append(out, fmt.Sprintf("%s: exit %d, []", s.name, s.code))
		}
		return goracle.Trace[[]string]{{Checkpoint: "commands", Value: out}}
	},
	Driver: cliScenarioDriver,
	Calibrations: []goracle.Calibration[int, []string]{{Name: "a quiet report shows the key", Case: "the quota bench", Law: "cli", Corrupt: func(tr goracle.Trace[[]string]) goracle.Trace[[]string] {
		tr[0].Value = append([]string{}, tr[0].Value...)
		tr[0].Value[9] = "prefix with a placebo, quiet: exit 0, [stdout has Allowed admits zero]"
		return tr
	}}},
}

func TestCliScenario(t *testing.T) { cliScenario.Run(t) }

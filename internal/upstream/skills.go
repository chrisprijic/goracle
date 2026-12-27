package upstream

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// names gives upstream's names in Go. At one place the first match wins.
var names = []string{
	"oracles-explore", "goracle-explore",
	"oracles-design", "goracle-design",
	"oracles-review", "goracle-review",
	"oracles-evaluate-review", "goracle-evaluate-review",
	"oracles-explain", "goracle-explain",
	"oracles-visualize", "goracle-visualize",
	"oracles-setup", "goracle-setup",
	"BEGIN @tanstack/oracles", "BEGIN goracle",
	"END @tanstack/oracles", "END goracle",
	"node_modules/@tanstack/oracles/skills/", "<goracle module>/skills/",
	"@tanstack/oracles", "github.com/chrisprijic/goracle",
	"oracle-gaps", "goracle gaps",
	"oracle-replay", "goracle replay",
	"an `oracleProperty`", "a `goracle.Property`",
	"An `oracleProperty`", "A `goracle.Property`",
	"`oracleProperty`", "`goracle.Property`",
	"`law` option", "`Law` field",
	"`law`", "`Law`",
	"`law.statement`", "`Law.Statement`",
	"`law.authority`", "`Law.Authority`",
	"`authority`", "`Law.Authority`",
	"`law.limits`", "`Law.Limits`",
	"`limits`", "`Law.Limits`",
	"`owns`", "`Owns`",
	"`histories`", "`Histories`",
	"`fixed`", "`Fixed`",
	"`constructed`", "`Constructed`",
	"`states`", "`States`",
	"`measured`", "`Measured`",
	"`runs`", "`Runs`",
	"`bases`", "`Bases`",
	"`fixedSeeds`", "`FixedSeeds`",
	"`resolve`", "`Resolve`",
	"`resolve(history)`", "`Resolve(history)`",
	"`model`", "`Model`",
	"`driver`", "`Driver`",
	"`check`", "`Check`",
	"`reached`", "`Reached`",
	"`calibration`", "`Calibration`",
	"`calibrations`", "`Calibrations`",
	"`corrupt`", "`Corrupt`",
	"`work: { ratio }`", "`Work.Ratio`",
	"<PREFIX>_RUNS_MULTIPLIER", "GORACLE_RUNS_MULTIPLIER",
}

// skillDocs are the docs that the skills link to, beside docs/instruments.
var skillDocs = []string{"glossary.md", "guide.md", "intro.md", "model-styles.md", "oracle-checklist.md"}

// CompileSkills returns goracle's skills and the docs they link to, by their
// slash-separated paths in the module: upstream's files from a checkout, with
// Go's names and then the passages that say something else in Go. A passage
// that is not in upstream's text exactly once is an error, and its file is
// returned without it.
func CompileSkills(checkout, passages string) (map[string]string, error) {
	oracles := os.DirFS(filepath.Join(checkout, "packages", "oracles"))
	files, goNames := map[string]string{}, strings.NewReplacer(names...)
	add := func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		text, err := fs.ReadFile(oracles, path)
		files[goNames.Replace(path)] = goNames.Replace(string(text))
		return err
	}
	roots := []string{"skills", "docs/instruments"}
	for _, name := range skillDocs {
		roots = append(roots, "docs/"+name)
	}
	for _, root := range roots {
		if err := fs.WalkDir(oracles, root, add); err != nil {
			return nil, err
		}
	}
	var errs []error
	for _, p := range parsePassages(passages) {
		// Passages are whole lines, so each match starts after a line end.
		text := "\n" + files[p.path]
		if n := strings.Count(text, "\n"+p.upstream); n != 1 {
			errs = append(errs, fmt.Errorf("%s: %d matches, want 1, for the passage\n%s", p.path, n, p.upstream))
			continue
		}
		files[p.path] = strings.Replace(text, "\n"+p.upstream, "\n"+p.goracle, 1)[1:]
	}
	return files, errors.Join(errs...)
}

// passage is a run of upstream's lines, already with Go's names, and the
// lines that replace it.
type passage struct{ path, upstream, goracle string }

// parsePassages reads skills/passages.txt, whose first lines describe it.
func parsePassages(text string) []passage {
	var all []passage
	path, side := "", new(string)
	for line := range strings.Lines(text) {
		switch marker := strings.TrimSpace(line); {
		case strings.HasPrefix(line, "=== "):
			path, side = strings.TrimPrefix(marker, "=== "), new(string)
		case marker == "--- upstream":
			all = append(all, passage{path: path})
			side = &all[len(all)-1].upstream
		case marker == "--- go" && len(all) > 0:
			side = &all[len(all)-1].goracle
		default:
			*side += line
		}
	}
	return all
}

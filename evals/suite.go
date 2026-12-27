package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
)

// suite is what evals/ holds.
type suite struct {
	dir     string
	cases   []evalCase
	graders map[string]grader
}

// An evalCase is one request to an agent, and what to look for in its work:
// the folder cases/<Name>, with case.json and prompt.md.
type evalCase struct {
	Name    string `json:"-"`
	Prompt  string `json:"-"`
	Skill   string // the skill that the case is about, without goracle-
	Tags    []string
	Fixture string   // the Go module in fixtures/ that the agent starts with
	Graders []string // names in graders/
	Tools   []string // what the agent may use besides reading: Bash, Write, Edit
}

// A grader looks at one property of a run: the folder graders/<name>. A
// judge model applies rubric.md, and the replies pass*.md and fail*.md
// calibrate it. A grader without a rubric is a check of the runner's own,
// which needs no model. grader.json holds its settings for the runner, and
// those of a judge that looks at something else than the last message.
type grader struct {
	rubric     string
	settings   map[string]any
	pass, fail map[string]string // file name to reply
}

func load(dir string) (suite, error) {
	s := suite{dir: dir, graders: map[string]grader{}}
	names, err := folders(filepath.Join(dir, "graders"))
	if err != nil {
		return s, err
	}
	for _, name := range names {
		if s.graders[name], err = loadGrader(filepath.Join(dir, "graders", name)); err != nil {
			return s, fmt.Errorf("grader %s: %w", name, err)
		}
	}
	if names, err = folders(filepath.Join(dir, "cases")); err != nil {
		return s, err
	}
	for _, name := range names {
		c := evalCase{Name: name}
		if err := readJSON(filepath.Join(dir, "cases", name, "case.json"), &c); err != nil {
			return s, fmt.Errorf("case %s: %w", name, err)
		}
		prompt, err := os.ReadFile(filepath.Join(dir, "cases", name, "prompt.md"))
		if err != nil {
			return s, fmt.Errorf("case %s: %w", name, err)
		}
		c.Prompt = string(prompt)
		if len(c.Graders) == 0 {
			return s, fmt.Errorf("case %s has no grader", name)
		}
		for _, g := range c.Graders {
			if _, ok := s.graders[g]; !ok {
				return s, fmt.Errorf("case %s: there is no grader %q", name, g)
			}
		}
		s.cases = append(s.cases, c)
	}
	return s, nil
}

func loadGrader(dir string) (g grader, err error) {
	unset := readJSON(filepath.Join(dir, "grader.json"), &g.settings)
	rubric, err := os.ReadFile(filepath.Join(dir, "rubric.md"))
	if errors.Is(err, os.ErrNotExist) {
		return g, unset
	}
	if unset != nil && !errors.Is(unset, os.ErrNotExist) {
		return g, unset
	}
	if err != nil {
		return g, err
	}
	g.rubric = string(rubric)
	if g.pass, err = replies(dir, "pass"); err != nil {
		return g, err
	}
	if g.fail, err = replies(dir, "fail"); err != nil {
		return g, err
	}
	if len(g.pass) == 0 || len(g.fail) == 0 {
		return g, errors.New("a rubric needs a pass.md and a fail.md that calibrate it")
	}
	return g, nil
}

func replies(dir, prefix string) (map[string]string, error) {
	names, err := filepath.Glob(filepath.Join(dir, prefix+"*.md"))
	found := map[string]string{}
	for _, name := range names {
		b, err := os.ReadFile(name)
		if err != nil {
			return nil, err
		}
		found[strings.TrimSuffix(filepath.Base(name), ".md")] = string(b)
	}
	return found, err
}

func folders(dir string) (names []string, err error) {
	entries, err := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return names, err
}

func readJSON(name string, v any) error {
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	return d.Decode(v)
}

func (s suite) list(w io.Writer) error {
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(t, "case\tskill\ttags\tgraders")
	for _, c := range s.cases {
		fmt.Fprintf(t, "%s\t%s\t%s\t%s\n", c.Name, c.Skill, strings.Join(c.Tags, ", "), strings.Join(c.Graders, ", "))
	}
	return t.Flush()
}

// A filter picks cases. Its empty fields pick every one.
type filter struct{ name, skill, tag string }

func (f filter) match(c evalCase) bool {
	named, _ := path.Match(f.name, c.Name)
	return (f.name == "" || named) &&
		(f.skill == "" || strings.TrimPrefix(f.skill, "goracle-") == c.Skill) &&
		(f.tag == "" || slices.Contains(c.Tags, f.tag))
}

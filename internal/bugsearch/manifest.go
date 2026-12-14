package bugsearch

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// BugID is a key class id: one capital letter and ASCII digits.
type BugID string

// SHA is a full 40-character commit id.
type SHA string

// Split keeps tuning repos apart from measurement repos.
type Split string

const (
	Train Split = "train"
	Test  Split = "test"
)

var (
	bugIDPattern = regexp.MustCompile(`^[A-Z][0-9]+$`)
	shaPattern   = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// LiveSpec is the manifest's live field: fixes written for bugs still present upstream.
type LiveSpec struct {
	Base  SHA
	Fixes []BugID
}

// Manifest is bench/<name>/manifest.json, validated.
type Manifest struct {
	Name, URL        string
	Cutoff           SHA
	Split            Split
	Kind, Area, Hint string
	TSX              bool
	Setup, TreeSetup []string
	// SetupTimeoutSec is 0 when the manifest leaves it out.
	SetupTimeoutSec    float64
	Weak, Contaminated []BugID
	Live               *LiveSpec
}

// LivePatch is one live fix: <keys>/<name>/live/<ID>.patch.
type LivePatch struct {
	ID   BugID
	File string
}

// LiveFixes is a manifest's live chain with its patch files resolved.
type LiveFixes struct {
	Base    SHA
	Patches []LivePatch
}

// Repo is one benchmark repo with every path the runner uses.
type Repo struct {
	Manifest
	// Full is the clone with history; Snap the sealed cutoff; Done its marker.
	Full, Snap, Done string
	// Key is ANSWER-KEY.md; KeyReproDir holds <ID>.go or <ID>.mjs repros.
	Key, KeyReproDir string
	LiveFixes        *LiveFixes
}

// FailedRepo is a bench folder that did not load.
type FailedRepo struct {
	Name, Error string
}

// Bench is every bench folder with a manifest.json, sorted by name.
type Bench struct {
	Repos  []*Repo
	Failed []FailedRepo
}

var manifestFields = []string{"name", "url", "cutoff", "split", "kind", "area", "hint", "tsx", "setup", "treeSetup", "weak", "contaminated", "live", "setupTimeoutSec"}

type fieldReader struct {
	where string
	obj   map[string]any
}

func (r fieldReader) fail(format string, args ...any) error {
	return fmt.Errorf("%s: %s", r.where, fmt.Sprintf(format, args...))
}

func (r fieldReader) str(k string) (string, error) {
	s, ok := r.obj[k].(string)
	if !ok {
		return "", r.fail("%q must be a string", k)
	}
	return s, nil
}

func (r fieldReader) strs(k string) ([]string, error) {
	v, present := r.obj[k]
	if !present {
		return []string{}, nil
	}
	items, ok := v.([]any)
	out := make([]string, 0, len(items))
	for _, x := range items {
		s, isStr := x.(string)
		ok = ok && isStr
		out = append(out, s)
	}
	if !ok {
		return nil, r.fail("%q must be an array of strings", k)
	}
	return out, nil
}

func (r fieldReader) ids(k, label string) ([]BugID, error) {
	v, err := r.strs(k)
	if err != nil {
		return nil, err
	}
	out := make([]BugID, len(v))
	for i, id := range v {
		if !bugIDPattern.MatchString(id) {
			return nil, r.fail("%s has a bad class id %q", label, id)
		}
		out[i] = BugID(id)
	}
	return out, nil
}

func (r fieldReader) sha(k, msg string) (SHA, error) {
	s, err := r.str(k)
	if err != nil {
		return "", err
	}
	if !shaPattern.MatchString(s) {
		return "", r.fail("%s", msg)
	}
	return SHA(s), nil
}

func (r fieldReader) unknown(allowed []string, label string) error {
	var extra []string
	for k := range r.obj {
		if !slices.Contains(allowed, k) {
			extra = append(extra, k)
		}
	}
	if len(extra) == 0 {
		return nil
	}
	sort.Strings(extra)
	return r.fail("%s %q", label, extra[0])
}

func parseLive(where string, raw any) (*LiveSpec, error) {
	obj, ok := raw.(map[string]any)
	r := fieldReader{where, obj}
	if !ok {
		return nil, r.fail(`"live" must be an object when present`)
	}
	if err := r.unknown([]string{"base", "fixes"}, `"live" has no field`); err != nil {
		return nil, err
	}
	base, err := r.sha("base", `"live" base must be a full 40-character sha`)
	if err != nil {
		return nil, err
	}
	if _, present := obj["fixes"]; !present {
		return nil, r.fail(`"live" has no field "fixes"`)
	}
	fixes, err := r.ids("fixes", `"live" fixes`)
	if err != nil {
		return nil, err
	}
	seen := map[BugID]bool{}
	for _, id := range fixes {
		if seen[id] {
			return nil, r.fail(`"live" fixes lists a class id twice`)
		}
		seen[id] = true
	}
	return &LiveSpec{Base: base, Fixes: fixes}, nil
}

// ParseManifest validates a manifest's JSON; every error names where and the field.
func ParseManifest(data []byte, where string) (Manifest, error) {
	var m Manifest
	var raw any
	if err := json.Unmarshal(data, &raw); err != nil {
		return m, fmt.Errorf("%s: not valid JSON", where)
	}
	obj, ok := raw.(map[string]any)
	r := fieldReader{where, obj}
	if !ok {
		return m, r.fail("not a JSON object")
	}
	if err := r.unknown(manifestFields, "unknown field"); err != nil {
		return m, err
	}
	var err error
	if m.Cutoff, err = r.sha("cutoff", `"cutoff" must be a full 40-character sha`); err != nil {
		return m, err
	}
	split, err := r.str("split")
	if err != nil || (split != string(Train) && split != string(Test)) {
		return m, r.fail(`"split" must be "train" or "test"`)
	}
	m.Split = Split(split)
	if m.TSX, ok = obj["tsx"].(bool); !ok {
		return m, r.fail(`"tsx" must be a boolean`)
	}
	if v, present := obj["setupTimeoutSec"]; present {
		n, isNum := v.(float64)
		if !isNum || n <= 0 || math.IsInf(n, 0) {
			return m, r.fail(`"setupTimeoutSec" must be a positive number when present`)
		}
		m.SetupTimeoutSec = n
	}
	if v, present := obj["live"]; present {
		if m.Live, err = parseLive(where, v); err != nil {
			return m, err
		}
	}
	for _, f := range []struct {
		key string
		to  *string
	}{{"name", &m.Name}, {"url", &m.URL}, {"kind", &m.Kind}, {"area", &m.Area}, {"hint", &m.Hint}} {
		if *f.to, err = r.str(f.key); err != nil {
			return m, err
		}
	}
	if m.Setup, err = r.strs("setup"); err != nil {
		return m, err
	}
	if m.TreeSetup, err = r.strs("treeSetup"); err != nil {
		return m, err
	}
	if m.Weak, err = r.ids("weak", `"weak"`); err != nil {
		return m, err
	}
	m.Contaminated, err = r.ids("contaminated", `"contaminated"`)
	return m, err
}

func loadRepo(file, dir, keysDir, cache string) (*Repo, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("%s: not valid JSON", file)
	}
	m, err := ParseManifest(data, file)
	if err != nil {
		return nil, err
	}
	if m.Name != dir {
		return nil, fmt.Errorf("%s: \"name\" is %q but the directory is %q", file, m.Name, dir)
	}
	base := filepath.Join(cache, "repos", m.Name)
	keys := filepath.Join(keysDir, m.Name)
	repo := &Repo{
		Manifest:    m,
		Full:        filepath.Join(base, "full"),
		Snap:        filepath.Join(base, "snap"),
		Done:        filepath.Join(base, "snap.done.json"),
		Key:         filepath.Join(keys, "key", "ANSWER-KEY.md"),
		KeyReproDir: filepath.Join(keys, "key", "repro"),
	}
	if m.Live != nil {
		repo.LiveFixes = &LiveFixes{Base: m.Live.Base}
		for _, id := range m.Live.Fixes {
			patch := filepath.Join(keys, "live", string(id)+".patch")
			st, err := os.Stat(patch)
			if err != nil {
				return nil, err
			}
			if !st.Mode().IsRegular() {
				return nil, fmt.Errorf("%s: live fix %s has no patch file", patch, id)
			}
			repo.LiveFixes.Patches = append(repo.LiveFixes.Patches, LivePatch{ID: id, File: patch})
		}
	}
	return repo, nil
}

// LoadBench reads each bench folder with a manifest.json. A folder that fails
// is listed in Failed and does not stop the others.
func LoadBench(benchDir, keysDir, cache string) Bench {
	var b Bench
	entries, _ := os.ReadDir(benchDir)
	for _, e := range entries {
		file := filepath.Join(benchDir, e.Name(), "manifest.json")
		if _, err := os.Stat(file); err != nil {
			continue
		}
		if r, err := loadRepo(file, e.Name(), keysDir, cache); err != nil {
			b.Failed = append(b.Failed, FailedRepo{e.Name(), err.Error()})
		} else {
			b.Repos = append(b.Repos, r)
		}
	}
	return b
}

// Repo returns the named repo, or why it cannot.
func (b Bench) Repo(name string) (*Repo, error) {
	for _, f := range b.Failed {
		if f.Name == name {
			return nil, fmt.Errorf("%s: %s", name, f.Error)
		}
	}
	var known []string
	for _, r := range b.Repos {
		if r.Name == name {
			return r, nil
		}
		known = append(known, r.Name)
	}
	if len(known) == 0 {
		known = []string{"none"}
	}
	return nil, fmt.Errorf("unknown repo %q (known: %s)", name, strings.Join(known, ", "))
}

func isDir(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

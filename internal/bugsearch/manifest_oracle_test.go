// This oracle owns the bench loader: which bench folders become repos,
// which fail alone and why, and that a field the table does not list is an
// error. It owns manifest.go#LoadBench, manifest.go#ParseManifest and
// manifest.go#Bench.Repo.
//
//	LoadBench(bench, keys, cache).Repos            // → alpha, gamma in name order, each with its cutoff and split
//	LoadBench(bench, keys, cache).Failed           // → beta, naming beta/manifest.json and "tsx" when tsx is 1
//	LoadBench(bench, keys, cache).Repo("beta")     // → error; Repo("alpha") still loads
//	ParseManifest(`{... "package": "x"}`, where)   // → error naming "package": a field the table lacks
//
// Why is a misspelled field a failure and not ignored? The scorer would run
// with the default the author meant to change, and nothing would say so. A
// loader that checks only the cutoff passes every well-formed manifest and
// misses that one.
//
// The field table is the mechanism: each field's type, whether it may be
// absent, and the cutoff, split, id and live rules on top.
//
// The laws. For every bench folder with a manifest.json, loading gives a repo
// named after the folder with its cutoff and split, or fails naming the file
// and the field; repos come in name order (manifest). For every manifest with
// a field the table does not list, loading fails naming it (unknown field).
// For every bench, a repo whose manifest or live patches are invalid fails by
// itself and the others still load (one repo fails alone).
//
// The model decides each folder from the documented table, written as a
// rule per field over value kinds. The driver writes the valid base manifest
// with at most one edit, and live patches that may be missing, calls
// LoadBench and Bench.Repo, and records each folder's outcome. Whether an
// error names its file and field is read as substrings.
//
// Limits: one edit per manifest; JSON values from a fixed pool of kinds; the
// error's wording beyond the file and the quoted field is not judged.
package bugsearch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

const manifestCutoff = "0123456789abcdef0123456789abcdef01234567"

var benchFolders = []string{"alpha", "beta", "gamma"}

var manifestFieldPool = []string{"name", "url", "cutoff", "split", "kind", "area", "hint", "tsx", "setup", "treeSetup",
	"weak", "contaminated", "live", "setupTimeoutSec", "package", "cutof", "Split"}

// Value kinds an edit sets; kind 2 is the field's own valid value.
const (
	vAbsent = iota
	vNull
	vValid
	vBadString
	vFraction
	vNegative
	vTrue
	vIDs
	vBadIDs
	vNumbers
	vObject
	vLive
	vLiveDup
	vLiveBadBase
	vLiveExtra
	vLiveNoFixes
	vKinds
)

func manifestValue(field, folder string, kind int) any {
	switch kind {
	case vNull:
		return nil
	case vValid:
		valid := map[string]any{"name": folder, "url": "https://example.invalid/" + folder, "cutoff": manifestCutoff, "split": "test",
			"kind": "library", "area": "a", "hint": "h", "tsx": true, "setup": []string{"true"}, "treeSetup": []string{"true"},
			"weak": []string{"B1"}, "contaminated": []string{"B2"}, "live": manifestValue(field, folder, vLive), "setupTimeoutSec": 2}
		if v, ok := valid[field]; ok {
			return v
		}
		return "x"
	case vBadString:
		return "ABCDEF0123456789abcdef0123456789abcdef01"
	case vFraction:
		return 1.5
	case vNegative:
		return -1
	case vTrue:
		return true
	case vIDs:
		return []string{"L1", "B12"}
	case vBadIDs:
		return []string{"b1"}
	case vNumbers:
		return []any{1}
	case vObject:
		return map[string]any{}
	case vLive:
		return map[string]any{"base": manifestCutoff, "fixes": []string{"L1", "L2"}}
	case vLiveDup:
		return map[string]any{"base": manifestCutoff, "fixes": []string{"L1", "L1"}}
	case vLiveBadBase:
		return map[string]any{"base": "abc", "fixes": []string{"L1"}}
	case vLiveExtra:
		return map[string]any{"base": manifestCutoff, "fixes": []string{"L1"}, "note": "x"}
	case vLiveNoFixes:
		return map[string]any{"base": manifestCutoff}
	}
	return nil
}

// fieldValid is the documented table: a field's type, whether it may be absent,
// and its own rule.
func fieldValid(field string, kind int) bool {
	if !slices.Contains(manifestFieldPool[:14], field) {
		return kind == vAbsent // a field the table does not list
	}
	if kind == vValid {
		return true
	}
	switch field {
	case "url", "kind", "area", "hint":
		return kind == vBadString // any string
	case "tsx":
		return kind == vTrue
	case "setup", "treeSetup":
		return kind == vAbsent || kind == vIDs || kind == vBadIDs // optional strings
	case "weak", "contaminated":
		return kind == vAbsent || kind == vIDs // optional class ids
	case "setupTimeoutSec":
		return kind == vAbsent || kind == vFraction // optional positive number
	case "live":
		return kind == vAbsent || kind == vLive // optional base sha and distinct ids
	}
	return false // name, cutoff and split have one valid value each here
}

type benchFolder struct {
	Folder       int
	Field, Kind  int
	Raw          bool // the file is not JSON
	MissingPatch bool
}

type benchPlan struct{ Folders []benchFolder }

type folderOutcome struct {
	Folder             string
	Loaded             bool
	Cutoff, Split      string
	Weak, Contaminated []BugID
	// NamesFile and NamesSubject: the error names the manifest (or patch) and the field.
	NamesFile, NamesSubject bool
	RepoFound               bool
}

type benchSeen struct {
	Order    []string
	Outcomes []folderOutcome
}

func (f benchFolder) live() bool {
	return manifestFieldPool[f.Field] == "live" && (f.Kind == vLive || f.Kind == vValid) && !f.Raw
}

func benchModel(p benchPlan) goracle.Trace[benchSeen] {
	want := benchSeen{Order: []string{}}
	for _, name := range benchFolders {
		i := slices.IndexFunc(p.Folders, func(f benchFolder) bool { return benchFolders[f.Folder] == name })
		if i < 0 {
			continue
		}
		f := p.Folders[i]
		ok := !f.Raw && fieldValid(manifestFieldPool[f.Field], f.Kind) && !(f.live() && f.MissingPatch)
		o := folderOutcome{Folder: name, Loaded: ok, RepoFound: ok}
		if ok {
			o.Cutoff, o.Split = manifestCutoff, "train"
			switch manifestFieldPool[f.Field] {
			case "split":
				o.Split = "test"
			case "weak":
				if f.Kind == vValid {
					o.Weak = []BugID{"B1"}
				}
				if f.Kind == vIDs {
					o.Weak = []BugID{"L1", "B12"}
				}
			case "contaminated":
				if f.Kind == vValid {
					o.Contaminated = []BugID{"B2"}
				}
				if f.Kind == vIDs {
					o.Contaminated = []BugID{"L1", "B12"}
				}
			}
			want.Order = append(want.Order, name)
		} else {
			o.NamesFile, o.NamesSubject = true, true
		}
		want.Outcomes = append(want.Outcomes, o)
	}
	return goracle.Trace[benchSeen]{{Checkpoint: "bench", Value: want}}
}

func benchDriver(p benchPlan, r *goracle.Recorder[benchSeen]) error {
	root, err := os.MkdirTemp("", "bench-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	bench, keys := filepath.Join(root, "bench"), filepath.Join(root, "keys")
	subject := map[string][2]string{}
	for _, f := range p.Folders {
		name, field := benchFolders[f.Folder], manifestFieldPool[f.Field]
		m := map[string]any{"name": name, "url": "https://example.invalid/" + name, "cutoff": manifestCutoff, "split": "train",
			"kind": "library", "area": "a", "hint": "h", "tsx": false, "setup": []string{}}
		if f.Kind == vAbsent {
			delete(m, field)
		} else {
			m[field] = manifestValue(field, name, f.Kind)
		}
		data, _ := json.Marshal(m)
		if f.Raw {
			data = []byte(`{"name": "` + name + `",`)
		}
		file := filepath.Join(bench, name, "manifest.json")
		if field == "live" && f.Kind == vObject {
			field = "base"
		}
		subject[name] = [2]string{file, `"` + field + `"`}
		if f.Raw {
			subject[name] = [2]string{file, ""}
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, data, 0o644); err != nil {
			return err
		}
		if f.live() {
			r.Reach("live patches")
			for _, id := range []string{"L1", "L2"} {
				patch := filepath.Join(keys, name, "live", id+".patch")
				if f.MissingPatch && id == "L2" {
					subject[name] = [2]string{patch, ""}
					continue
				}
				if err := os.MkdirAll(filepath.Dir(patch), 0o755); err != nil {
					return err
				}
				if err := os.WriteFile(patch, []byte("diff\n"), 0o644); err != nil {
					return err
				}
			}
		}
	}
	// A folder with no manifest is no repo at all.
	if err := os.MkdirAll(filepath.Join(bench, "zeta"), 0o755); err != nil {
		return err
	}
	b := LoadBench(bench, keys, filepath.Join(root, "cache"))
	got := benchSeen{Order: []string{}}
	for _, rp := range b.Repos {
		got.Order = append(got.Order, rp.Name)
	}
	for _, name := range benchFolders {
		if _, ok := subject[name]; !ok {
			continue
		}
		o := folderOutcome{Folder: name}
		if i := slices.IndexFunc(b.Repos, func(rp *Repo) bool { return rp.Name == name }); i >= 0 {
			o.Loaded, o.Cutoff, o.Split = true, string(b.Repos[i].Cutoff), string(b.Repos[i].Split)
			o.Weak = append([]BugID(nil), b.Repos[i].Weak...)
			o.Contaminated = append([]BugID(nil), b.Repos[i].Contaminated...)
		}
		for _, fr := range b.Failed {
			if fr.Name == name {
				o.NamesFile = strings.Contains(fr.Error, subject[name][0])
				o.NamesSubject = strings.Contains(fr.Error, subject[name][1])
			}
		}
		_, err := b.Repo(name)
		o.RepoFound = err == nil
		got.Outcomes = append(got.Outcomes, o)
	}
	failed := 0
	for _, o := range got.Outcomes {
		if !o.Loaded {
			failed++
		}
	}
	if failed > 0 && failed < len(got.Outcomes) {
		r.Reach("a broken folder beside a good one")
	}
	if slices.ContainsFunc(p.Folders, func(f benchFolder) bool { return f.Field >= 14 && f.Kind != vAbsent }) {
		r.Reach("an unknown field")
	}
	r.Observe("bench", got)
	return nil
}

func genBench(t *goracle.Tape, fields []int) benchPlan {
	var p benchPlan
	for i := range benchFolders {
		if !t.Bool() {
			continue
		}
		f := benchFolder{Folder: i, Field: fields[t.Intn(len(fields))], Kind: t.Intn(vKinds), Raw: t.Intn(8) == 0, MissingPatch: t.Bool()}
		if t.Intn(3) == 0 {
			f.Kind = vValid
		}
		p.Folders = append(p.Folders, f)
	}
	return p
}

var allFields = func() []int {
	out := make([]int, len(manifestFieldPool))
	for i := range out {
		out[i] = i
	}
	return out
}()

func corruptBench(f func(*benchSeen)) func(goracle.Trace[benchSeen]) goracle.Trace[benchSeen] {
	return func(tr goracle.Trace[benchSeen]) goracle.Trace[benchSeen] {
		f(&tr[0].Value)
		return tr
	}
}

var mixedBench = benchPlan{Folders: []benchFolder{
	{Folder: 2, Field: 3, Kind: vValid}, {Folder: 1, Field: 7, Kind: vFraction}, {Folder: 0, Field: 12, Kind: vLive},
}}

var missingPatchBench = benchPlan{Folders: []benchFolder{{Folder: 0, Field: 12, Kind: vLive, MissingPatch: true}, {Folder: 1, Field: 0, Kind: vValid}}}

var unknownBench = benchPlan{Folders: []benchFolder{{Folder: 0, Field: 14, Kind: vValid + 1}, {Folder: 1, Field: 15, Kind: vTrue}}}

var benchManifest = goracle.Property[benchPlan, benchSeen]{
	ID: "bug-search.bench.manifest",
	Law: goracle.Law{Name: "manifest",
		Statement: "For every bench folder with a manifest.json, loading gives a repo named after the folder, with a 40-character lowercase-hex cutoff and split train or test, or fails naming the file and the field; the repos come back in name order.",
		Authority: "docs/bug-search.md, Bench manifests (the field table; the parser rejects unknown fields, and each error names the file and the field); upstream bug-search.bench.manifest.",
		Limits:    "At most one edited field per manifest over a fixed pool of JSON value kinds."},
	Owns: []string{"manifest.go#LoadBench", "manifest.go#ParseManifest"},
	Cases: []goracle.Case[benchPlan]{
		{Name: "mixed", History: mixedBench, Enters: []string{"a broken folder beside a good one", "live patches"}},
		{Name: "manifest flags", History: benchPlan{Folders: []benchFolder{{Folder: 0, Field: 10, Kind: vIDs}, {Folder: 1, Field: 11, Kind: vValid}}}},
		{Name: "malformed live base string", History: benchPlan{Folders: []benchFolder{{Folder: 0, Field: 12, Kind: vLiveBadBase}}}},
		{Name: "live object without base", History: benchPlan{Folders: []benchFolder{{Folder: 0, Field: 12, Kind: vObject}}}},
	},
	Generate: func(t *goracle.Tape) benchPlan { return genBench(t, allFields) },
	Runs:     100, Seeds: []uint64{20261124},
	States:   []string{"a broken folder beside a good one", "live patches"},
	Measured: []string{"an unknown field"},
	Constructed: []goracle.Construction[benchPlan]{
		{Name: "break one of two", Enters: []string{"a broken folder beside a good one"}, Build: func(p benchPlan) benchPlan {
			return benchPlan{Folders: []benchFolder{{Folder: 0, Field: p.Folders0Field(), Kind: vNumbers}, {Folder: 2, Field: 0, Kind: vValid}}}
		}},
		{Name: "live", Enters: []string{"live patches"}, Build: func(p benchPlan) benchPlan {
			p.Folders = append(slices.DeleteFunc(slices.Clone(p.Folders), func(f benchFolder) bool { return f.Folder == 1 }), benchFolder{Folder: 1, Field: 12, Kind: vLive})
			return p
		}},
	},
	Model: benchModel, Driver: benchDriver,
	Calibrations: []goracle.Calibration[benchPlan, benchSeen]{
		{Name: "lost manifest flags", Case: "manifest flags", Law: "manifest", Corrupt: corruptBench(func(v *benchSeen) { v.Outcomes[0].Weak = nil })},
		{Name: "bad tsx accepted", Case: "mixed", Law: "manifest", Corrupt: corruptBench(func(v *benchSeen) { v.Outcomes[1].Loaded = true })},
		{Name: "unsorted", Case: "mixed", Law: "manifest", Corrupt: corruptBench(func(v *benchSeen) { slices.Reverse(v.Order) })},
	},
}

// Folders0Field is a field that every value kind but vValid can break.
func (p benchPlan) Folders0Field() int {
	if len(p.Folders) == 0 {
		return 1
	}
	return []int{0, 1, 2, 3, 7}[p.Folders[0].Field%5]
}

var unknownFields = []int{14, 15, 16}

var benchUnknown = goracle.Property[benchPlan, benchSeen]{
	ID: "bug-search.bench.unknown-field",
	Law: goracle.Law{Name: "unknown field",
		Statement: "For every manifest with a field the table doesn't list, loading fails and names that field.",
		Authority: "docs/bug-search.md, Bench manifests (the parser rejects unknown fields); upstream bug-search.bench.unknown-field.",
		Limits:    "The unknown fields are a misspelling, a dropped field and a case variant."},
	Owns:     []string{"manifest.go#ParseManifest"},
	Cases:    []goracle.Case[benchPlan]{{Name: "unknown", History: unknownBench, Enters: []string{"an unknown field"}}},
	Generate: func(t *goracle.Tape) benchPlan { return genBench(t, unknownFields) },
	Runs:     50, Seeds: []uint64{20261124},
	States:   []string{"an unknown field"},
	Measured: []string{"a broken folder beside a good one", "live patches"},
	Constructed: []goracle.Construction[benchPlan]{{Name: "misspell", Enters: []string{"an unknown field"}, Build: func(p benchPlan) benchPlan {
		return benchPlan{Folders: []benchFolder{{Folder: len(p.Folders) % 3, Field: 15, Kind: vValid + 1}}}
	}}},
	Model: benchModel, Driver: benchDriver,
	Calibrations: []goracle.Calibration[benchPlan, benchSeen]{
		{Name: "unknown ignored", Case: "unknown", Law: "unknown field", Corrupt: corruptBench(func(v *benchSeen) {
			v.Outcomes[0] = folderOutcome{Folder: "alpha", Loaded: true, Cutoff: manifestCutoff, Split: "train", RepoFound: true}
		})},
		{Name: "field unnamed", Case: "unknown", Law: "unknown field", Corrupt: corruptBench(func(v *benchSeen) { v.Outcomes[1].NamesSubject = false })},
	},
}

var benchAlone = goracle.Property[benchPlan, benchSeen]{
	ID: "bug-search.bench.one-repo-fails-alone",
	Law: goracle.Law{Name: "one repo fails alone",
		Statement: "For every bench, a repo whose manifest or live patches are invalid fails by itself, and the other repos still load.",
		Authority: "docs/bug-search.md, Bench manifests (a folder whose manifest fails to load is an error only when a command names it); manifest.go LoadBench doc; upstream bug-search.bench.one-repo-fails-alone.",
		Limits:    "Up to three folders and one folder without a manifest."},
	Owns: []string{"manifest.go#LoadBench", "manifest.go#Bench.Repo"},
	Cases: []goracle.Case[benchPlan]{
		{Name: "missing patch", History: missingPatchBench, Enters: []string{"a broken folder beside a good one", "live patches"}},
		{Name: "mixed", History: mixedBench, Enters: []string{"a broken folder beside a good one", "live patches"}},
		{Name: "an empty live object beside a good one", History: benchPlan{Folders: []benchFolder{{Folder: 0, Field: 12, Kind: vObject}, {Folder: 1, Field: 0, Kind: vValid}}},
			Enters: []string{"a broken folder beside a good one"}},
	},
	Generate: func(t *goracle.Tape) benchPlan { return genBench(t, allFields) },
	Runs:     50, Seeds: []uint64{20261124},
	States:   []string{"a broken folder beside a good one"},
	Measured: []string{"live patches", "an unknown field"},
	Constructed: []goracle.Construction[benchPlan]{{Name: "patch missing beside a good one", Enters: []string{"a broken folder beside a good one"}, Build: func(benchPlan) benchPlan {
		return missingPatchBench
	}}},
	Model: benchModel, Driver: benchDriver,
	Calibrations: []goracle.Calibration[benchPlan, benchSeen]{
		{Name: "one failure fails all", Case: "missing patch", Law: "one repo fails alone", Corrupt: corruptBench(func(v *benchSeen) {
			v.Order = []string{}
			v.Outcomes[1] = folderOutcome{Folder: "beta", NamesFile: true, NamesSubject: true}
		})},
		{Name: "missing patch loads", Case: "missing patch", Law: "one repo fails alone", Corrupt: corruptBench(func(v *benchSeen) { v.Outcomes[0].RepoFound = true })},
	},
}

func TestBenchManifest(t *testing.T)     { benchManifest.Run(t) }
func TestBenchUnknownField(t *testing.T) { benchUnknown.Run(t) }
func TestBenchFailsAlone(t *testing.T)   { benchAlone.Run(t) }

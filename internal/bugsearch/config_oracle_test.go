// This oracle owns where the runner reads and writes and which environment
// knobs it accepts: the cache and keys folders, a repo's paths under them,
// and the two numeric knobs. It owns config.go#CacheDir, config.go#KeysDir,
// config.go#KnobsFromEnv and manifest.go#loadRepo.
//
//	CacheDir("", env{HOME: "/home/u"})          // → "/home/u/.cache/bug-search"
//	CacheDir("", env{XDG_CACHE_HOME: "/x"})     // → "/x/bug-search"
//	KeysDir("build/keys", env{})                // → <cwd>/build/keys, taken literally
//	repo.Key                                    // → <keys>/alpha/key/ANSWER-KEY.md
//	KnobsFromEnv(env{AR_JUDGE_PARALLEL: "1e3"}) // → error naming AR_JUDGE_PARALLEL
//
// Why can an empty variable not hide the default? Each folder is the first of
// its sources that is set, so BUG_SEARCH_CACHE="" must count as unset and fall
// through to XDG_CACHE_HOME; a reader that treats "" as a value resolves the
// cache to the working directory and scatters runs there.
//
// The mechanism is a precedence list per folder (flag, variable, XDG, home)
// and a digits-only reading of each knob.
//
// The laws. For every path the runner reads or writes, the cache is the first
// set of --cache, BUG_SEARCH_CACHE, $XDG_CACHE_HOME/bug-search and
// ~/.cache/bug-search; the keys the first of --keys, BUG_SEARCH_KEYS and
// ~/.local/share/bug-search/keys; a repo's clone, snapshot and marker sit
// under <cache>/repos/<name>, its key, repros and live patches under
// <keys>/<name>; all taken literally, a relative path against the working
// directory (paths). For every knob, its value is a positive integer in ASCII
// digits that an int holds, or the run fails naming a bad knob; unset gives
// its default (knobs).
//
// The model writes the precedence out over tokens (absolute under a temp root,
// relative, "~" literal, unset) and the knob rule over a value table. The
// driver calls the real functions, then LoadBench on a bench whose keys may
// hold a live patch, and records paths with the temp root and working
// directory replaced by markers.
//
// Limits: HOME is always set (an unset HOME falls back to the OS user home,
// which no history controls). An empty value counts as unset, as upstream has
// always done, which is not a decided rule.
package bugsearch

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

// pathTokens: "" is unset, a leading "@" is the temp root, others are literal.
var pathTokens = []string{"", "@/a", "@/b", "rel/c", "~/d"}

type pathsHistory struct {
	CacheFlag, CacheEnv, XDG, Home, KeysFlag, KeysEnv int
	Live                                              bool
}

type pathsSeen struct {
	Cache, Keys                   string
	Full, Snap, Done, Key, Repros string
	Patch                         string
	LoadFailed                    bool
}

// resolve is a token as the law reads it: literal, made absolute against <cwd>.
func resolve(tok string) string {
	switch {
	case strings.HasPrefix(tok, "@"):
		return "<root>" + tok[1:]
	case strings.HasPrefix(tok, "/"):
		return tok
	}
	return "<cwd>/" + tok
}

func first(toks ...string) string {
	for _, t := range toks {
		if t != "" {
			return t
		}
	}
	return ""
}

func pathsModel(h pathsHistory) goracle.Trace[pathsSeen] {
	home := pathTokens[1+h.Home%4]
	cacheFallback := home + "/.cache/bug-search"
	if x := pathTokens[h.XDG]; x != "" {
		cacheFallback = x + "/bug-search"
	}
	cache := resolve(first(pathTokens[h.CacheFlag], pathTokens[h.CacheEnv], cacheFallback))
	keys := resolve(first(pathTokens[h.KeysFlag], pathTokens[h.KeysEnv], home+"/.local/share/bug-search/keys"))
	want := pathsSeen{Cache: cache, Keys: keys}
	// The driver writes the patch only under the temp root's keys folders.
	if h.Live && !strings.HasPrefix(keys, "<root>") {
		want.LoadFailed = true
		return goracle.Trace[pathsSeen]{{Checkpoint: "paths", Value: want}}
	}
	want.Full, want.Snap, want.Done = cache+"/repos/alpha/full", cache+"/repos/alpha/snap", cache+"/repos/alpha/snap.done.json"
	want.Key, want.Repros = keys+"/alpha/key/ANSWER-KEY.md", keys+"/alpha/key/repro"
	if h.Live {
		want.Patch = keys + "/alpha/live/L1.patch"
	}
	return goracle.Trace[pathsSeen]{{Checkpoint: "paths", Value: want}}
}

func pathsDriver(h pathsHistory, r *goracle.Recorder[pathsSeen]) error {
	root, err := os.MkdirTemp("", "paths-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	if root, err = filepath.EvalSymlinks(root); err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	at := func(tok string) string { return strings.Replace(tok, "@", root, 1) }
	env := map[string]string{"BUG_SEARCH_CACHE": at(pathTokens[h.CacheEnv]), "XDG_CACHE_HOME": at(pathTokens[h.XDG]),
		"HOME": at(pathTokens[1+h.Home%4]), "BUG_SEARCH_KEYS": at(pathTokens[h.KeysEnv])}
	if pathTokens[h.CacheFlag] == "" && pathTokens[h.CacheEnv] == "" && pathTokens[h.XDG] != "" {
		r.Reach("XDG decides the cache")
	}
	if h.CacheEnv == 0 && h.CacheFlag == 0 {
		r.Reach("an unset variable falls through")
	}
	mark := func(p string) string {
		p = strings.Replace(p, root, "<root>", 1)
		return strings.Replace(p, cwd, "<cwd>", 1)
	}
	cache, err1 := CacheDir(at(pathTokens[h.CacheFlag]), func(k string) string { return env[k] })
	keys, err2 := KeysDir(at(pathTokens[h.KeysFlag]), func(k string) string { return env[k] })
	if err1 != nil || err2 != nil {
		return err1
	}
	got := pathsSeen{Cache: mark(cache), Keys: mark(keys)}
	bench := filepath.Join(root, "bench", "alpha")
	m := `{"name":"alpha","url":"u","cutoff":"` + manifestCutoff + `","split":"train","kind":"k","area":"a","hint":"h","tsx":false`
	if h.Live {
		m += `,"live":{"base":"` + manifestCutoff + `","fixes":["L1"]}`
		for _, tok := range pathTokens {
			if strings.HasPrefix(tok, "@") {
				for _, under := range []string{"", "/.local/share/bug-search/keys"} {
					patch := filepath.Join(at(tok)+under, "alpha", "live", "L1.patch")
					if err := os.MkdirAll(filepath.Dir(patch), 0o755); err != nil {
						return err
					}
					if err := os.WriteFile(patch, []byte("diff\n"), 0o644); err != nil {
						return err
					}
				}
			}
		}
	}
	if err := os.MkdirAll(bench, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(bench, "manifest.json"), []byte(m+"}"), 0o644); err != nil {
		return err
	}
	b := LoadBench(filepath.Dir(bench), keys, cache)
	if len(b.Repos) == 0 {
		got.LoadFailed = true
		r.Observe("paths", got)
		return nil
	}
	rp := b.Repos[0]
	got.Full, got.Snap, got.Done, got.Key, got.Repros = mark(rp.Full), mark(rp.Snap), mark(rp.Done), mark(rp.Key), mark(rp.KeyReproDir)
	if rp.LiveFixes != nil {
		got.Patch = mark(rp.LiveFixes.Patches[0].File)
	}
	r.Observe("paths", got)
	return nil
}

var configPaths = goracle.Property[pathsHistory, pathsSeen]{
	ID: "bug-search.bench.paths",
	Law: goracle.Law{Name: "paths",
		Statement: "For every path the runner reads or writes, the cache is the first of --cache, BUG_SEARCH_CACHE, $XDG_CACHE_HOME/bug-search and ~/.cache/bug-search that is set, the keys are the first of --keys, BUG_SEARCH_KEYS and ~/.local/share/bug-search/keys, and a repo's key, repro folder and live patches sit under the keys folder, all taken literally.",
		Authority: "docs/bug-search.md, Options shared by all commands and Cache and Answer keys tables; upstream bug-search.bench.paths.",
		Limits:    "HOME is always set. An empty value counts as unset (not a decided rule). A relative XDG_CACHE_HOME is taken as written."},
	Owns: []string{"config.go#CacheDir", "config.go#KeysDir", "manifest.go#loadRepo"},
	Cases: []goracle.Case[pathsHistory]{
		{Name: "xdg", History: pathsHistory{XDG: 2, Home: 0, KeysEnv: 1, Live: true}, Enters: []string{"XDG decides the cache", "an unset variable falls through"}},
		{Name: "flags win", History: pathsHistory{CacheFlag: 3, CacheEnv: 1, XDG: 2, KeysFlag: 4, KeysEnv: 1}},
	},
	Generate: func(t *goracle.Tape) pathsHistory {
		n := len(pathTokens)
		return pathsHistory{CacheFlag: t.Intn(n), CacheEnv: t.Intn(n), XDG: t.Intn(n), Home: t.Intn(4), KeysFlag: t.Intn(n), KeysEnv: t.Intn(n), Live: t.Bool()}
	},
	Runs: 60, Seeds: []uint64{20261124},
	States: []string{"XDG decides the cache", "an unset variable falls through"},
	Constructed: []goracle.Construction[pathsHistory]{
		{Name: "only xdg", Enters: []string{"XDG decides the cache", "an unset variable falls through"}, Build: func(h pathsHistory) pathsHistory {
			h.CacheFlag, h.CacheEnv, h.XDG = 0, 0, 1+h.XDG%4
			return h
		}},
		{Name: "unset", Enters: []string{"an unset variable falls through"}, Build: func(h pathsHistory) pathsHistory {
			h.CacheFlag, h.CacheEnv = 0, 0
			return h
		}},
	},
	Model: pathsModel, Driver: pathsDriver,
	Calibrations: []goracle.Calibration[pathsHistory, pathsSeen]{
		{Name: "home over xdg", Case: "xdg", Law: "paths", Corrupt: func(tr goracle.Trace[pathsSeen]) goracle.Trace[pathsSeen] {
			tr[0].Value.Cache = "<root>/a/.cache/bug-search"
			return tr
		}},
		{Name: "patch outside keys", Case: "xdg", Law: "paths", Corrupt: func(tr goracle.Trace[pathsSeen]) goracle.Trace[pathsSeen] {
			tr[0].Value.Patch = "<root>/b/alpha/live/L1.patch"
			return tr
		}},
	},
}

// knobValues: a value, whether it is a positive int in ASCII digits, and its number.
var knobValues = []struct {
	raw string
	ok  bool
	n   int
}{
	{"", true, -1}, {"1", true, 1}, {"6", true, 6}, {"007", true, 7}, {"9223372036854775807", true, 9223372036854775807},
	{"0", false, 0}, {"-1", false, 0}, {"+5", false, 0}, {" 5", false, 0}, {"5 ", false, 0}, {"1e3", false, 0},
	{"1.5", false, 0}, {"abc", false, 0}, {"9223372036854775808", false, 0}, {"٣", false, 0},
}

var knobNames = []string{"BUG_SEARCH_REPRO_PROCS", "AR_JUDGE_PARALLEL"}
var knobDefaults = []int{9223372036854775807, 6}

type knobsHistory struct{ Procs, Judges int }

type knobsSeen struct {
	Values []int
	// Named are the knob names the error holds; empty when it read.
	Named []string
}

func knobsModel(h knobsHistory) goracle.Trace[knobsSeen] {
	want := knobsSeen{Values: []int{}, Named: []string{}}
	for i, v := range []int{h.Procs, h.Judges} {
		switch k := knobValues[v]; {
		case !k.ok:
			want.Named = append(want.Named, knobNames[i])
		case k.n < 0:
			want.Values = append(want.Values, knobDefaults[i])
		default:
			want.Values = append(want.Values, k.n)
		}
	}
	if len(want.Named) > 0 {
		want.Values = []int{}
	}
	return goracle.Trace[knobsSeen]{{Checkpoint: "knobs", Value: want}}
}

func knobsDriver(h knobsHistory, r *goracle.Recorder[knobsSeen]) error {
	if !knobValues[h.Procs].ok && !knobValues[h.Judges].ok {
		r.Reach("both knobs bad")
	}
	env := map[string]string{knobNames[0]: knobValues[h.Procs].raw, knobNames[1]: knobValues[h.Judges].raw}
	k, err := KnobsFromEnv(func(n string) string { return env[n] })
	got := knobsSeen{Values: []int{}, Named: []string{}}
	if err != nil {
		for _, n := range knobNames {
			if strings.Contains(err.Error(), n) {
				got.Named = append(got.Named, n)
			}
		}
	} else {
		got.Values = []int{k.ReproProcs, k.JudgeParallel}
	}
	r.Observe("knobs", got)
	return nil
}

// knobsCheck: values exact; an error must name at least one bad knob and no good one.
func knobsCheck(_ knobsHistory, got, want goracle.Trace[knobsSeen]) *goracle.Violation {
	g, w := got[0].Value, want[0].Value
	if len(w.Named) == 0 || len(g.Named) == 0 {
		return goracle.Differs("knobs", "knobs", g, w)
	}
	for _, n := range g.Named {
		if !slices.Contains(w.Named, n) {
			return goracle.Differs("knobs", "knobs", g, w)
		}
	}
	return goracle.Differs("knobs", "knobs", g.Values, w.Values)
}

var configKnobs = goracle.Property[knobsHistory, knobsSeen]{
	ID: "bug-search.bench.knobs",
	Law: goracle.Law{Name: "knobs",
		Statement: "For every remaining environment knob, the value is a positive integer written in ASCII digits that an int holds, or the run fails naming the knob; an unset knob takes its default.",
		Authority: "docs/bug-search.md (BUG_SEARCH_REPRO_PROCS: no cap when unset; AR_JUDGE_PARALLEL); config.go KnobsFromEnv; upstream bug-search.bench.knobs (a safe integer there, an int here).",
		Limits:    "When both knobs are bad, either may be named: the law does not order them."},
	Owns: []string{"config.go#KnobsFromEnv"},
	Cases: []goracle.Case[knobsHistory]{
		{Name: "exponent", History: knobsHistory{Procs: 0, Judges: 10}},
		{Name: "leading zeros", History: knobsHistory{Procs: 3, Judges: 0}},
		{Name: "both bad", History: knobsHistory{Procs: 13, Judges: 5}, Enters: []string{"both knobs bad"}},
	},
	Generate: func(t *goracle.Tape) knobsHistory {
		return knobsHistory{Procs: t.Intn(len(knobValues)), Judges: t.Intn(len(knobValues))}
	},
	Runs: 100, Seeds: []uint64{20261124},
	States: []string{"both knobs bad"},
	Constructed: []goracle.Construction[knobsHistory]{{Name: "break both", Enters: []string{"both knobs bad"}, Build: func(h knobsHistory) knobsHistory {
		h.Procs, h.Judges = 5+h.Procs%10, 5+h.Judges%10
		return h
	}}},
	Model: knobsModel, Driver: knobsDriver, Check: knobsCheck,
	Calibrations: []goracle.Calibration[knobsHistory, knobsSeen]{
		{Name: "exponent read as 1000", Case: "exponent", Law: "knobs", Corrupt: func(tr goracle.Trace[knobsSeen]) goracle.Trace[knobsSeen] {
			tr[0].Value = knobsSeen{Values: []int{knobDefaults[0], 1000}, Named: []string{}}
			return tr
		}},
		{Name: "wrong knob named", Case: "exponent", Law: "knobs", Corrupt: func(tr goracle.Trace[knobsSeen]) goracle.Trace[knobsSeen] {
			tr[0].Value.Named = []string{knobNames[0]}
			return tr
		}},
	},
}

func TestBenchPaths(t *testing.T) { configPaths.Run(t) }
func TestBenchKnobs(t *testing.T) { configKnobs.Run(t) }

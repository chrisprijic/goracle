// This oracle owns the prefix command's cache as the command line runs it:
// Main prefix, repeated and varied, on a real snapshot. It owns
// cli.go#prefixCommand, prefix.go#Prefix and prefix.go#prefixRun.cachedRuns.
//
//	prefix lib --oracle O --judge none   // → go test runs
//	prefix lib --oracle O --judge none   // → the same report, no go test run
//	(helper_test.go edited) prefix ...   // → go test runs
//
// The law. For every prefix command, a repeated run comes whole from the
// cache with the same report, a changed oracle file or file beside it (a
// helper an oracle file uses), setting or seed, or a snapshot built again,
// runs again, and a run stopped by the time limit is never kept, every run of
// a command runs the oracle files as the command read them when it began, and
// leaves no copy of them behind, and a record that a crash left torn runs
// again (cache).
//
// go is a stand-in on PATH for go test only: it logs each call and reports a
// passing test, it hangs while a hang flag exists, and it appends to the
// oracle file in the oracle folder while an edit flag exists (an edit during
// the run).
//
// Limits: one repo, one usable bug, an oracle that finds nothing (replays are
// the cli law's and the cache key law's). Each command's runs are compared as
// none or some.
package bugsearch

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle"
)

var cliCacheSteps = []string{
	"first run: some",
	"repeated: none, the same report",
	"helper edited: some",
	"repeated: none, the same report",
	"oracle file edited: some",
	"a setting changed: some",
	"a seed changed: some",
	"snapshot built again: some",
	"stopped by the time limit: some",
	"the same command again: some",
	"edited during the run: some",
	"the file as read at the start: none",
	"a torn record: some",
	"copies left: 0",
}

func cliCacheDriver(_ int, r *goracle.Recorder[[]string]) error {
	r.Reach("one scenario")
	w, err := newCliWorld(true)
	if w != nil {
		defer removeTree(w.dir)
	}
	if err != nil {
		return err
	}
	file, helper := filepath.Join(w.oracle, "q", "q_oracle_test.go"), filepath.Join(w.oracle, "q", "helper_test.go")
	hang, edit := filepath.Join(w.dir, "hang"), filepath.Join(w.dir, "edit")
	script := fmt.Sprintf(`if [ -e %[1]q ]; then echo '{"Action":"run","Package":"m/q","Test":"TestQ"}'; exec sleep 30; fi
if [ -e %[2]q ]; then rm -f %[2]q; printf '// edited during the run\n' >> %[3]q; fi
echo '{"Action":"run","Package":"m/q","Test":"TestQ"}'
echo '{"Action":"pass","Package":"m/q","Test":"TestQ"}'
echo '{"Action":"pass","Package":"m/q"}'`, hang, edit, file)
	log, restore, err := fakeGo(w.dir, script)
	if err != nil {
		return err
	}
	defer restore()
	calls := func() int { data, _ := os.ReadFile(log); return strings.Count(string(data), "go test") }
	copies := 0
	var seen []string
	var first string
	step := func(name string, args ...string) (string, error) {
		before := calls()
		code, out, errText := w.main(append([]string{"prefix", "lib", "--oracle", w.oracle, "--judge", "none"}, args...)...)
		if code != 0 {
			return "", fmt.Errorf("%s: exit %d: %s", name, code, errText)
		}
		staged, _ := os.ReadDir(filepath.Join(w.cache, "prefix", "staged"))
		copies += len(staged)
		ran := map[bool]string{false: "none", true: "some"}[calls() > before]
		seen = append(seen, name+": "+ran)
		return out, nil
	}
	write := func(p, text string) error { return os.WriteFile(p, []byte(text), 0o644) }
	var out string
	for _, s := range []struct {
		name string
		do   func() error
		args []string
	}{
		{"first run", nil, nil},
		{"repeated", nil, nil},
		{"helper edited", func() error { return write(helper, "package q\n\n// edited\n") }, nil},
		{"repeated", nil, nil},
		{"oracle file edited", func() error { return write(file, "package q\n\n// edited\n") }, nil},
		{"a setting changed", nil, []string{"--timeout-s", "30"}},
		{"a seed changed", nil, []string{"--seed", "5"}},
		{"snapshot built again", func() error {
			if code, _, e := w.main("snapshot", "lib", "--force"); code != 0 {
				return fmt.Errorf("snapshot --force: %s", e)
			}
			return nil
		}, nil},
		{"stopped by the time limit", func() error { return write(hang, "") }, []string{"--timeout-s", "0.5"}},
		{"the same command again", func() error { return os.Remove(hang) }, []string{"--timeout-s", "0.5"}},
		{"edited during the run", func() error { return write(edit, "") }, []string{"--seed", "6"}},
		{"the file as read at the start", func() error { return write(file, "package q\n\n// edited\n") }, []string{"--seed", "6"}},
		{"a torn record", func() error {
			runs, _ := filepath.Glob(filepath.Join(w.cache, "prefix", "lib", "runs", "*.json"))
			if len(runs) == 0 {
				return fmt.Errorf("no run record kept")
			}
			for _, p := range runs {
				data, err := os.ReadFile(p)
				if err != nil {
					return err
				}
				if err := write(p, string(data[:len(data)/2])); err != nil {
					return err
				}
			}
			return nil
		}, []string{"--seed", "6"}},
	} {
		if s.do != nil {
			if err := s.do(); err != nil {
				return err
			}
		}
		if out, err = step(s.name, s.args...); err != nil {
			return err
		}
		switch {
		case first == "":
			first = out
		case s.name == "repeated":
			seen[len(seen)-1] += map[bool]string{true: ", the same report", false: ", another report"}[out == first]
		}
		if s.name == "helper edited" || s.name == "oracle file edited" {
			first = out
		}
	}
	seen = append(seen, fmt.Sprintf("copies left: %d", copies))
	r.Observe("runs", seen)
	return nil
}

var cliCache = goracle.Property[int, []string]{
	ID: "bug-search.cli.cache",
	Law: goracle.Law{Name: "cache",
		Statement: "For every prefix command, a repeated run comes whole from the cache with the same report, a changed oracle file or file beside it (a helper an oracle file uses), setting or seed, or a snapshot built again, runs again, and a run stopped by the time limit is never kept, every run of a command runs the oracle files as the command read them when it began, and leaves no copy of them behind, and a record that a crash left torn runs again.",
		Authority: "prefix.go Prefix (the oracle files copied once when it begins, the copy removed) and cachedRuns, oracle.go cacheKey, seal.go (a new seal for each finished build). docs/bug-search.md, prefix.",
		Limits:    "One repo, one usable bug, an oracle that finds nothing. go is a stand-in for go test only. Runs compared as none or some."},
	Owns:   []string{"cli.go#prefixCommand", "prefix.go#Prefix", "prefix.go#prefixRun.cachedRuns"},
	Cases:  []goracle.Case[int]{{Name: "a prefix command repeated and varied", History: 0, Enters: []string{"one scenario"}}},
	States: []string{"one scenario"},
	Model: func(int) goracle.Trace[[]string] {
		return goracle.Trace[[]string]{{Checkpoint: "runs", Value: cliCacheSteps}}
	},
	Driver: cliCacheDriver,
	Calibrations: []goracle.Calibration[int, []string]{{Name: "a timed-out run kept", Case: "a prefix command repeated and varied", Law: "cache", Corrupt: func(tr goracle.Trace[[]string]) goracle.Trace[[]string] {
		tr[0].Value = append([]string{}, tr[0].Value...)
		tr[0].Value[9] = "the same command again: none"
		return tr
	}}},
}

func TestCliCache(t *testing.T) { cliCache.Run(t) }

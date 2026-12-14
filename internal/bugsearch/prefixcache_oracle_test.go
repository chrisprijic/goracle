// This oracle owns how a prefix run's records are read and kept: the go test
// -json stream runPackage reads, the cache key of a run record and which
// records are kept, and the framework id. It owns gotest.go#runPackage,
// oracle.go#cacheKey, gotest.go#RunRecord.cacheable, prefix.go#cachedRuns and
// oracle.go#frameworkID.
//
//	runPackage(stream "t0 pass\n t1 fai")          // → tests [t0 passed], not reported
//	cacheKey(job, files, 60, seal, fw) twice        // → the same key, and another for any one changed input
//	cachedRuns(a run stopped by the time limit)     // → no record kept, run again next time
//	frameworkID(fw), frameworkID(fw + README edit)  // → the same id
//
// The laws. For every go test -json stream a package run leaves, its tests
// and the package's end are those of its whole lines, and a last line cut
// short (the run was stopped while go test wrote it) is left out (records).
// For every two runs, they share a cache key exactly when they have the same
// oracle folder files and contents, runner settings, snapshot build, version
// (the tree as built: its commit and its build's folder), framework, and
// exploration seed or replayed failure, and a run stopped by the time limit,
// a run whose go test ended without a report, and a run whose record holds
// an error outside any test are never cached (cache). For every two installs
// of the framework the runs load, their framework ids agree exactly when the
// go version, the framework's go.mod, and the paths and contents of the
// framework packages' Go files agree (framework).
//
// go is a stand-in on PATH for go test only: it writes a prepared stream,
// and passes every other command to the real go.
//
// Limits: up to four test lines and the end line. Two files at most, one
// changed input at a time. The framework is a small module with a subpackage
// its root imports, edited one file at a time, the go version held.
package bugsearch

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle"
)

// fakeGo puts a go on PATH that runs script for go test and the real go otherwise.
// It logs each go test call (its arguments and ORACLE_ variables) to log.
func fakeGo(dir, script string) (log string, restore func(), err error) {
	real, err := exec.LookPath("go")
	if err != nil {
		return "", nil, err
	}
	bin, log := filepath.Join(dir, "fakego"), filepath.Join(dir, "go.log")
	// Each call's entry is one write, so concurrent calls do not interleave.
	body := fmt.Sprintf("#!/bin/sh\n[ \"$1\" = test ] || exec %q \"$@\"\nrec=go; for a in \"$@\"; do rec=\"$rec $a\"; done\nrec=\"$rec\n$(env | grep '^ORACLE_' | grep -v '^ORACLE_EVIDENCE_DIR=' | sort)\"\nprintf '%%s\\n' \"$rec\" >> %q\n%s\n", real, log, script)
	if err := errorsJoin(os.MkdirAll(bin, 0o755), os.WriteFile(filepath.Join(bin, "go"), []byte(body), 0o755)); err != nil {
		return "", nil, err
	}
	old := os.Getenv("PATH")
	os.Setenv("PATH", bin+string(os.PathListSeparator)+old)
	return log, func() { os.Setenv("PATH", old) }, nil
}

// ---------- records ----------

type recordsH struct {
	Tests []bool // failed
	End   bool
	Cut   int // 0: whole; otherwise the last line is cut after 1 + (Cut-1) % (len-1) bytes
}

func recordsLine(i int, failed bool) string {
	return fmt.Sprintf(`{"Action":%q,"Package":"m/r","Test":"TestR/t%d"}`, map[bool]string{false: "pass", true: "fail"}[failed], i)
}

func recordsText(h recordsH) string {
	var lines []string
	failed := false
	for i, f := range h.Tests {
		lines = append(lines, recordsLine(i, f))
		failed = failed || f
	}
	end := fmt.Sprintf(`{"Action":%q,"Package":"m/r"}`, map[bool]string{false: "pass", true: "fail"}[failed])
	text := strings.Join(append(lines, ""), "\n")
	if h.Cut == 0 {
		if h.End {
			text += end + "\n"
		}
		return text
	}
	next := recordsLine(len(h.Tests), false)
	if h.End {
		next = end
	}
	return text + next[:1+(h.Cut-1)%(len(next)-1)]
}

type recordsSeen struct {
	Tests    []string
	Reported bool
}

func recordsModel(h recordsH) goracle.Trace[recordsSeen] {
	s := recordsSeen{Reported: h.End && h.Cut == 0}
	for i, f := range h.Tests {
		s.Tests = append(s.Tests, fmt.Sprintf("TestR/t%d=%s", i, map[bool]string{false: "passed", true: "failed"}[f]))
	}
	return goracle.Trace[recordsSeen]{{Checkpoint: "records", Value: s}}
}

func recordsDriver(h recordsH, r *goracle.Recorder[recordsSeen]) error {
	if h.Cut != 0 {
		r.Reach("a last line cut short")
	}
	dir, err := os.MkdirTemp("", "records-")
	if err != nil {
		return err
	}
	defer removeTree(dir)
	stream, ev := filepath.Join(dir, "stream"), filepath.Join(dir, "ev")
	if err := errorsJoin(os.WriteFile(stream, []byte(recordsText(h)), 0o644), os.MkdirAll(ev, 0o755)); err != nil {
		return err
	}
	_, restore, err := fakeGo(dir, fmt.Sprintf("cat %q", stream))
	if err != nil {
		return err
	}
	defer restore()
	rec := OracleRun{TestLimit: 10 * time.Second}.runPackage(OracleJob{}, dir, "./r", filepath.Join(dir, "go.work"), ev)
	s := recordsSeen{Reported: rec.Reported}
	for _, t := range rec.Tests {
		s.Tests = append(s.Tests, t.Name+"="+string(t.State))
	}
	r.Observe("records", s)
	return nil
}

var prefixRecords = goracle.Property[recordsH, recordsSeen]{
	ID: "bug-search.prefix.records",
	Law: goracle.Law{Name: "records",
		Statement: "For every go test -json stream a package run leaves, its tests and the package's end are those of its whole lines, and a last line cut short (the run was stopped while go test wrote it) is left out.",
		Authority: "gotest.go runPackage (each stdout line read as one event) and packageRecord. The runner law (bug-search.prefix.runner): a job whose tests all ended keeps its result.",
		Limits:    "Up to four test lines and the end line, the end last. The line cut short is the one written last (a test's, or the end's). go is a stand-in that writes the stream."},
	Owns: []string{"gotest.go#OracleRun.runPackage", "gotest.go#packageRecord"},
	Generate: func(t *goracle.Tape) recordsH {
		h := recordsH{End: t.Bool()}
		for range t.Intn(5) {
			h.Tests = append(h.Tests, t.Bool())
		}
		if t.Bool() {
			h.Cut = 1 + t.Intn(400)
		}
		return h
	},
	Runs: 12, Seeds: []uint64{20261201},
	States: []string{"a last line cut short"},
	Constructed: []goracle.Construction[recordsH]{{Name: "a last line cut short", Enters: []string{"a last line cut short"}, Build: func(g recordsH) recordsH {
		g.End, g.Cut = false, 17
		return g
	}}},
	Model: recordsModel, Driver: recordsDriver,
	Calibrations: []goracle.Calibration[recordsH, recordsSeen]{{Name: "a cut line read as a test", Case: "a last line cut short", Law: "records", Corrupt: func(tr goracle.Trace[recordsSeen]) goracle.Trace[recordsSeen] {
		tr[0].Value.Tests = append(slices.Clone(tr[0].Value.Tests), "TestR/cut=passed")
		return tr
	}}},
}

// ---------- cache ----------

var cacheChanges = []string{"nothing", "the job's id", "a file's content", "a file's path", "a file added", "the test limit", "the seal", "the framework", "the tree's commit", "the tree's build folder", "the seed", "the replayed failure", "the package", "the test"}

type cacheH struct {
	Change, Seed int
	Run          int // for a run: -1 none, else an index of cacheRunKinds
}

var cacheRunKinds = []string{"a run that ended", "a run stopped by the time limit", "a run with no report", "a run with an error outside any test", "a torn record"}

func cacheKeyOf(change, seed int) string {
	files := [][2]string{{"q/q_oracle_test.go", "package q"}}
	job := OracleJob{ID: "explore 0", Tree: "/c/trees/alpha-1234abcd/" + strings.Repeat("a", 40), Env: exploreEnv(uint64(seed))}
	limit, seal, fw := 60.0, "seal", "fw"
	switch cacheChanges[change] {
	case "the job's id":
		job.ID = "explore 9"
	case "a file's content":
		files[0][1] += " "
	case "a file's path":
		files[0][0] = "q/r_oracle_test.go"
	case "a file added":
		files = append(files, [2]string{"q/helper_test.go", "package q"})
	case "the test limit":
		limit = 61
	case "the seal":
		seal = "seal2"
	case "the framework":
		fw = "fw2"
	case "the tree's commit":
		job.Tree = "/c/trees/alpha-1234abcd/" + strings.Repeat("b", 40)
	case "the tree's build folder":
		job.Tree = "/c/trees/alpha-5678abcd/" + strings.Repeat("a", 40)
	case "the seed":
		job.Env = exploreEnv(uint64(seed) + 1)
	case "the replayed failure":
		job.Env = map[string]string{"ORACLE_REPLAY": "tok"}
	case "the package":
		job.Package = "./q"
	case "the test":
		job.Test = "^TestQ$"
	}
	return cacheKey(job, files, limit, seal, fw)
}

type runCacheSeen struct{ SameKey, Kept bool }

func runCacheModel(h cacheH) goracle.Trace[runCacheSeen] {
	c := cacheChanges[h.Change]
	tr := goracle.Trace[runCacheSeen]{{Checkpoint: "key", Value: runCacheSeen{SameKey: c == "nothing" || c == "the job's id"}}}
	if h.Run >= 0 {
		tr = append(tr, goracle.Observation[runCacheSeen]{Checkpoint: "kept", Value: runCacheSeen{Kept: h.Run == 0 || h.Run == 4}})
	}
	return tr
}

// cacheStreams: what go test writes for each run kind; a test that never ends is stopped by the limit.
var cacheStreams = []string{
	`echo '{"Action":"pass","Package":"m/q","Test":"TestQ"}'; echo '{"Action":"pass","Package":"m/q"}'`,
	`echo '{"Action":"run","Package":"m/q","Test":"TestQ"}'; exec sleep 30`,
	`echo '{"Action":"pass","Package":"m/q","Test":"TestQ"}'; exit 2`,
	`echo '{"Action":"pass","Package":"m/q","Test":"TestQ"}'; echo '{"Action":"output","Package":"m/q","Output":"panic: outside\n"}'; echo '{"Action":"fail","Package":"m/q"}'; exit 1`,
	`echo '{"Action":"pass","Package":"m/q","Test":"TestQ"}'; echo '{"Action":"pass","Package":"m/q"}'`,
}

func runCacheDriver(h cacheH, r *goracle.Recorder[runCacheSeen]) error {
	r.Reach(cacheChanges[h.Change])
	r.Observe("key", runCacheSeen{SameKey: cacheKeyOf(0, h.Seed) == cacheKeyOf(h.Change, h.Seed)})
	if h.Run < 0 {
		return nil
	}
	r.Reach(cacheRunKinds[h.Run])
	dir, err := os.MkdirTemp("", "cache-")
	if err != nil {
		return err
	}
	defer removeTree(dir)
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return err
	}
	fw, tree, oracle := filepath.Join(dir, "fw"), filepath.Join(dir, "tree"), filepath.Join(dir, "oracle")
	if err := errorsJoin(os.MkdirAll(fw, 0o755), os.MkdirAll(tree, 0o755), os.MkdirAll(filepath.Join(oracle, "q"), 0o755)); err != nil {
		return err
	}
	if err := errorsJoin(os.WriteFile(filepath.Join(fw, "go.mod"), []byte("module example.com/fw\n\ngo 1.23\n"), 0o644),
		os.WriteFile(filepath.Join(oracle, "q", "q_oracle_test.go"), []byte("package q\n"), 0o644)); err != nil {
		return err
	}
	log, restore, err := fakeGo(dir, cacheStreams[h.Run])
	if err != nil {
		return err
	}
	defer restore()
	p := prefixRun{PrefixOptions: PrefixOptions{Repo: &Repo{Manifest: Manifest{Name: "alpha"}}, OracleRoot: oracle,
		OracleFiles: []string{"q/q_oracle_test.go"}, StagedFiles: []string{"q/q_oracle_test.go"}, TestLimit: 300 * time.Millisecond,
		CacheRoot: filepath.Join(dir, "prefix"), Framework: fw}, seal: "seal", framework: "fw", files: [][2]string{{"q/q_oracle_test.go", "package q\n"}}}
	job := OracleJob{ID: "explore 0", Tree: tree, Env: exploreEnv(uint64(h.Seed))}
	if cacheRunKinds[h.Run] == "a torn record" {
		key := filepath.Join(p.CacheRoot, "alpha", "runs", cacheKey(job, p.files, p.TestLimit.Seconds(), p.seal, p.framework)+".json")
		if err := errorsJoin(os.MkdirAll(filepath.Dir(key), 0o755), os.WriteFile(key, []byte(`{"timedOut":false,"rep`), 0o644)); err != nil {
			return err
		}
	}
	for range 2 {
		if _, err := p.cachedRuns([]OracleJob{job}); err != nil {
			return err
		}
	}
	// Kept: the second run came from the cache, so go test ran once (or, for a torn record, once in all).
	data, _ := os.ReadFile(log)
	r.Observe("kept", runCacheSeen{Kept: strings.Count(string(data), "go test") == 1})
	return nil
}

var prefixCache = goracle.Property[cacheH, runCacheSeen]{
	ID: "bug-search.prefix.cache",
	Law: goracle.Law{Name: "cache",
		Statement: "For every two runs, they share a cache key exactly when they have the same oracle folder files and contents, runner settings, snapshot build, version (the tree as built: its commit and its build's folder), framework, and exploration seed or replayed failure, and a run stopped by the time limit, a run whose go test ended without a report, and a run whose record holds an error outside any test are never cached.",
		Authority: "oracle.go cacheKey, gotest.go RunRecord.cacheable, prefix.go cachedRuns (a torn record is no record). Upstream decision: cache run records by their inputs.",
		Limits:    "Two files at most, one changed input at a time. The framework is given as its id (the framework law judges the id). Runs are one job twice, with go a stand-in."},
	Owns: []string{"oracle.go#cacheKey", "gotest.go#RunRecord.cacheable", "prefix.go#prefixRun.cachedRuns"},
	Cases: func() []goracle.Case[cacheH] {
		var cs []goracle.Case[cacheH]
		for i, k := range cacheRunKinds {
			cs = append(cs, goracle.Case[cacheH]{Name: k, History: cacheH{Change: 0, Seed: 7, Run: i}, Enters: []string{k}})
		}
		return cs
	}(),
	Generate: func(t *goracle.Tape) cacheH {
		return cacheH{Change: t.Intn(len(cacheChanges)), Seed: t.Intn(1 << 20), Run: -1}
	},
	Runs: 100, Seeds: []uint64{20261201},
	Measured: slices.Concat(cacheChanges, cacheRunKinds),
	Model:    runCacheModel, Driver: runCacheDriver,
	Calibrations: []goracle.Calibration[cacheH, runCacheSeen]{{Name: "a timed-out run kept", Case: "a run stopped by the time limit", Law: "cache", Corrupt: func(tr goracle.Trace[runCacheSeen]) goracle.Trace[runCacheSeen] {
		tr[1].Value.Kept = true
		return tr
	}}},
}

// ---------- framework ----------

var fwChanges = []string{"nothing", "go.mod", "a root Go file", "a subpackage Go file", "a subpackage file renamed", "a subpackage file added", "the README", "a test file"}

func fwWrite(dir string, change int) error {
	files := map[string]string{
		"go.mod":        "module example.com/fw\n\ngo 1.23\n",
		"fw.go":         "package fw\n\nimport _ \"example.com/fw/sub\"\n",
		"sub/sub.go":    "package sub\n\nconst A = 1\n",
		"README.md":     "# fw\n",
		"fw_test.go":    "package fw\n",
		"other/note.go": "package other\n",
	}
	switch fwChanges[change] {
	case "go.mod":
		files["go.mod"] += "\n// edited\n"
	case "a root Go file":
		files["fw.go"] += "\nconst B = 2\n"
	case "a subpackage Go file":
		files["sub/sub.go"] += "\nconst C = 3\n"
	case "a subpackage file renamed":
		files["sub/sub2.go"] = files["sub/sub.go"]
		delete(files, "sub/sub.go")
	case "a subpackage file added":
		files["sub/more.go"] = "package sub\n"
	case "the README":
		files["README.md"] += "more\n"
	case "a test file":
		files["fw_test.go"] += "\nconst T = 1\n"
	}
	for name, text := range files {
		if err := errorsJoin(os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755), os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644)); err != nil {
			return err
		}
	}
	return nil
}

func fwDriver(change int, r *goracle.Recorder[bool]) error {
	r.Reach(fwChanges[change])
	dir, err := os.MkdirTemp("", "fw-")
	if err != nil {
		return err
	}
	defer removeTree(dir)
	// FrameworkDir hands frameworkID a resolved folder.
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return err
	}
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if err := errorsJoin(fwWrite(a, 0), fwWrite(b, change)); err != nil {
		return err
	}
	idA, err := frameworkID(a)
	if err != nil {
		return err
	}
	idB, err := frameworkID(b)
	if err != nil {
		return err
	}
	r.Observe("same id", idA == idB)
	return nil
}

var prefixFramework = goracle.Property[int, bool]{
	ID: "bug-search.prefix.framework",
	Law: goracle.Law{Name: "framework",
		Statement: "For every two installs of the framework the runs load, their framework ids agree exactly when the go version, the framework's go.mod, and the paths and contents of the framework packages' Go files agree.",
		Authority: "oracle.go frameworkID (the go version, go.mod, and every source file of the framework packages an oracle file imports). Upstream: vitest's, fast-check's and @tanstack/oracles' versions and its dist files.",
		Limits:    "One changed input at a time on a small module whose root imports a subpackage, in resolved folders as FrameworkDir gives them. The go version is held. A README and a test file are not part of what runs."},
	Owns: []string{"oracle.go#frameworkID"},
	Cases: func() []goracle.Case[int] {
		var cs []goracle.Case[int]
		for i, c := range fwChanges {
			cs = append(cs, goracle.Case[int]{Name: c, History: i, Enters: []string{c}})
		}
		return cs
	}(),
	States: fwChanges,
	Model: func(c int) goracle.Trace[bool] {
		same := fwChanges[c] == "nothing" || fwChanges[c] == "the README" || fwChanges[c] == "a test file"
		return goracle.Trace[bool]{{Checkpoint: "same id", Value: same}}
	},
	Driver: fwDriver,
	Calibrations: []goracle.Calibration[int, bool]{{Name: "a renamed file keeps the id", Case: "a subpackage file renamed", Law: "framework", Corrupt: func(tr goracle.Trace[bool]) goracle.Trace[bool] {
		tr[0].Value = true
		return tr
	}}},
}

func TestPrefixRecords(t *testing.T)   { prefixRecords.Run(t) }
func TestPrefixCache(t *testing.T)     { prefixCache.Run(t) }
func TestPrefixFramework(t *testing.T) { prefixFramework.Run(t) }

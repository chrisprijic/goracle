package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/internal/evidence"
)

func TestCompiledCommand(t *testing.T) {
	t.Parallel()
	temp, bin := t.TempDir(), command(t)
	pkg := "../../testdata/threshold"
	source := filepath.Join(pkg, "threshold.go")
	read := func() string {
		data, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	original := read()
	for mode, want := range map[string]outcome{
		"strong": "killed", "weak": "not-judged", "blind": "not-infected",
		"crash": "crashed", "once": "killed", "file": "killed",
		"sibling": "killed", "random": "random-only-kill", "broken": "blocked",
		"label": "not-judged", "outside": "blocked", "setup": "killed",
	} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(temp, mode)
			cmd := exec.Command(bin, "gaps", "--package", pkg, "--source", "threshold.go", "--out", dir)
			if mode == "weak" {
				cmd.Args = append(cmd.Args, "--ordinary")
			}
			cmd.Env = append(os.Environ(), "GORACLE_GAPS_CACHE="+filepath.Join(temp, "cache"), "ORACLES_FIXTURE="+mode, "ORACLES_MARKER="+filepath.Join(temp, mode+".marker"))
			if mode == "strong" {
				cmd.Env = append(cmd.Env, "GOFLAGS=-cover=true")
			}
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			if read() != original {
				t.Fatal("altered source")
			}
			data, err := os.ReadFile(filepath.Join(dir, "results.json"))
			if err != nil {
				t.Fatal(err)
			}
			var got report
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			other := outcome("uncovered")
			if mode == "file" {
				other = "unreached"
			}
			var found []result
			for _, v := range got.Results {
				if v.Original == ">" && v.Replacement == ">=" {
					found = append(found, v)
				}
			}
			if len(found) != 2 || found[0].category() != want || found[1].category() != other {
				var got []outcome
				for _, v := range found {
					got = append(got, v.category())
				}
				t.Fatalf("want %s and %s, got %v in %s", want, other, got, data)
			}
			if mode == "weak" && !slices.Contains(found[0].Ordinary, "TestOrdinary") {
				t.Fatalf("no ordinary catches: %+v", found[0])
			}
			if (mode == "sibling" || mode == "broken" || mode == "label" || mode == "outside" || mode == "setup") != got.Provisional || mode == "setup" && got.Excluded["TestAllowed/setup"] == "" {
				t.Errorf("provisional=%t, excluded %v", got.Provisional, got.Excluded)
			}
			// Its replay line names the file that declares the test, not the
			// one that calls Run.
			if mode == "setup" && !slices.ContainsFunc(got.Baseline, func(rec evidence.Record) bool {
				return rec.Test == "TestAllowed/setup" && rec.File == "testdata/threshold/threshold_test.go"
			}) {
				t.Errorf("baseline %+v", got.Baseline)
			}
			if want == "killed" && found[0].Law != "strict" {
				t.Fatalf("wrong law: %s", data)
			}
			// The report shows the failure with what replays it. The labels
			// differ on Windows, the variables do not.
			summary, err := os.ReadFile(filepath.Join(dir, "summary.md"))
			lines := map[outcome][]string{"killed": {"GORACLE_REPLAY="}, "random-only-kill": {"\nCounterexample: 0\n", "GORACLE_PATH=0", "GORACLE_REPLAY="}, "not-judged": {"\nChanged observations in TestAllowed/"}}[want]
			for _, line := range lines {
				if !strings.Contains(string(summary), line) {
					t.Errorf("the report lacks %q: %v\n%s", line, err, summary)
				}
			}
		})
	}
}

func TestPersistentReports(t *testing.T) {
	t.Parallel()
	temp := t.TempDir()
	env := []string{"GORACLE_GAPS_CACHE=" + filepath.Join(temp, "cache"), "ORACLES_FIXTURE=strong"}
	pkg := "../../testdata/threshold"
	check := func(name string, flags ...string) report {
		t.Helper()
		dir := filepath.Join(temp, name)
		args := append([]string{"gaps", "--package", pkg, "--source", "threshold.go", "--out", dir}, flags...)
		if code, out := cli(t, env, args...); code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, out)
		}
		data, err := os.ReadFile(filepath.Join(dir, "results.json"))
		if err != nil {
			t.Fatal(err)
		}
		var got report
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	cold := check("cold")
	if !slices.ContainsFunc(cold.Results, func(m result) bool { return m.Outcome == "killed" }) || cold.Evidence.Computed == 0 {
		t.Fatalf("expected judgments: %+v", cold)
	}
	t.Cleanup(func() {
		if code, out := cli(t, env, "gaps", "--package", pkg, "--stop-daemon"); code != 0 {
			t.Errorf("stop: exit %d: %s", code, out)
		}
	})
	warm := check("warm", "--daemon")
	if warm.Evidence.Reused == 0 || digest(cold.Results) != digest(warm.Results) {
		t.Errorf("daemon %v vs cold %v", warm.Evidence, cold.Evidence)
	}
	audit := check("audit", "--audit-reuse", "1")
	if audit.Evidence.Audited == 0 || len(audit.Evidence.Differed) > 0 {
		t.Fatalf("audit: %+v", audit.Evidence)
	}
	fresh := check("fresh", "--no-store", "--pool", "forks")
	if fresh.Evidence.Reused != 0 || digest(fresh.Results) != digest(cold.Results) {
		t.Error("fresh and stored results differ")
	}
	dir := filepath.Join(temp, "faults")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	body := `[
 {"id":"ties","find":"n > 0","replace":"n >= 0","source":"threshold.go","author":"test","intent":"accept zero"},
 {"id":"stale","find":"no such code","replace":"true","source":"threshold.go","author":"test","intent":"stale"},
 {"id":"mistyped","find":"n > 0","replace":"3","source":"threshold.go","author":"test","intent":"invalid"},
 {"id":"stall","find":"n > 0","replace":"func()bool{select{}}()","source":"threshold.go","author":"test","intent":"deadlock"},
 {"id":"spin","find":"func Allowed(n int) bool   { return n > 0 }","replace":"import _ \"hash/adler32\"\n\nfunc Allowed(n int) bool { for {} }","source":"threshold.go","author":"test","intent":"spin"}
 ]`
	if err := os.WriteFile(filepath.Join(dir, "changes.json"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	// With cgo linked, the runtime can wait for a callback instead of reporting the deadlock.
	env = append(env, "CGO_ENABLED=0")
	// An authored copy is instrumented, though it imports a package that
	// the package does not, so a spin is cut by its work limit, not by the
	// per-test limit (check.mjs:3600-3645).
	authored := check("authored", "--mutants", dir, "--only", "authored:ties,authored:stale,authored:mistyped,authored:stall,authored:spin", "--test-timeout", "5000")
	want := map[string]outcome{"authored:ties": "killed", "authored:stale": "does-not-apply", "authored:mistyped": "setup-error", "authored:stall": "killed", "authored:spin": "killed"}
	for _, row := range authored.Results {
		if row.Outcome != want[row.ID] || row.ID == "authored:stall" && row.Law != "no progress" || row.ID == "authored:spin" && row.Law != "bounded work" {
			t.Errorf("authored: %+v", row)
		}
		delete(want, row.ID)
	}
	if len(want) > 0 {
		t.Errorf("missing %v", want)
	}
	// The test log, as the busy line, names the authored mutant that runs.
	if log, err := os.ReadFile(filepath.Join(temp, "authored", "test-output.log")); err != nil || !strings.Contains(string(log), "\n=== authored:ties ^") {
		t.Errorf("no run of authored:ties in the test log: %v", err)
	}
	// An edit that imports a package the package does not is never stored,
	// since the fingerprint does not cover what it imports.
	if again := check("authored again", "--mutants", dir, "--only", "authored:ties,authored:spin", "--test-timeout", "5000"); again.Evidence.Reused != 1 || again.Evidence.Computed != 1 {
		t.Errorf("reuse of authored mutants: %+v", again.Evidence)
	}
	repeat := check("again", "--mutants", dir, "--gaps-of", filepath.Join(temp, "authored"))
	if len(repeat.Results) != 2 || len(repeat.Options.Only) == 0 {
		t.Fatalf("gap selection: %+v", repeat.Results)
	}
}

func TestOffDriverFailures(t *testing.T) {
	t.Parallel()
	temp := t.TempDir()
	cache := "GORACLE_GAPS_CACHE=" + filepath.Join(temp, "cache")
	fixture := ""
	gaps := func(name string, flags ...string) (int, string, report) {
		t.Helper()
		dir := filepath.Join(temp, name)
		var r report
		code, output := cli(t, []string{cache, "WORKER_FIXTURE=" + fixture}, append([]string{"gaps", "--package", "../../testdata/worker", "--source", "worker.go", "--out", dir}, flags...)...)
		if b, err := os.ReadFile(filepath.Join(dir, "results.json")); err == nil {
			if err := json.Unmarshal(b, &r); err != nil {
				t.Fatal(err)
			}
		}
		return code, output, r
	}
	row := func(r report, function, from string) result {
		t.Helper()
		var found []result
		for _, v := range r.Results {
			if v.Function == function && v.Original == from {
				found = append(found, v)
			}
		}
		if len(found) != 1 {
			t.Fatalf("want one %q mutant in %s, got %d", from, function, len(found))
		}
		return found[0]
	}
	show := func(v result) string {
		return fmt.Sprintf("%s %s %q by %q: %s", v.Outcome, v.Class, v.Law, v.Test, v.Detail)
	}
	_, _, cold := gaps("cold")
	if v := row(cold, "Drain", "--"); v.Outcome != "killed" || v.Law != "bounded work" || !strings.HasPrefix(v.Test, "TestDrain/") {
		t.Errorf("work limit passed off the driver goroutine: %s", show(v))
	}
	if v := row(cold, "Total", "<"); v.Outcome != "crashed" || !strings.HasPrefix(v.Test, "TestTotal/") || !strings.Contains(v.Detail, "index out of range") {
		t.Errorf("panic off the driver goroutine: %s", show(v))
	}
	if _, _, warm := gaps("warm"); warm.Evidence.Reused == 0 {
		t.Errorf("a crashed copy stopped reuse for every mutant: %+v", warm.Evidence)
	}
	fixture = "spawn"
	_, _, clocked := gaps("spawn", "--no-store")
	if v := row(clocked, "Drain", "--"); v.Outcome != "survived" || v.Class != "indeterminate" || v.Law != "bounded work" {
		t.Errorf("work limit passed in clocked code: %s", show(v))
	}
	// A unit that leaves a goroutine running turns off work limits for
	// the rest of its process, which the summary says once, naming the
	// unit. An opaque call in a unit's own code, as Spawn makes, prints
	// nothing of it.
	fixture = "leak"
	gaps("leak", "--no-store", "--only", "worker.go:5:14")
	for mode, want := range map[string]int{"spawn": 0, "leak": 1} {
		summary, _ := os.ReadFile(filepath.Join(temp, mode, "summary.md"))
		n := strings.Count(string(summary), "`TestTotal/total/pair` left a goroutine running")
		if n != want || want > 0 && !strings.Contains(string(summary), "CloseIdleConnections") {
			t.Errorf("%s: the summary names the leaking unit %d times, want %d\n%s", mode, n, want, summary)
		}
	}
	fixture = "broken"
	if code, output, _ := gaps("broken", "--no-store"); code != 2 || !strings.Contains(output, "\nrefused: incomplete baseline (crashed)") || !strings.Contains(output, "\nfix: ") || !strings.HasSuffix(output, filepath.Join(temp, "broken", "summary.md")+"\n") {
		t.Errorf("a crashed baseline must refuse the check with a fix and a report, got %d: %s", code, output)
	}
}

// A law broken or a work limit passed before a hang or an exit kills the
// mutant, though the unit never ends.
func TestVerdictOutlivesTheUnit(t *testing.T) {
	t.Parallel()
	for end, law := range map[string]string{"hang": "next", "exit": "next", "cut hang": "bounded work", "cut exit": "bounded work"} {
		dir := filepath.Join(t.TempDir(), "out")
		code, output := cli(t, []string{"EARLY_END=" + end}, "gaps", "--no-store", "--package", "../../testdata/early", "--source", "early.go", "--test-timeout", "5000", "--out", dir)
		if code != 0 {
			t.Fatalf("%s: %d: %s", end, code, output)
		}
		b, err := os.ReadFile(filepath.Join(dir, "results.json"))
		if err != nil {
			t.Fatal(err)
		}
		var r report
		if err := json.Unmarshal(b, &r); err != nil {
			t.Fatal(err)
		}
		if len(r.Results) == 0 {
			t.Fatalf("%s: no mutants: %s", end, output)
		}
		for _, v := range r.Results {
			if v.Outcome != "killed" || v.Law != law {
				t.Errorf("%s: %s %q: %s", end, v.Outcome, v.Law, v.Detail)
			}
		}
	}
}

// A custom unit's failure counts on the route it was found on, whatever
// route the unit registers after it. A failure kept before the runner
// panics or ends the process still kills, and a fault unit never does.
func TestCustomCredit(t *testing.T) {
	t.Parallel()
	changes := t.TempDir()
	body := `[
 {"id":"wrong","find":"return n","replace":"return n + 1","source":"foreign.go","author":"test","intent":"leave one"},
 {"id":"spin","find":"n--","replace":"n++","source":"foreign.go","author":"test","intent":"never end"}
 ]`
	if err := os.WriteFile(filepath.Join(changes, "changes.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ steps, wrong, spin string }{
		{"fixed", "killed drains", "killed bounded work"},
		{"random", "random-only-kill drains", "random-only-kill bounded work"},
		{"reduce", "killed drains", ""},
		{"panic", "killed drains", "killed bounded work"},
		{"fault", "framework-error", "framework-error"},
	} {
		only := "authored:wrong,authored:spin"
		if tc.spin == "" {
			only = "authored:wrong"
		}
		dir := filepath.Join(t.TempDir(), "out")
		code, output := cli(t, []string{"FOREIGN=" + tc.steps}, "gaps", "--no-store", "--package", "../../testdata/foreign", "--source", "foreign.go", "--mutants", changes, "--only", only, "--test-timeout", "5000", "--out", dir)
		if code != 0 {
			t.Fatalf("%s: %d: %s", tc.steps, code, output)
		}
		b, err := os.ReadFile(filepath.Join(dir, "results.json"))
		if err != nil {
			t.Fatal(err)
		}
		var r report
		if err := json.Unmarshal(b, &r); err != nil {
			t.Fatal(err)
		}
		want := map[string]string{"authored:wrong": tc.wrong, "authored:spin": tc.spin}
		if tc.spin == "" {
			delete(want, "authored:spin")
		}
		for _, v := range r.Results {
			if got := strings.TrimSpace(string(v.Outcome) + " " + v.Law); got != want[v.ID] {
				t.Errorf("%s: %s is %q, want %q: %s", tc.steps, v.ID, got, want[v.ID], v.Detail)
			}
			delete(want, v.ID)
		}
		if len(want) > 0 {
			t.Errorf("%s: no result for %v: %s", tc.steps, want, output)
		}
	}
}

// A mutant runs the units that reached it. TestStep reads state that
// TestPrime sets, so its chunk fails with no mutant active too, the kill
// does not stand, and a whole run decides: every test of the owners' files
// when those alone reproduce the baseline, and every test otherwise.
// TestAllowed reads that state only once a mutant makes Allowed(0) true, so
// its chunk passes alone and the kill stands. A check that names its mutants
// runs every test of their owners' files, and no other file's, in the
// baseline, and a check of some files runs the owners of their code:
// TestLimit, which owns limit.go, runs only for limit.go.
func TestMutantRunKeepsTheBaseline(t *testing.T) {
	var dir string
	check := func(flags ...string) report {
		t.Helper()
		dir = filepath.Join(t.TempDir(), "out")
		var output strings.Builder
		if code := runGaps(append([]string{"--no-store", "--package", "../../testdata/state", "--out", dir}, flags...), &output, &output); code != 0 {
			t.Fatalf("%d: %s", code, output.String())
		}
		b, err := os.ReadFile(filepath.Join(dir, "results.json"))
		if err != nil {
			t.Fatal(err)
		}
		var r report
		if err := json.Unmarshal(b, &r); err != nil {
			t.Fatal(err)
		}
		if len(r.Results) == 0 {
			t.Fatalf("no mutants: %s", output.String())
		}
		return r
	}
	r := check("--source", "state.go", "--only", "state.go:3:37")
	ran := map[string]bool{}
	for _, rec := range r.Baseline {
		root, _, _ := strings.Cut(rec.Test, "/")
		ran[root] = true
	}
	if len(r.Results) != 1 || r.Results[0].Outcome != "killed" || r.Results[0].Test != "TestAllowed/allowed/zero" || !maps.Equal(ran, map[string]bool{"TestAllowed": true, "TestPrime": true}) {
		t.Errorf("alone: ran %v: %+v", ran, r.Results)
	}
	// An authored edit reaches the test binary from a file that holds nothing
	// to instrument.
	edits := t.TempDir()
	if err := os.WriteFile(filepath.Join(edits, "edits.json"), []byte(`{"id":"limit","source":"limit.go","find":"5 // of","replace":"5 * 2 // of","author":"test","intent":"double it"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := check("--source", "limit.go", "--mutants", edits); len(r.Results) != 1 || r.Results[0].Outcome != "killed" {
		t.Errorf("an edit of a constant: %+v", r.Results)
	}
	r = check("--source", "state.go,step.go,twice.go")
	log, err := os.ReadFile(filepath.Join(dir, "test-output.log"))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range r.Results {
		runs := map[string][]string{
			"state.go": {"^TestAllowed$/^allowed$/^zero$"},
			"step.go":  {"^TestStep$/^step$/^zero$", "^(TestAllowed|TestPrime|TestStep|TestTwice)$"},
			"twice.go": {"^TestTwice$/^twice$/^one$"},
		}[v.File]
		if (v.Outcome == "killed") != (v.File == "twice.go" || v.ID == "state.go:3:37") {
			t.Errorf("%s %s is %s by %s: %s", v.ID, v.Replacement, v.Outcome, v.Test, v.Detail)
		}
		for _, filter := range runs {
			if run := "=== " + v.ID + " " + filter + "\n"; !strings.Contains(string(log), run) {
				t.Errorf("no run %q", run)
			}
		}
	}
}

// An audit that disproves a stored result and cannot store its own fresh
// one removes the stored one, so the next check does not reuse it.
func TestAuditRemovesWhatItDisproves(t *testing.T) {
	t.Parallel()
	cache := []string{"GORACLE_GAPS_CACHE=" + filepath.Join(t.TempDir(), "cache")}
	stamp := "../../testdata/stale/stamp"
	gaps := func(odd int64, flags ...string) result {
		t.Helper()
		if err := os.Chtimes(stamp, time.Time{}, time.Unix(1_800_000_000+odd, 0)); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(t.TempDir(), "out")
		if code, output := cli(t, cache, append([]string{"gaps", "--package", "../../testdata/stale", "--source", "stale.go", "--only", "stale.go:3:37", "--out", dir}, flags...)...); code != 0 {
			t.Fatalf("%d: %s", code, output)
		}
		b, err := os.ReadFile(filepath.Join(dir, "results.json"))
		if err != nil {
			t.Fatal(err)
		}
		var r report
		if err := json.Unmarshal(b, &r); err != nil || len(r.Results) != 1 {
			t.Fatalf("%v: %s", err, b)
		}
		return r.Results[0]
	}
	if v := gaps(0); v.Outcome != "killed" {
		t.Fatalf("the strong owner did not kill: %+v", v)
	}
	if v := gaps(1, "--audit-reuse", "1"); v.Outcome != "survived" {
		t.Fatalf("the audit kept the stored result: %+v", v)
	}
	if v := gaps(1); v.Outcome != "survived" {
		t.Errorf("the check reused the result the audit disproved: %+v", v)
	}
}

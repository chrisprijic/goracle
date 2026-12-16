package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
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
	for mode, want := range map[string]string{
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
			other := "unowned"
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
				var got []string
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
			if want == "killed" && found[0].Law != "strict" {
				t.Fatalf("wrong law: %s", data)
			}
			// The report shows the failure with what replays it. The labels
			// differ on Windows, the variables do not.
			summary, err := os.ReadFile(filepath.Join(dir, "summary.md"))
			lines := map[string][]string{"killed": {"GORACLE_REPLAY="}, "random-only-kill": {"\nCounterexample: 0\n", "GORACLE_PATH=0", "GORACLE_REPLAY="}, "not-judged": {"\nChanged observations in TestAllowed/"}}[want]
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
	want := map[string]string{"authored:ties": "killed", "authored:stale": "does-not-apply", "authored:mistyped": "setup-error", "authored:stall": "killed", "authored:spin": "killed"}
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

func TestDeterministicWork(t *testing.T) {
	for _, bound := range []string{"", "1"} {
		t.Setenv("METER_BOUND", bound)
		dir := filepath.Join(t.TempDir(), "out")
		var output strings.Builder
		if code := runGaps([]string{"--no-store", "--package", "../../testdata/meter", "--source", "meter.go", "--out", dir}, &output, &output); code != 0 {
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
		var shortcut, spin, branch bool
		for _, v := range r.Results {
			switch {
			case v.Original == "==":
				shortcut = v.Class == "extra-work" && v.Work != nil && v.Work.After > v.Work.Before
				if bound != "" {
					shortcut = v.Outcome == "killed" && v.Law == "work bound"
				}
			case v.Original == "--":
				spin = v.Outcome == "killed" && v.Law == "bounded work"
			case v.Operator == "if-true":
				branch = v.Class == "branch-never-taken" && v.Wanted == "false"
			}
		}
		if !shortcut || !spin || !branch {
			t.Fatalf("bound=%q shortcut=%v spin=%v branch=%v\n%s", bound, shortcut, spin, branch, output.String())
		}
	}
}

// A test that fails outside its units judges nothing, so the work of its
// spin is charged to no budget, and the mutant that spins in it waits for
// it (classify.mjs lines 346 to 371 and 628 to 641).
func TestLeftOutWork(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "out")
	if code, output := cli(t, nil, "gaps", "--no-store", "--package", "../../testdata/cut", "--source", "cut.go", "--out", dir); code != 0 {
		t.Fatalf("%d: %s", code, output)
	}
	b, err := os.ReadFile(filepath.Join(dir, "results.json"))
	if err != nil {
		t.Fatal(err)
	}
	var r report
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	for _, v := range r.Results {
		if v.Replacement == ">=" && (v.Outcome != "blocked" || !slices.Contains(v.BlockedBy, "TestOutside/outside/case")) {
			t.Errorf("%+v", v)
		}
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
			if got := strings.TrimSpace(v.Outcome + " " + v.Law); got != want[v.ID] {
				t.Errorf("%s: %s is %q, want %q: %s", tc.steps, v.ID, got, want[v.ID], v.Detail)
			}
			delete(want, v.ID)
		}
		if len(want) > 0 {
			t.Errorf("%s: no result for %v: %s", tc.steps, want, output)
		}
	}
}

// A mutant's run runs the tests of its owners' files from the first that
// reached it, when that selection reproduces the baseline alone, and every
// test otherwise. TestAllowed alone does not see the state TestPrime sets,
// and run so it made every mutant of Allowed look killed.
func TestMutantRunKeepsTheBaseline(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "out")
	var output strings.Builder
	if code := runGaps([]string{"--no-store", "--package", "../../testdata/state", "--source", "state.go,twice.go", "--out", dir}, &output, &output); code != 0 {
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
	log, err := os.ReadFile(filepath.Join(dir, "test-output.log"))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range r.Results {
		killed, schedule := v.File == "twice.go", "^(TestAllowed|TestPrime|TestTwice)$"
		if killed {
			schedule = "^(TestTwice)$"
		}
		if (v.Outcome == "killed") != killed {
			t.Errorf("%s %s is %s by %s: %s", v.ID, v.Replacement, v.Outcome, v.Test, v.Detail)
		}
		if run := "=== " + v.ID + " " + schedule + "\n"; !strings.Contains(string(log), run) {
			t.Errorf("no run %q", run)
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

// A test whose observations vary from run to run is left out as
// nondeterministic, and the tests beside it still judge. A difference that
// instrumentation makes on every run still refuses the check.
func TestFlakyBaseline(t *testing.T) {
	t.Parallel()
	cache := "GORACLE_GAPS_CACHE=" + filepath.Join(t.TempDir(), "cache")
	var output string
	check := func(env ...string) report {
		t.Helper()
		dir := filepath.Join(t.TempDir(), "out")
		var code int
		if code, output = cli(t, append(env, cache), "gaps", "--package", "../../testdata/flaky", "--source", "flaky.go", "--out", dir, "--fail-on-gaps"); code != 0 {
			t.Fatalf("%d: %s", code, output)
		}
		b, err := os.ReadFile(filepath.Join(dir, "results.json"))
		if err != nil {
			t.Fatal(err)
		}
		var r report
		if err := json.Unmarshal(b, &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := check()
	// It is named, but blocks nothing and keeps the store on.
	if r.Excluded["TestFlaky/flaky/0"] != "nondeterministic" || r.Excluded["TestAllowed/allowed/0"] != "" || r.Provisional {
		t.Errorf("excluded %v, provisional %t", r.Excluded, r.Provisional)
	}
	if again := check(); again.Evidence.Reused == 0 {
		t.Errorf("nothing reused: %s", output)
	}
	// Its work still sets the work limit and the budget of its file.
	if more := check("SHLVL=1000"); more.Evidence.Reused != 0 {
		t.Errorf("reused with a larger work limit: %s", output)
	}
	killed := 0
	for _, v := range r.Results {
		if v.Outcome == "killed" && !strings.HasPrefix(v.Test, "TestAllowed/") {
			t.Errorf("%s killed by %s", v.ID, v.Test)
		}
		if v.Outcome == "killed" {
			killed++
		}
	}
	if killed == 0 {
		t.Errorf("TestAllowed killed nothing: %s", output)
	}
	if code, output := cli(t, []string{"FLAKY_LINE=1"}, "gaps", "--no-store", "--package", "../../testdata/flaky", "--source", "flaky.go", "--out", filepath.Join(t.TempDir(), "out")); code != 2 || !strings.Contains(output, "instrumentation changed the baseline for TestFlaky/flaky/0") {
		t.Errorf("%d: %s", code, output)
	}
}

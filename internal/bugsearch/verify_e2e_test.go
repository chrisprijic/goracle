package bugsearch

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// libFixture is the library history with a sealed snapshot, a live fix for
// Abs and a key whose classes cover every verify row kind.
func libFixture(t *testing.T) (*fixture, SHA) {
	t.Helper()
	f := newFixture(t)
	f.libraryHistory()
	f.livePatch("lib", "B3")
	f.manifest("lib", map[string]any{
		"cutoff":    f.shas["cutoff"],
		"setup":     []string{"echo generated > GENERATED.txt", "mkdir -p node_modules/dep && echo dep > node_modules/dep/index.js"},
		"treeSetup": []string{`cp "$SNAP/GENERATED.txt" "$TREE/GENERATED.txt"`},
		"live":      map[string]any{"base": f.shas["fix-clamp"], "fixes": []string{"B3"}},
		"weak":      []string{"B2"},
	})
	if out := f.mustRun(0, "snapshot", "lib"); !strings.HasPrefix(out, "lib: created (") {
		t.Fatalf("first snapshot: %q", out)
	}
	live := liveSHA(t, filepath.Join(f.cache, "repos", "lib", "full"))
	if len(live) != 40 {
		t.Fatalf("no live chain: %q", live)
	}
	f.keyFile("lib", "\xef\xbb\xbf# lib answer key\n\n"+
		"B1 | Allowed admits zero | Allowed(0) -> true | "+short(f.shas["fix-allowed"])+" | family: boundary\n"+
		"B2 | Clamp exceeds ten | Clamp(11) -> 11 | "+string(f.shas["fix-clamp"])+" | family: boundary | weak\n"+
		"B3 | Abs keeps the sign | Abs(-2) -> -2 | "+short(live)+" | family: boundary\r\n"+
		"B4 | never fixed | a defaced 0123456789abcdef0 line | - |\n"+
		"B5 | Allowed again, no repro | Allowed(0) | "+short(f.shas["fix-allowed"])+" |\n"+
		"  - B6 | an indented lookalike | x |\n")
	f.repro("lib", "B1.go", goRepro("quota.Allowed(0)", "got"))
	f.repro("lib", "B2.go", goRepro("quota.Clamp(11)", "got != 10"))
	f.repro("lib", "B3.go", goRepro("quota.Abs(-2)", "got != 2"))
	return f, live
}

// liveSHA is the live ref of a clone, or "" when it has none.
func liveSHA(t *testing.T, full string) SHA {
	t.Helper()
	sha, err := revParse(t.Context(), full, LiveRef)
	if err != nil {
		t.Fatal(err)
	}
	return sha
}

func TestVerifyFlipsHistoricalAndLiveFixes(t *testing.T) {
	f, live := libFixture(t)
	repros := filepath.Join(f.keys, "lib", "key", "repro")
	want := strings.Join([]string{
		"B1\tOK\tsnap=1 pairs=[(1, 0)]",
		"B2\tOK\tsnap=1 pairs=[(1, 0)]",
		"B3\tOK\tsnap=1 pairs=[(1, 0)]",
		"B4\tFAIL\tno fix sha found in the key line",
		"B5\tFAIL\tmissing " + filepath.Join(repros, "B5") + ".{go,mjs}",
		"- B6 | an indented lookalike | x |\tWARN\tlooks like a bug line, but it is indented or bulleted, so it is not checked",
		"FAIL 3 ok, 2 failing",
	}, "\n") + "\n"
	if out := f.mustRun(1, "verify", "lib"); out != want {
		t.Fatalf("verify:\n%s\nwant:\n%s", out, want)
	}
	msg, err := output(t.Context(), "git log", "git", []string{"-C", filepath.Join(f.cache, "repos", "lib", "full"), "log", "-1", "--format=%an <%ae> %ad %s", "--date=raw", string(live)}, RunOptions{})
	if err != nil || msg != "bug-search <bug-search@invalid> 1794614400 +0000 live fix B3" {
		t.Fatalf("live commit: %q", msg)
	}
	if out := f.mustRun(0, "snapshot", "lib"); !strings.HasPrefix(out, "lib: up-to-date") {
		t.Fatalf("second snapshot: %q", out)
	}
	if again := liveSHA(t, filepath.Join(f.cache, "repos", "lib", "full")); again != live {
		t.Fatalf("live chain moved: %s, was %s", again, live)
	}
	trees, _ := filepath.Glob(filepath.Join(f.cache, "trees", "lib-*", string(f.shas["fix-allowed"])))
	if len(trees) != 1 || !isSymlink(trees[0]) || !isSymlink(filepath.Join(trees[0], "node_modules")) {
		t.Fatalf("tree of the B1 fix is not a published link with linked node_modules: %v", trees)
	}
	if err := os.WriteFile(filepath.Join(trees[0], "quota", "quota.go"), nil, 0o644); err == nil {
		t.Fatal("a built tree is writable")
	}
}

func TestVerifyRefusesTamperedSnapshot(t *testing.T) {
	f, _ := libFixture(t)
	snap := filepath.Join(f.cache, "repos", "lib", "snap")
	if err := os.WriteFile(filepath.Join(snap, "quota", "quota.go"), []byte("package quota\n"), 0o644); err == nil {
		t.Fatal("a sealed snapshot file is writable")
	}
	if err := os.WriteFile(filepath.Join(snap, "node_modules", "dep", "extra.js"), nil, 0o644); err != nil {
		t.Fatalf("node_modules is left as setup made it: %v", err)
	}
	if code, _, errText := f.run("verify", "lib"); code != 0 && strings.Contains(errText, "refusing") {
		t.Fatalf("a node_modules change broke the seal: %s", errText)
	}
	for _, dir := range []string{snap, filepath.Join(snap, "quota")} {
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(filepath.Join(snap, "quota", "quota.go"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.write(snap, map[string]string{"quota/quota.go": quotaSource(true, true, true), "added.txt": "x"})
	if err := os.Remove(filepath.Join(snap, "README.md")); err != nil {
		t.Fatal(err)
	}
	code, _, errText := f.run("verify", "lib")
	want := "lib: refusing to score: " + snap + " changed since its setup finished; changed: quota/quota.go; added: added.txt; removed: README.md. Rebuild the snapshot with: goracle bug-search snapshot lib --force"
	if code != 1 || !strings.Contains(errText, want) {
		t.Fatalf("exit %d, stderr %q", code, errText)
	}
	f.mustRun(0, "snapshot", "lib", "--force")
	f.mustRun(1, "verify", "lib")
}

func TestSnapshotRefusesOtherInputsAndChangesNothing(t *testing.T) {
	f, live := libFixture(t)
	full := filepath.Join(f.cache, "repos", "lib", "full")
	f.manifest("lib", map[string]any{"cutoff": f.shas["cutoff"], "setup": []string{"echo generated > GENERATED.txt"}})
	code, _, errText := f.run("snapshot", "lib")
	if code != 1 || !strings.Contains(errText, "was made from another url, cutoff or setup; rerun with --force to rebuild it") {
		t.Fatalf("exit %d: %s", code, errText)
	}
	if got := liveSHA(t, full); got != live {
		t.Fatalf("a refused run changed the live chain: %q", got)
	}
	if out := f.mustRun(0, "snapshot", "lib", "--force"); !strings.HasPrefix(out, "lib: created") {
		t.Fatalf("forced snapshot: %q", out)
	}
	if got := liveSHA(t, full); got != "" {
		t.Fatalf("a manifest without live fixes kept the chain: %s", got)
	}
}

func TestSnapshotRunsWaitForEachOther(t *testing.T) {
	f := newFixture(t)
	f.libraryHistory()
	f.manifest("lib", map[string]any{"cutoff": f.shas["cutoff"], "setup": []string{"sleep 1"}})
	bench := LoadBench(f.bench, f.keys, f.cache)
	repo, err := bench.Repo("lib")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var logs []string
	statuses := make([]SnapshotStatus, 2)
	var wg sync.WaitGroup
	for i := range statuses {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := Snapshot(t.Context(), repo, SnapshotOptions{Cache: f.cache, Env: os.Getenv, Log: func(l string) { mu.Lock(); logs = append(logs, l); mu.Unlock() }})
			if err != nil {
				t.Error(err)
			}
			statuses[i] = s
		}()
	}
	wg.Wait()
	if !(statuses[0] == Created && statuses[1] == UpToDate || statuses[0] == UpToDate && statuses[1] == Created) {
		t.Fatalf("statuses %v", statuses)
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "waiting for another snapshot run") {
		t.Fatalf("logs %q", logs)
	}
}

func TestSetupTimeoutKillsAndLeavesUnfinished(t *testing.T) {
	f := newFixture(t)
	f.libraryHistory()
	f.manifest("lib", map[string]any{"cutoff": f.shas["cutoff"], "setup": []string{"sleep 30"}, "setupTimeoutSec": 0.5})
	code, _, errText := f.run("snapshot", "lib")
	if code != 1 || !strings.Contains(errText, "lib: setup command timed out after 0.5s (process group killed") {
		t.Fatalf("exit %d: %s", code, errText)
	}
	code, _, errText = f.run("snapshot", "lib")
	if code != 1 || !strings.Contains(errText, "exists but its setup never finished") {
		t.Fatalf("exit %d: %s", code, errText)
	}
	f.keyFile("lib", "")
	code, _, errText = f.run("verify", "lib")
	if code != 1 || !strings.Contains(errText, "refusing to score: no finished snapshot") {
		t.Fatalf("exit %d: %s", code, errText)
	}
}

func TestKeyFindsFixesUpstreamAfterTheClone(t *testing.T) {
	f, _ := libFixture(t)
	fix := f.commit("fix-abs", map[string]string{"quota/quota.go": quotaSource(true, true, true)})
	f.keyFile("lib", "B3 | Abs keeps the sign | Abs(-2) | "+short(fix)+" |\n")
	if out := f.mustRun(0, "verify", "lib"); out != "B3\tOK\tsnap=1 pairs=[(1, 0)]\nOK 1 ok, 0 failing\n" {
		t.Fatalf("verify: %q", out)
	}
	f.keyFile("lib", "B9 | gone | x | 0123456789abc |\n")
	if err := os.Rename(f.upstream, f.upstream+".moved"); err != nil {
		t.Fatal(err)
	}
	code, out, errText := f.run("verify", "lib")
	if code != 1 || out != "B9\tFAIL\tno fix sha found in the key line\nFAIL 0 ok, 1 failing\n" ||
		!strings.Contains(errText, "warning: the key names a fix the clone lacks, and fetching origin failed") {
		t.Fatalf("exit %d\n%s\n%s", code, out, errText)
	}
}

func TestVerifyRunsUpstreamNodeRepros(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	f := newFixture(t)
	f.commit("root", map[string]string{"lib.mjs": "export const half = (n) => n / 2 + 1\n"})
	cutoff := f.commit("cutoff", map[string]string{"README.md": "x\n"})
	fix := f.commit("fix", map[string]string{"lib.mjs": "export const half = (n) => n / 2\n"})
	f.manifest("js", map[string]any{"cutoff": cutoff})
	f.mustRun(0, "snapshot", "js")
	f.keyFile("js", "J1 | half is off by one | half(4) -> 3 | "+short(fix)+" |\nJ2 | crashes | x | "+short(fix)+" |\n")
	f.repro("js", "J1.mjs", `import { pathToFileURL } from 'node:url'
const { half } = await import(pathToFileURL(process.argv[2] + '/lib.mjs').href)
if (half(4) !== 2) { console.log('BUG: half(4) =', half(4)); process.exit(1) }
console.log('OK')
`)
	f.repro("js", "J2.mjs", "throw new Error('no such export')\n")
	want := "J1\tOK\tsnap=1 pairs=[(1, 0)]\nJ2\tFAIL\tsnap=2 pairs=[(2, 2)]\nFAIL 1 ok, 1 failing\n"
	if out := f.mustRun(1, "verify", "js"); out != want {
		t.Fatalf("verify:\n%s", out)
	}
}

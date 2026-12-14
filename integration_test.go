package goracle_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func fixture(t *testing.T, mode, want string, args ...string) string {
	t.Helper()
	cmd := exec.Command("go", args...)
	cmd.Dir = "testdata/threshold"
	cmd.Env = append(os.Environ(), "ORACLES_FIXTURE="+mode, "ORACLE_SEED=42", "ORACLE_REPLAY=", "ORACLE_EVIDENCE_DIR=")
	out, err := cmd.CombinedOutput()
	if (err == nil) != (want == "") || !strings.Contains(string(out), want) {
		t.Fatalf("%v %q: %v, wanted %q\n%s", args, mode, err, want, out)
	}
	return string(out)
}

func TestCampaignFailures(t *testing.T) {
	for mode, want := range map[string]string{
		"duplicate":          "duplicate oracle property",
		"reach":              "no history entered",
		"unstable":           "unstable",
		"bad calibration":    "unrelated",
		"wrong law":          "other",
		"inapplicable":       "accepted the fault",
		"driver calibration": "",
	} {
		t.Run(mode, func(t *testing.T) { fixture(t, mode, want, "test", "-count=1", ".") })
	}
}

func TestShrunkReplay(t *testing.T) {
	const want = "counterexample: 7"
	output := fixture(t, "generated", want, "test", "-count=1", ".")
	replay := regexp.MustCompile(`replay: go ([^\n]+)`).FindStringSubmatch(output)
	if replay == nil {
		t.Fatal(output)
	}
	args := strings.Fields(replay[1])
	fixture(t, "generated", want, args...)
	fixture(t, "fixed", "", args...)
	fixture(t, "missing", "never ran", args...)
}

func TestGuardedPath(t *testing.T) {
	temp := t.TempDir()
	bin := filepath.Join(temp, "goracle")
	if out, err := exec.Command("go", "build", "-o", bin, "./cmd/goracle").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, tc := range []struct{ mode, path, want string }{
		{"generated", "0:1:1000000", "replay path no longer resolves"},
		{"missing", "0", "never ran"},
		{"strong", "1", "replay selected 0 units"},
		{"strong", "0", ""},
		{"fixed", "1", ""},
	} {
		witness := filepath.Join(temp, "w-"+tc.mode+tc.path)
		cmd := exec.Command(bin, "replay", "testdata/threshold/threshold_test.go", "--env-prefix", "SHOP")
		cmd.Env = append(os.Environ(), "SHOP_PROPERTY=positive", "SHOP_SEED=42", "SHOP_PATH="+tc.path, "SHOP_REPLAY_WITNESS="+witness, "ORACLES_FIXTURE="+tc.mode)
		if tc.mode == "generated" || tc.mode == "fixed" {
			cmd.Env = append(cmd.Env, "SHOP_UNIT=random seed: generated")
		}
		out, err := cmd.CombinedOutput()
		if (err == nil) != (tc.want == "") || !strings.Contains(string(out), tc.want) {
			t.Errorf("%+v: %v %s", tc, err, out)
		}
		if tc.want == "" {
			b, err := os.ReadFile(witness)
			if err != nil || !strings.Contains(string(b), `"numRuns":1`) || strings.Count(string(b), "\n") != 1 {
				t.Fatalf("missing witness: %s %v", b, err)
			}
		}
	}
}

func TestFixedAndCalibrationReplay(t *testing.T) {
	for _, tc := range []struct {
		file, id, unit, seed, cal, mode string
		pass                            bool
	}{
		{"examples/quota/quota_test.go", "spending", "fixed seed 42: generated", "42", "", "", true},
		{"examples/quota/quota_test.go", "spending", "fixed seed 42: generated", "41", "", "", false},
		{"testdata/threshold/threshold_test.go", "positive", "", "1", "invert", "driver calibration", true},
		{"testdata/threshold/threshold_test.go", "positive", "", "1", "invert", "wrong law", false},
	} {
		cmd := exec.Command("go", "run", "./cmd/goracle", "replay", tc.file, "--env-prefix", "CASE")
		cmd.Env = append(os.Environ(), "CASE_PROPERTY="+tc.id, "CASE_PATH=0", "CASE_SEED="+tc.seed, "CASE_CALIBRATION="+tc.cal, "ORACLES_FIXTURE="+tc.mode)
		if tc.unit != "" {
			cmd.Env = append(cmd.Env, "CASE_UNIT="+tc.unit)
		}
		if out, err := cmd.CombinedOutput(); (err == nil) != tc.pass {
			t.Fatalf("%+v %v %s", tc, err, out)
		}
	}
}

func TestReplayWithInterfaceHistory(t *testing.T) {
	outer := t.TempDir()
	t.Setenv("ORACLE_EVIDENCE_DIR", outer)
	run := func(env string, pass bool, args ...string) string {
		t.Helper()
		cmd := exec.Command("go", args...)
		cmd.Dir = "testdata/variants"
		cmd.Env = append(os.Environ(), env, "ORACLE_EVIDENCE_DIR=", "ORACLE_REPLAY=")
		out, err := cmd.CombinedOutput()
		if (err == nil) != pass {
			t.Fatalf("%v %s", err, out)
		}
		return string(out)
	}
	s := run("BROKEN_TRANSFER=1", false, "test", "-count=1", ".")
	m := regexp.MustCompile("replay: go ([^\n]+)").FindStringSubmatch(s)
	if len(m) != 2 {
		t.Fatal(s)
	}
	args := strings.Fields(m[1])
	out := run("DISABLE_TRANSFER_TYPE=1", false, args...)
	if !strings.Contains(out, "cannot be built from its name") {
		t.Fatal(out)
	}
	run("BROKEN_TRANSFER=", true, args...)
	if files, err := os.ReadDir(outer); err != nil || len(files) != 0 {
		t.Fatalf("nested transfer polluted outer evidence: %v %v", files, err)
	}
}

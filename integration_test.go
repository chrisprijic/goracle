package goracle_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func fixture(t *testing.T, mode, want string, args ...string) string {
	t.Helper()
	cmd := exec.Command("go", args...)
	cmd.Dir = "testdata/threshold"
	cmd.Env = append(os.Environ(), "ORACLES_FIXTURE="+mode, "GORACLE_SEED=42", "GORACLE_REPLAY=", "GORACLE_EVIDENCE_DIR=")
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

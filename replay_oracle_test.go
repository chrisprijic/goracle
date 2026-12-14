// A saved counterexample must fail on the original driver, pass on a
// repaired driver, and fail to replay if its property disappeared.
//
//	goracle replay -case TOKEN // → runs the recorded history
package goracle_test

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	g "github.com/chrisprijic/goracle"
)

type replayOutcome struct {
	Addressed, Reproduced, Repaired, Missing bool
}

func TestSavedCounterexample(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "goracle")
	if out, err := exec.Command("go", "build", "-o", bin, "./cmd/goracle").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	p := g.Property[int, replayOutcome]{
		ID:   "saved-example",
		Owns: []string{"run.go#Property.Run"},
		Law: g.Law{
			Name:      "replay witness",
			Statement: "A printed token addresses one failing case, reproduces its counterexample and passes only when the same case completes successfully.",
			Authority: "docs/reference.md Replay and fuzzing",
			Limits:    "One shrinking threshold property and one checkout binary. Commands run in the test package.",
		},
		Cases: []g.Case[int]{{Name: "threshold", History: 42}},
		Model: func(int) g.Trace[replayOutcome] {
			return g.Trace[replayOutcome]{{Checkpoint: "replay", Value: replayOutcome{true, true, true, true}}}
		},
		Driver: func(seed int, r *g.Recorder[replayOutcome]) error {
			run := func(mode, command string, args ...string) (string, int, error) {
				cmd := exec.Command(command, args...)
				cmd.Dir = "testdata/threshold"
				cmd.Env = append(os.Environ(), "ORACLES_FIXTURE="+mode, fmt.Sprintf("ORACLE_SEED=%d", seed), "ORACLE_MANIFEST=", "ORACLE_EVIDENCE_DIR=", "ORACLE_REPLAY=", "ORACLE_TARGET_FILE=", "ORACLE_RUNNING_PREFIX=")
				b, err := cmd.CombinedOutput()
				var exit *exec.ExitError
				if errors.As(err, &exit) {
					return string(b), exit.ExitCode(), nil
				}
				return string(b), 0, err
			}
			out, status, err := run("generated", "go", "test", "-count=1", ".")
			if err != nil {
				return err
			}
			_, suffix, ok := strings.Cut(out, "replay: go run github.com/chrisprijic/goracle/cmd/goracle replay -case ")
			if !ok || status != 1 || !strings.Contains(out, "counterexample: 7") {
				return fmt.Errorf("fixture did not produce a replay: %s", out)
			}
			token, _, _ := strings.Cut(suffix, "\n")
			data, err := base64.RawURLEncoding.DecodeString(token)
			if err != nil {
				return err
			}
			var w struct {
				File, Property, Unit, Path string
				Seed, History              int
			}
			if err = json.Unmarshal(data, &w); err != nil {
				return err
			}
			v := replayOutcome{Addressed: w.File == "threshold_test.go" && w.Property == "positive" && w.Seed == seed && w.Unit == "random seed: generated" && w.History == 7 && w.Path != ""}
			for _, mode := range []string{"generated", "fixed", "missing"} {
				log, code, err := run(mode, bin, "replay", "-case", token)
				if err != nil {
					return err
				}
				switch mode {
				case "generated":
					v.Reproduced = code == 1 && strings.Contains(log, "counterexample: 7") && strings.Contains(log, `violation law "strict"`)
				case "fixed":
					v.Repaired = code == 0
				case "missing":
					v.Missing = code == 1 && strings.Contains(log, "never ran")
				}
			}
			r.Observe("replay", v)
			return nil
		},
		Calibrations: []g.Calibration[int, replayOutcome]{{Name: "accepted missing property", Case: "threshold", Law: "replay witness", Corrupt: func(t g.Trace[replayOutcome]) g.Trace[replayOutcome] { t[0].Value.Missing = false; return t }}},
	}
	p.Run(t)
}

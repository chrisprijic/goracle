package goracle

import (
	"context"
	"errors"
	"maps"
	"math/rand/v2"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The seeds are what upstream's calibrationSeed returns under Node. A name
// outside ASCII tells code points from bytes, and one outside the Basic
// Multilingual Plane tells them from UTF-16 units.
func TestCalibrationSeedMatchesUpstream(t *testing.T) {
	for _, c := range []struct {
		id, name string
		seed     int32
	}{
		{"p", "double ttl", -1600647332},
		{"PROBE", `probe shop#discount forced not entered (state "s")`, -125461771},
		{"prix", "größe 🙂", 55383697},
	} {
		if got := calibrationSeed(c.id, c.name); got != c.seed {
			t.Errorf("calibrationSeed(%q, %q) = %d, want %d", c.id, c.name, got, c.seed)
		}
	}
}

// Only a pattern that is quoted text and nothing else reads as text the
// difference must contain. An anchored one must match the whole
// difference.
func TestOwedDifference(t *testing.T) {
	for _, c := range []struct {
		difference *regexp.Regexp
		want       string
	}{
		{Literal("cost 1.5"), `law "l" with a difference that contains "cost 1.5"`},
		{regexp.MustCompile(`^cost$`), `law "l" with a difference that matches "^cost$"`},
	} {
		if got := (Calibration[int]{Law: "l", Difference: c.difference}).owed(); got != c.want {
			t.Errorf("owed() = %s, want %s", got, c.want)
		}
	}
}

// TestCalibrationInPlainGo checks what TestCalibration does, but compares in
// plain Go.
func TestCalibrationInPlainGo(t *testing.T) {
	events := []event{goesWell, refunds, breaksPaymentLaw, driverFails, misspellsState, asksAgain, hitsCache, recordsNonData, stopsEarly, timesOut, timesOutLate}
	added := [][]event{nil, {breaksPaymentLaw}, {breaksRefundLaw}, {breaksRefundLaw, breaksPaymentLaw}, {breaksPaymentLaw, driverFails}, {driverFails}, {recordsNonData}}
	differences := slices.Sorted(maps.Keys(requiredDifferences))
	promises := [][]string{nil, {"refunded"}}
	random := rand.New(rand.NewPCG(1, 1))
	oneIn := func(n int) bool { return random.IntN(n) == 0 }
	for first := range listsOf(2, events) {
		for _, choice := range everyChoice {
			for _, adds := range added {
				for _, wrongDriver := range []bool{false, true} {
					c := plantedAnswer{
						Property: pretendProperty{StrictModel: oneIn(2), NamesReach: oneIn(3), TiesProbes: slices.Contains(first, asksAgain) || oneIn(5), Holds: "nothing"},
						Tests:    [][]event{{goesWell}, first, {refunds, goesWell}}, Choice: choice, Chosen: 1 - random.IntN(7)/6, Promises: promises[random.IntN(5)/4],
						WrongDriver: wrongDriver, Adds: adds, OnlyRefunds: oneIn(4), Law: "payment law", Difference: differences[random.IntN(len(differences))],
					}.possible()
					want := expectedCalibration(c)
					if got, err := calibrationOf(t, c); err != nil || !reflect.DeepEqual(got, want) {
						t.Fatalf("%+v\n got %+v (%v)\nwant %+v", c, got, err, want)
					}
				}
			}
		}
	}
}

// TestCalibrationChoiceInPlainGo checks what TestCalibrationChoice does, but
// compares in plain Go.
func TestCalibrationChoiceInPlainGo(t *testing.T) {
	names := [][]string{nil, {"7"}, {"nothing"}, {"nothing", "7"}, {"7", "7"}}
	unique := names[:4]
	for _, by := range everyChoice[:5] {
		for _, enumerated := range []bool{false, true} {
			for _, difference := range []string{"text", "empty text", "a pattern that needs nothing"} {
				for _, own := range names {
					for _, built := range unique {
						for index := -1; index < 3; index++ {
							c := plantedChoice{By: by, Name: "7", Index: index, Difference: difference, Enumerated: enumerated, Names: own, Built: built}
							if got := choiceOf(t, c); got != expectedChoice(c) {
								t.Fatalf("%+v: got %+v, want %+v", c, got, expectedChoice(c))
							}
						}
					}
				}
			}
		}
	}
	i, tests := 0, [][]event{{goesWell}, {asksAgain, hitsCache}, {asksAgain}, {driverFails}, {timesOut}}
	for list := range listsOf(2, tests) {
		if len(list) == 0 {
			continue
		}
		for _, entering := range [][]int{nil, {0}, {1}, {0, 1}} {
			for notEntered := -1; notEntered <= 4; notEntered++ {
				for entered := -1; entered <= 4; entered++ {
					for _, forced := range []bool{false, true} {
						i++
						c := chosenControl{pretendProperty{Holds: "nothing"}, list, entering, notEntered, entered, forced, i%7 == 0}
						if got := chosenControlOf(t, c); !reflect.DeepEqual(got, expectedChosenControl(c)) {
							t.Fatalf("%+v: got %+v, want %+v", c, got, expectedChosenControl(c))
						}
					}
				}
			}
		}
	}
	if got, err := inputsOf(t, []string{"ab", "ba", "🙂", "🙃"}); err != nil || got != (inputsReport{true, true}) {
		t.Errorf("inputs: %+v (%v)", got, err)
	}
}

// Whichever callback panics, the failure says which calibration and history
// it was, and keeps the panic.
func TestCalibrationKeepsPanics(t *testing.T) {
	phases := []string{"build", "resolve", "driver", "model", "check", "predict", "reached", "corrupt"}
	for on, history := range map[string]Selector{"fixed history: 0": Fixed("0"), "constructed history: built (seed ": Constructed("built")} {
		for _, phase := range phases {
			if phase == "build" && history == Fixed("0") {
				continue
			}
			r := &pretendRun{property: pretendProperty{NamesReach: true, TiesProbes: true, Holds: "nothing"}, tests: [][]event{nil}}
			running := false
			failsIn := func(callback string) {
				if running && callback == phase {
					panic("no reason")
				}
			}
			p := r.declare(Generated[pretendHistory]{
				Arbitrary: r.inOrder(new(int)), Runs: 1, Measured: r.property.measured(),
				Fixed:       []FixedHistory[pretendHistory]{{Name: "0", History: r.history(0)}},
				Constructed: []ConstructedHistory[pretendHistory]{{Name: "built", Build: func(h pretendHistory) pretendHistory { failsIn("build"); return h }}},
			})
			right := p
			p.Resolve = func(h pretendHistory) pretendHistory { failsIn("resolve"); return h }
			p.Driver = func(ctx context.Context, h pretendHistory, observe Observe) error {
				failsIn("driver")
				return right.Driver(ctx, h, observe)
			}
			p.Model = func(h pretendHistory, trace Trace) Trace { failsIn("model"); return right.Model(h, trace) }
			p.Check = func(h pretendHistory, trace, expected Trace) *Violation {
				failsIn("check")
				return right.Check(h, trace, expected)
			}
			p.Predict = func(h pretendHistory) map[string]bool { failsIn("predict"); return right.Predict(h) }
			p.Reached = func(h pretendHistory, trace, expected Trace) []string {
				failsIn("reached")
				return right.Reached(h, trace, expected)
			}
			p.Calibrations = []Calibration[pretendHistory]{{Name: "a (b) [c]", History: history, Law: "payment law", Fault: Corrupt(func(trace Trace, _ pretendHistory) (Trace, bool) {
				failsIn("corrupt")
				return trace, true
			})}}
			units, err := r.units(t, p)
			if err != nil {
				t.Fatal(err)
			}
			running = true
			state := &unitState{t: t, out: &r.printed, property: "pretend"}
			at := slices.IndexFunc(units, func(u unit) bool { return u.raw == "calibration: a (b) [c]" })
			err = state.run(func(u *unitState) error { return units[at].run(t, u) })
			var panicked *PanicError
			if !errors.As(err, &panicked) || panicked.Phase != phase || panicked.Value != "no reason" {
				t.Errorf("%s on %s: the panic is not in %v", phase, history.text(), err)
			}
			if err == nil || !strings.HasPrefix(err.Error(), `pretend: calibration "a (b) [c]" on `+on) {
				t.Errorf("%s on %s: the failure does not say where it is from: %v", phase, history.text(), err)
			}
		}
	}
}

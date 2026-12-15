package bugsearch

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func fail(prop, history string) Failure {
	return Failure{Property: prop, Law: prop + " law", History: history, Difference: "d", Replay: Replay{Package: "./q", Test: "TestQ/" + prop}}
}

type rr struct {
	f Failure
	r ReplayResult
}

func replaysOn(results ...rr) Replays {
	out := Replays{}
	for _, x := range results {
		out[failureKey(x.f)] = x.r
	}
	return out
}

var (
	failed  = ReplayResult{Failed: true}
	passed  = ReplayResult{}
	stopped = ReplayResult{CouldNotRun: "time limit"}
)

func TestScoreCountsStableFlipsAndEvidence(t *testing.T) {
	a, b, c := fail("p", "[1]"), fail("p", "[2]"), fail("q", "[3]")
	bugs := []BugRuns{
		{ID: "B2", Fixes: []FixRuns{{
			Explore:  Exploration{Failures: []Failure{a, b, c}},
			Snapshot: replaysOn(rr{a, failed}, rr{b, passed}, rr{c, failed}),
			Fix:      replaysOn(rr{a, passed}, rr{b, passed}, rr{c, failed}),
		}}},
		{ID: "B1", Fixes: []FixRuns{
			{Explore: Exploration{CouldNotRun: "load failed"}},
			{Explore: Exploration{Failures: []Failure{a}}, Snapshot: replaysOn(rr{a, failed}), Fix: replaysOn(rr{a, stopped})},
		}},
	}
	s := score(bugs, nil)
	want := []BugScore{
		{ID: "B1", CouldNotRun: true},
		{ID: "B2", Caught: true, Flips: []Failure{a}, StillFailOnFix: 1, NotOnSnapshot: 1},
	}
	if !reflect.DeepEqual(s.Bugs, want) || !reflect.DeepEqual(s.Caught, []BugID{"B2"}) || s.Total != 2 || s.Placebo != nil {
		t.Fatalf("%+v", s)
	}
	lines := reportLines(s, false, map[BugID]string{"B2": "B2 | key line"})
	wantLines := []string{
		"B1\tmissed\tflips=0 judged=0/0 not_on_snapshot=0 still_fail_on_fix=0 couldnt_run\t",
		"B2\tCAUGHT\tflips=1 judged=0/0 not_on_snapshot=1 still_fail_on_fix=1\tB2 | key line",
		"oracle catches 1/2 bugs (stable flips, unjudged)",
		"caught B2",
	}
	if !reflect.DeepEqual(lines, wantLines) {
		t.Fatalf("%q", lines)
	}
	if quiet := reportLines(s, true, nil); len(quiet) != 2 {
		t.Fatalf("quiet %q", quiet)
	}
}

func TestJudgeSeesFiveFlipsOnePropertyAtATime(t *testing.T) {
	var fs []Failure
	var snap, fix []rr
	for i := range 6 {
		f := fail("p", fmt.Sprintf("[%d]", i))
		fs = append(fs, f)
		snap, fix = append(snap, rr{f, failed}), append(fix, rr{f, passed})
	}
	q := fail("q", "[9]")
	fs = append(fs, q)
	snap, fix = append(snap, rr{q, failed}), append(fix, rr{q, passed})
	bug := BugRuns{ID: "B1", Fixes: []FixRuns{{Explore: Exploration{Failures: fs}, Snapshot: replaysOn(snap...), Fix: replaysOn(fix...)}}}
	asked := judgeRequests([]BugRuns{bug})
	var got []string
	for _, a := range asked {
		got = append(got, a.Failure.Property+a.Failure.History)
	}
	if strings.Join(got, " ") != "p[0] q[9] p[1] p[2] p[3]" {
		t.Fatalf("asked %v", got)
	}
	verdict := map[string]bool{requestKey("B1", asked[0].Failure): false, requestKey("B1", asked[1].Failure): true}
	s := score([]BugRuns{bug}, verdict)
	if b := s.Bugs[0]; !b.Caught || b.Judged != 5 || b.Confirmed != 1 || s.JudgeMissing != 3 || len(b.Flips) != 7 {
		t.Fatalf("%+v missing %d", b, s.JudgeMissing)
	}
	if s := score([]BugRuns{bug}, map[string]bool{}); s.Bugs[0].Caught || s.JudgeMissing != 5 {
		t.Fatalf("no answers: %+v", s)
	}
}

// Failure keys sort as upstream's sort does, by UTF-16 code units
// (score.ts:150). There 😀 (U+1F600) comes before Ａ (U+FF21), though its
// UTF-8 bytes sort after, and only the five flips asked about can be confirmed.
func TestJudgeTakesFlipsInJavaScriptOrder(t *testing.T) {
	var fs []Failure
	var snap, fix []rr
	for _, h := range []string{"Ａ", "😀", "d", "c", "b", "a"} {
		f := fail("p", h)
		fs = append(fs, f)
		snap, fix = append(snap, rr{f, failed}), append(fix, rr{f, passed})
	}
	bug := BugRuns{ID: "B1", Fixes: []FixRuns{{Explore: Exploration{Failures: fs}, Snapshot: replaysOn(snap...), Fix: replaysOn(fix...)}}}
	var got []string
	for _, a := range judgeRequests([]BugRuns{bug}) {
		got = append(got, a.Failure.History)
	}
	if strings.Join(got, " ") != "a b c d 😀" {
		t.Fatalf("asked %v", got)
	}
}

func TestFlipEvidenceIsIndependentOfFixOrder(t *testing.T) {
	x, y := fail("p", "[1]"), fail("p", "[1]")
	y.Difference = "another value"
	fixOf := func(f Failure) FixRuns {
		return FixRuns{Explore: Exploration{Failures: []Failure{f}}, Snapshot: replaysOn(rr{f, failed}), Fix: replaysOn(rr{f, passed})}
	}
	one := score([]BugRuns{{ID: "B1", Fixes: []FixRuns{fixOf(x), fixOf(y)}}}, nil)
	two := score([]BugRuns{{ID: "B1", Fixes: []FixRuns{fixOf(y), fixOf(x)}}}, nil)
	if !reflect.DeepEqual(one, two) || len(one.Bugs[0].Flips) != 1 {
		t.Fatalf("%+v\n%+v", one, two)
	}
}

func TestPlaceboCountsEachPairKind(t *testing.T) {
	a := fail("p", "[1]")
	flip := PlaceboRuns{Explore: Exploration{Failures: []Failure{a}}, Snapshot: replaysOn(rr{a, failed}), After: replaysOn(rr{a, passed})}
	steady := PlaceboRuns{Explore: Exploration{Failures: []Failure{a}}, Snapshot: replaysOn(rr{a, failed}), After: replaysOn(rr{a, failed})}
	broken := PlaceboRuns{Explore: Exploration{CouldNotRun: "load failed"}}
	bugs := []BugRuns{
		{ID: "B3", Fixes: []FixRuns{{Placebo: &flip}, {Placebo: &PlaceboRuns{Skip: Confounded}}}},
		{ID: "B1", Fixes: []FixRuns{{Placebo: &steady}, {Placebo: &broken}, {Placebo: &PlaceboRuns{Skip: NoGrandparent}}}},
	}
	p := score(bugs, nil).Placebo
	if !reflect.DeepEqual(*p, PlaceboScore{Pairs: 3, CouldNotRun: 1, Confounded: 1, NoGrandparent: 1, Flipped: []BugID{"B3"}}) {
		t.Fatalf("%+v", p)
	}
	line := reportLines(score(bugs, nil), true, nil)[2]
	if line != "placebo: bugs that flip without their fix: B3 (from 3 pairs, 1 of which couldn't run; 1 skipped: fix^ is another bug's fix; 1 without fix^^: fix^ is a root commit)" {
		t.Fatal(line)
	}
}

func TestPlanReplaysOnlyFailuresWithAWitness(t *testing.T) {
	a, b := fail("p", "[1]"), fail("p", "[2]")
	b.Replay.Lacks = []string{"GORACLE_REPLAY"}
	classes := []KeyClass{{ID: "B1", Pairs: []KeyPair{{SHA: "s1", Before: "/t/before", After: "/t/after"}}}}
	jobs := replays(classes, RealSide, map[fixRef]Exploration{{"B1", "s1"}: {Failures: []Failure{a, b}}}, "/snap", func(k KeyPair) string { return k.After })
	if len(jobs) != 2 || jobs[0].Tree != "/snap" || jobs[1].Tree != "/t/after" || jobs[0].Failure.History != "[1]" {
		t.Fatalf("%+v", jobs)
	}
	bug := BugRuns{ID: "B1", Fixes: []FixRuns{{Explore: Exploration{Failures: []Failure{b}}}}}
	if s := score([]BugRuns{bug}, nil); !s.Bugs[0].CouldNotRun {
		t.Fatal("a failure without a witness did not count as couldn't run")
	}
	if placebo(placeboInput{ParentSHA: "k"}, map[SHA]bool{"k": true}) != Confounded ||
		placebo(placeboInput{ParentSHA: "p"}, nil) != NoGrandparent ||
		placebo(placeboInput{ParentSHA: "p", Grandparent: "/t"}, nil) != "" {
		t.Fatal("placebo pair kinds")
	}
	got := verdicts([]JudgeAsk{{"B1", a}, {"B2", a}, {"B3", a}}, map[string]any{requestKey("B1", a): "B1", requestKey("B2", a): "none"})
	if !reflect.DeepEqual(got, map[string]bool{requestKey("B1", a): true, requestKey("B2", a): false}) {
		t.Fatalf("%v", got)
	}
}

package goracle_test

import (
	"encoding/base64"
	"math"
	"testing"

	goracle "github.com/chrisprijic/goracle/next"
)

// Each environment holds problems for several steps, so the error shows
// which step reads first, as upstream's readRunConfig orders them.
func TestParseReportsTheFirstProblemInUpstreamsOrder(t *testing.T) {
	quota := goracle.Config{EnvPrefix: "QUOTA", Registry: []string{"a"}, RetiredVariables: []string{"OLD_SEED", "OLD_PATH", "OLD_UNIT"}}
	v1, v2 := base64.RawURLEncoding.EncodeToString([]byte(`{"Version":1}`)), base64.RawURLEncoding.EncodeToString([]byte(`{"Version":2}`))
	for _, c := range []struct {
		config goracle.Config
		env    map[string]string
		want   string
	}{
		{goracle.Config{EnvPrefix: "GORACLE_DRAWN"}, map[string]string{"OLD_SEED": "1"},
			"goracle: the prefix GORACLE_DRAWN is reserved, because GORACLE_DRAWN_SEED is a variable the goracle command sets"},
		{goracle.Config{Registry: []string{"a", "b", "a"}}, nil, "goracle: duplicate oracle property: a"},
		{quota, map[string]string{"OLD_PATH": "", "OLD_SEED": "1", "QUOTA_RUNS_MULTIPLIER": "0"},
			"Retired oracle replay variables are set: OLD_SEED, OLD_PATH. Use QUOTA_SEED, QUOTA_PATH, QUOTA_PROPERTY, and QUOTA_UNIT to select a replay, and QUOTA_RUNS_MULTIPLIER to scale run counts."},
		{quota, map[string]string{"QUOTA_RUNS_MULTIPLIER": "1e3", "GORACLE_DRAWN_SEED": "yes"}, "QUOTA_RUNS_MULTIPLIER must be a positive integer"},
		{quota, map[string]string{"QUOTA_RUNS_MULTIPLIER": "9007199254740992"}, "QUOTA_RUNS_MULTIPLIER must be a positive integer"},
		{quota, map[string]string{"QUOTA_RUNS_MULTIPLIER": " "}, "QUOTA_RUNS_MULTIPLIER must be a positive integer"},
		{quota, map[string]string{"GORACLE_DRAWN_SEED": "yes", "QUOTA_PATH": "0"}, `GORACLE_DRAWN_SEED must be "true" or "false"`},
		{quota, map[string]string{"GORACLE_REPLAY": v1, "QUOTA_PATH": "0"}, "GORACLE_REPLAY: token version 1 predates exact history encoding; replay with SEED and PATH"},
		{quota, map[string]string{"QUOTA_PATH": "", "QUOTA_PROPERTY": "a"}, "QUOTA_PATH requires QUOTA_SEED"},
		{quota, map[string]string{"QUOTA_PROPERTY": "a", "QUOTA_UNIT": "u"}, "QUOTA_PROPERTY requires QUOTA_PATH"},
		{quota, map[string]string{"QUOTA_UNIT": ""}, "QUOTA_UNIT requires QUOTA_PROPERTY"},
		{quota, map[string]string{"QUOTA_SEED": "0x10", "QUOTA_PROPERTY": "a"}, "QUOTA_SEED must be an integer"},
		{quota, map[string]string{"QUOTA_SEED": "18446744073709551616"}, "QUOTA_SEED must be an integer"},
		{quota, map[string]string{"QUOTA_SEED": "-9223372036854775809"}, "QUOTA_SEED must be an integer"},
		{quota, map[string]string{"QUOTA_SEED": " ", "QUOTA_PATH": "x"}, "QUOTA_SEED must be an integer"},
		{quota, map[string]string{"QUOTA_SEED": "1", "QUOTA_PROPERTY": "a", "QUOTA_UNIT": "u"}, "QUOTA_PROPERTY requires QUOTA_PATH"},
		{quota, map[string]string{"QUOTA_SEED": "1", "QUOTA_UNIT": "u"}, "QUOTA_UNIT requires QUOTA_PROPERTY"},
		{quota, map[string]string{"QUOTA_SEED": "1", "QUOTA_PATH": " "}, "QUOTA_PATH must be non-empty"},
		{quota, map[string]string{"QUOTA_SEED": "1", "QUOTA_PATH": " 0", "QUOTA_PROPERTY": "b"}, "QUOTA_PATH must contain colon-separated nonnegative integers"},
		{quota, map[string]string{"QUOTA_SEED": "1", "QUOTA_PATH": "0:99999999999999999999"}, "QUOTA_PATH must contain colon-separated nonnegative integers"},
		{quota, map[string]string{"QUOTA_SEED": "1", "QUOTA_PATH": "0", "QUOTA_PROPERTY": " "}, "QUOTA_PATH requires QUOTA_PROPERTY"},
		{quota, map[string]string{"QUOTA_SEED": "1", "QUOTA_PATH": "0", "QUOTA_PROPERTY": "b", "GORACLE_REPLAY": v2}, "unknown oracle property: b"},
		{quota, map[string]string{"QUOTA_SEED": "1", "QUOTA_PATH": "0", "QUOTA_PROPERTY": "a", "GORACLE_REPLAY": v2}, "goracle: a saved replay and a path replay cannot run together"},
	} {
		_, err := c.config.Parse(c.env)
		if err == nil || err.Error() != c.want {
			t.Errorf("%+v with %v: got %v, want %s", c.config, c.env, err, c.want)
		}
	}
}

func TestParseAcceptsWhatUpstreamAcceptsAndEveryPrintedSeed(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		seed uint64
	}{
		{map[string]string{"GORACLE_SEED": " 7 ", "GORACLE_DRAWN_SEED": "true", "GORACLE_REPLAY": ""}, 7},
		{map[string]string{"GORACLE_SEED": "+7", "GORACLE_DRAWN_SEED": "false"}, 7},
		{map[string]string{"GORACLE_SEED": "-1", "GORACLE_DRAWN_SEED": ""}, 1<<64 - 1},
		{map[string]string{"GORACLE_SEED": "18446744073709551615"}, 1<<64 - 1},
		{map[string]string{"GORACLE_SEED": "-9223372036854775808", "GORACLE_PATH": "0:12", "GORACLE_PROPERTY": "p", "GORACLE_UNIT": ""}, 1 << 63},
	} {
		r, err := goracle.Config{EnvPrefix: "GORACLE"}.Parse(c.env)
		if err != nil {
			t.Errorf("%v: %v", c.env, err)
			continue
		}
		if s := r.Replay().Seed; s == nil || *s != c.seed {
			t.Errorf("%v: seed %v, want %d", c.env, s, c.seed)
		}
	}
	r, err := goracle.Config{}.Parse(map[string]string{"GORACLE_SEED": "3", "GORACLE_PATH": "0:1", "GORACLE_PROPERTY": "p", "GORACLE_UNIT": "", "GORACLE_RUNS_MULTIPLIER": " 4 "})
	if err != nil {
		t.Fatal(err)
	}
	replay := r.Replay()
	if replay.Path != "0:1" || replay.Property != "p" || replay.Unit == nil || *replay.Unit != "" {
		t.Errorf("replay %+v, want path 0:1, property p and an empty unit", replay)
	}
	*replay.Seed, *replay.Unit = 9, "changed"
	if again := r.Replay(); *again.Seed != 3 || *again.Unit != "" {
		t.Error("changing a returned Replay changed the snapshot")
	}
	if n, err := r.Runs(25); n != 100 || err != nil {
		t.Errorf("Runs(25) = %d, %v under multiplier 4", n, err)
	}
	if _, err := r.Runs(math.MaxInt); err == nil {
		t.Error("Runs(math.MaxInt) under multiplier 4 did not overflow")
	}
}

func TestSkipsReplayChecksIDsThenStandsAsideFromOtherReplays(t *testing.T) {
	config := goracle.Config{Registry: []string{"a", "b"}}
	replay, err := config.Parse(map[string]string{"GORACLE_SEED": "1", "GORACLE_PATH": "0", "GORACLE_PROPERTY": "a"})
	if err != nil {
		t.Fatal(err)
	}
	plain, err := config.Parse(map[string]string{"GORACLE_SEED": "1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		r    goracle.RunConfig
		ids  []string
		skip bool
	}{
		{replay, nil, true},
		{replay, []string{"b"}, true},
		{replay, []string{"b", "a"}, false},
		{plain, nil, false},
		{plain, []string{"b"}, false},
	} {
		if skip, err := c.r.SkipsReplay(c.ids...); skip != c.skip || err != nil {
			t.Errorf("SkipsReplay(%v) = %t, %v, want %t", c.ids, skip, err, c.skip)
		}
	}
	if _, err := plain.SkipsReplay("a", "c"); err == nil || err.Error() != "unknown oracle property: c" {
		t.Errorf("an unregistered ID gave %v", err)
	}
}

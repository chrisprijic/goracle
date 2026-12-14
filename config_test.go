package goracle_test

import (
	"math"
	"testing"

	"github.com/chrisprijic/goracle"
)

func TestReplayConfiguration(t *testing.T) {
	settings := goracle.Config{EnvPrefix: "SHOP", Registry: []string{"charge"}, RetiredVariables: []string{"LEGACY"}}
	for _, env := range []map[string]string{
		{"SHOP_PATH": "0"}, {"SHOP_PROPERTY": "charge"}, {"SHOP_UNIT": "x"},
		{"SHOP_SEED": "4", "SHOP_PATH": "0", "SHOP_PROPERTY": "unknown"},
		{"SHOP_SEED": "4", "SHOP_PATH": "0:-1", "SHOP_PROPERTY": "charge"},
		{"SHOP_SEED": "4.5"}, {"SHOP_RUNS_MULTIPLIER": "0"}, {"LEGACY": ""},
	} {
		if _, err := settings.Parse(env); err == nil {
			t.Errorf("accepted invalid replay %v", env)
		}
	}
	run, err := settings.Parse(map[string]string{"SHOP_SEED": "-1", "SHOP_PROPERTY": "charge", "SHOP_PATH": "1:2", "SHOP_UNIT": "random seed: generated", "SHOP_RUNS_MULTIPLIER": "3"})
	if err != nil || run.Path != "1:2" || run.Multiplier != 3 || !run.Skips("other") || run.Skips("charge") {
		t.Fatalf("%+v %v", run, err)
	}
	for _, bad := range []goracle.Config{{EnvPrefix: "not valid"}, {Registry: []string{"a", "a"}}} {
		if _, err := bad.Parse(nil); err == nil {
			t.Errorf("allowed %+v", bad)
		}
	}
}

// Oracle Database tools own the ORACLE_ namespace. SQL*Plus reads ORACLE_PATH.
func TestForeignOracleEnvironment(t *testing.T) {
	run, err := (goracle.Config{}).Parse(map[string]string{"ORACLE_PATH": "/opt/oracle/sql", "ORACLE_HOME": "/opt/oracle", "ORACLE_SEED": "x"})
	if err != nil || run.Path != "" || run.Seed != nil {
		t.Fatalf("read another tool's variables: %+v %v", run, err)
	}
}

func TestParameterProvenance(t *testing.T) {
	run, err := (goracle.Config{}).Parse(map[string]string{"GORACLE_SEED": "31", "GORACLE_RUNS_MULTIPLIER": "3"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := run.Parameters("x", 4)
	if err != nil || p.Route() != goracle.RandomSeedRoute || p.Runs != 12 || p.Seed != 31 {
		t.Fatalf("%+v: %v", p, err)
	}
	p = goracle.FixedSeed(31)
	if p.Route() != goracle.FixedSeedRoute {
		t.Fatal("fixed seed was lost")
	}
	p.Seed++
	if p.Route() != goracle.RandomSeedRoute {
		t.Fatal("changing the seed retained fixed status")
	}
	p.Path = "0"
	if p.Route() != goracle.FixedHistoryRoute {
		t.Fatal("replay treated as a campaign")
	}
	p.Runs = 1
	p, _ = goracle.WithFixedHistories(p, []int{1, 2})
	if p.Runs != 1 {
		t.Fatal("replay ran more than one history")
	}
}

func TestDistinctDataValues(t *testing.T) {
	if v := goracle.Differs("result", "IEEE", math.NaN(), math.NaN()); v != nil {
		t.Fatal(v)
	}
	if v := goracle.Differs("result", "IEEE", 0.0, math.Copysign(0, -1)); v == nil {
		t.Fatal("sign of zero was lost")
	}
}

package protocol_test

import (
	"testing"

	"github.com/chrisprijic/goracle/internal/protocol"
)

func environment(vars map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		v, ok := vars[name]
		return v, ok
	}
}

func TestResolveReconcilesTheConfigurationWithTheCommand(t *testing.T) {
	const running = string(protocol.RunningPrefix)
	for _, c := range []struct {
		configured string
		env        map[string]string
		seed       string
	}{
		{"", nil, "GORACLE_SEED"},
		{"GORACLE", nil, "GORACLE_SEED"},
		{"QUOTA", nil, "QUOTA_SEED"},
		{"", map[string]string{running: "QUOTA"}, "QUOTA_SEED"},
		{"QUOTA", map[string]string{running: "QUOTA"}, "QUOTA_SEED"},
		{"QUOTA", map[string]string{running: ""}, "QUOTA_SEED"},
		{"A", nil, "A_SEED"},
		{"A9_", nil, "A9__SEED"},
		{"GORACLE_REPLAY", nil, "GORACLE_REPLAY_SEED"},
	} {
		p, err := protocol.Resolve(c.configured, environment(c.env))
		if err != nil {
			t.Errorf("Resolve(%q, %v): %v", c.configured, c.env, err)
		} else if got := p.Name(protocol.Seed); got != c.seed {
			t.Errorf("Resolve(%q, %v) names the seed %s, want %s", c.configured, c.env, got, c.seed)
		}
	}
}

func TestResolveRefusesConflictingInvalidAndReservedPrefixes(t *testing.T) {
	const running = string(protocol.RunningPrefix)
	for _, c := range []struct {
		configured string
		env        map[string]string
		want       string
	}{
		{"QUOTA", map[string]string{running: "TEAM"}, "the configured prefix QUOTA differs from GORACLE_RUNNING_PREFIX, which the goracle command set to TEAM"},
		{"quota", nil, `the prefix must be an upper-case name such as GORACLE (letters, digits, and underscores, starting with a letter), not "quota"`},
		{"", map[string]string{running: "9A"}, `the prefix must be an upper-case name such as GORACLE (letters, digits, and underscores, starting with a letter), not "9A"`},
		{"_A", nil, `the prefix must be an upper-case name such as GORACLE (letters, digits, and underscores, starting with a letter), not "_A"`},
		{"A-B", nil, `the prefix must be an upper-case name such as GORACLE (letters, digits, and underscores, starting with a letter), not "A-B"`},
		{"GORACLE_DRAWN", nil, "the prefix GORACLE_DRAWN is reserved, because GORACLE_DRAWN_SEED is a variable the goracle command sets"},
		{"", map[string]string{running: "GORACLE_DRAWN"}, "the prefix GORACLE_DRAWN is reserved, because GORACLE_DRAWN_SEED is a variable the goracle command sets"},
	} {
		_, err := protocol.Resolve(c.configured, environment(c.env))
		if err == nil || err.Error() != c.want {
			t.Errorf("Resolve(%q, %v) = %v, want %s", c.configured, c.env, err, c.want)
		}
	}
}

func TestTheZeroPrefixNamesTheDefaultVariables(t *testing.T) {
	var p protocol.Prefix
	if got := p.Name(protocol.RunsMultiplier); got != "GORACLE_RUNS_MULTIPLIER" {
		t.Errorf("zero prefix names %s, want GORACLE_RUNS_MULTIPLIER", got)
	}
}

package goracle

import "testing"

// The seeds are what upstream's calibrationSeed (oracle-property.ts line
// 1865) returns under Node. A name outside ASCII tells code points from
// bytes, and one outside the Basic Multilingual Plane tells them from
// UTF-16 units.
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

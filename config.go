package goracle

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Config sets the process-wide replay vocabulary before any property runs.
// A nil Registry allows every property. An empty non-nil one allows none.
type Config struct {
	EnvPrefix                  string
	Registry, RetiredVariables []string
}

// RunConfig is a snapshot of the active replay and campaign settings.
type RunConfig struct {
	fixed                                                   *uint64
	Seed                                                    *uint64
	Path, Property, Unit, Calibration, Witness, WitnessMode string
	Multiplier                                              int
}

func (r RunConfig) Skips(properties ...string) bool {
	return r.Path != "" && !slices.Contains(properties, r.Property)
}

func (r RunConfig) Runs(base int) (int, error) {
	if base < 0 || r.Multiplier < 1 || base > int(^uint(0)>>1)/r.Multiplier {
		return 0, fmt.Errorf("invalid campaign size %d x %d", base, r.Multiplier)
	}
	if r.Path != "" {
		return 1, nil
	}
	return base * r.Multiplier, nil
}

var prefixPattern = regexp.MustCompile("^[A-Z][A-Z0-9_]*$")
var pathPattern = regexp.MustCompile("^[0-9]+(:[0-9]+)*$")

func (c Config) prefix() string {
	if c.EnvPrefix == "" {
		return "GORACLE"
	}
	return c.EnvPrefix
}

func (c Config) registered(id string) error {
	if c.Registry != nil && !slices.Contains(c.Registry, id) {
		return fmt.Errorf("unknown oracle property: %s", id)
	}
	return nil
}

// Parse validates a supplied environment without changing any process settings.
func (c Config) Parse(env map[string]string) (RunConfig, error) {
	prefix := c.prefix()
	var r RunConfig
	if !prefixPattern.MatchString(prefix) {
		return r, fmt.Errorf("invalid environment prefix %q", prefix)
	}
	seen := map[string]bool{}
	for _, id := range c.Registry {
		if id == "" || seen[id] {
			return r, fmt.Errorf("empty or duplicate oracle property: %q", id)
		}
		seen[id] = true
	}
	for _, key := range c.RetiredVariables {
		if _, exists := env[key]; exists {
			return r, fmt.Errorf("retired replay variable %s is set", key)
		}
	}
	prefix += "_"
	r.Multiplier = 1
	if v, ok := env[prefix+"RUNS_MULTIPLIER"]; ok {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return r, fmt.Errorf("%sRUNS_MULTIPLIER must be a positive integer", prefix)
		}
		r.Multiplier = n
	}
	r.Calibration = env[prefix+"CALIBRATION"]
	r.Witness = env[prefix+"REPLAY_WITNESS"]
	r.WitnessMode = env[prefix+"REPLAY_WITNESS_MODE"]
	if s, ok := env[prefix+"SEED"]; ok {
		n, err := strconv.ParseUint(s, 10, 64)
		if strings.HasPrefix(s, "-") {
			var signed int64
			signed, err = strconv.ParseInt(s, 10, 64)
			n = uint64(signed)
		}
		if err != nil {
			return r, fmt.Errorf("%sSEED must be an integer", prefix)
		}
		r.Seed = &n
	}
	path, hasPath := env[prefix+"PATH"]
	prop, hasProp := env[prefix+"PROPERTY"]
	unit, hasUnit := env[prefix+"UNIT"]
	switch {
	case hasPath && r.Seed == nil:
		return r, fmt.Errorf("%sPATH requires %sSEED", prefix, prefix)
	case hasPath && !pathPattern.MatchString(path):
		return r, fmt.Errorf("%sPATH needs colon-separated nonnegative integers", prefix)
	case hasPath && strings.TrimSpace(prop) == "":
		return r, fmt.Errorf("%sPATH requires %sPROPERTY", prefix, prefix)
	case hasProp && !hasPath:
		return r, fmt.Errorf("%sPROPERTY requires %sPATH", prefix, prefix)
	case hasUnit && (!hasProp || unit == ""):
		return r, fmt.Errorf("%sUNIT requires a unit name and %sPROPERTY", prefix, prefix)
	}
	if hasPath {
		for _, n := range strings.Split(path, ":") {
			if _, err := strconv.ParseUint(n, 10, 31); err != nil {
				return r, fmt.Errorf("%sPATH segment out of range", prefix)
			}
		}
	}
	if hasProp {
		if err := c.registered(prop); err != nil {
			return r, err
		}
		r.Path, r.Property, r.Unit = path, prop, unit
	}
	return r, nil
}

var settings struct {
	sync.Mutex
	config Config
	run    *RunConfig
	read   bool
}

func currentEnvironment() map[string]string {
	env := map[string]string{}
	for _, entry := range os.Environ() {
		k, v, _ := strings.Cut(entry, "=")
		env[k] = v
	}
	return env
}

// Configure validates the entire selection before installing it. A new
// selection cannot strand tests that already acted on the previous one.
func Configure(c Config) error {
	r, err := c.Parse(currentEnvironment())
	if err != nil {
		return err
	}
	settings.Lock()
	defer settings.Unlock()
	if settings.read {
		prev := settings.run
		if settings.config.prefix() != c.prefix() || !slices.Equal(settings.config.Registry, c.Registry) || (settings.config.Registry == nil) != (c.Registry == nil) ||
			prev.Path != r.Path || prev.Unit != r.Unit || prev.Property != r.Property || prev.Calibration != r.Calibration ||
			(prev.Seed == nil) != (r.Seed == nil) || prev.Seed != nil && *prev.Seed != *r.Seed {
			return fmt.Errorf("Configure would change a selection already read")
		}
	}
	c.Registry = slices.Clone(c.Registry)
	c.RetiredVariables = slices.Clone(c.RetiredVariables)
	settings.config, settings.run = c, &r
	return nil
}

func configFor(id string) (RunConfig, error) {
	settings.Lock()
	defer settings.Unlock()
	if settings.run == nil {
		settings.config.EnvPrefix = os.Getenv("GORACLE_RUNNING_PREFIX")
		r, err := settings.config.Parse(currentEnvironment())
		if err != nil {
			return r, err
		}
		settings.run = &r
	}
	settings.read = true
	r := *settings.run
	if r.Seed != nil {
		if os.Getenv("GORACLE_DRAWN_SEED") != "true" {
			r.fixed = r.Seed
		}
		seed := *r.Seed
		r.Seed = &seed
	}
	if id != "" {
		return r, settings.config.registered(id)
	}
	return r, nil
}

func ReadRunConfig() (RunConfig, error) { return configFor("") }

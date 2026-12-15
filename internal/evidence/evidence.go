package evidence

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/chrisprijic/goracle/route"
)

type Record struct {
	Test                       string
	File, Property, Unit, Path string
	Route                      route.Route
	Seed                       uint64
	Histories                  int
	Checkpoint                 string
	Work, Ratio                uint64
	Clocked                    bool
	Hits, Infected             map[string]bool
	Branches                   map[string]uint8
	Operands                   map[string][]string
	Owns                       []string
	Digest                     string
	Kind, Law, Detail          string
	Comparison                 string `json:",omitempty"`
	Authority                  string `json:",omitempty"`
	Statement                  string `json:",omitempty"`
	Limits                     string `json:",omitempty"`
	History                    string `json:",omitempty"`
	// Difference is the broken law's difference, with both sides of its
	// comparison when the violation has them.
	Difference string `json:",omitempty"`
	// Replay is what the failure's Replay line selects, if it prints one.
	Replay *Replay `json:",omitempty"`
	// Prefix is the replay prefix the declaration reads outside the
	// goracle command: its Config's EnvPrefix, or GORACLE.
	Prefix string
}

// Replay is what a Replay line selects: the history at Path in the stream
// of Seed, judged by the random unit Unit, which runs as the test Test.
type Replay struct {
	Test, Unit, Path string
	Seed             uint64
}

func (r Record) Write(dir string) error {
	file, err := os.CreateTemp(dir, "record-*.partial")
	if err != nil {
		return err
	}
	if err = errors.Join(json.NewEncoder(file).Encode(r), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), file.Name()+".json")
}

func Read(dir string) (map[string]Record, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	records := make(map[string]Record)
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		var r Record
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, err
		}
		if _, ok := records[r.Test]; ok {
			return nil, fmt.Errorf("duplicate evidence for %q", r.Test)
		}
		records[r.Test] = r
	}
	return records, nil
}

func Pattern(test string) string {
	parts := strings.Split(test, "/")
	for i, s := range parts {
		parts[i] = "^" + regexp.QuoteMeta(s) + "$"
	}
	return strings.Join(parts, "/")
}

package evidence

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type Record struct {
	Test                       string
	File, Property, Unit, Path string
	Route                      Route
	Seed                       uint64
	Histories                  int
	Reach                      map[string]int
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
	// Replay is what the failure's Replay line selects, if it prints one.
	Replay *Replay `json:",omitempty"`
	Token  string  `json:",omitempty"`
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

type Witness struct {
	Version                    int `json:",omitempty"`
	Test                       string
	File, Property, Unit, Path string
	Seed                       uint64
	History                    json.RawMessage
	Enters                     []string
}

func (w Witness) Token() string {
	data, err := json.Marshal(w)
	if err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(data)
}

func Decode(token string) (Witness, error) {
	var w Witness
	data, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return w, err
	}
	if err := json.Unmarshal(data, &w); err != nil {
		return w, err
	}
	if w.Version != 0 && w.Version != 1 {
		return w, fmt.Errorf("unsupported witness version %d", w.Version)
	}
	if w.Test == "" || len(w.History) == 0 {
		return w, fmt.Errorf("incomplete replay input")
	}
	return w, nil
}

func Pattern(test string) string {
	parts := strings.Split(test, "/")
	for i, s := range parts {
		parts[i] = "^" + regexp.QuoteMeta(s) + "$"
	}
	return strings.Join(parts, "/")
}

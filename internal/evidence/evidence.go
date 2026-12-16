package evidence

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chrisprijic/goracle/route"
)

// Key names one unit: the test file of its Run call, as a printed command
// names it, its test's full name and its raw name. A moved declaration or a
// renamed subtest is another unit.
type Key struct {
	File, Test, Unit string
}

// Phase says which of its process's records a record is.
type Phase string

const (
	// Active is what a unit publishes when it starts and when it is cut,
	// so that its process can end inside it and still name it. The next
	// unit's replaces it.
	Active Phase = "active"
	// Verdict is a law violation a unit accepted, written when it accepted
	// it, before any shrink, so that a later cut, hang or crash cannot
	// erase it, as upstream's early rows do (oracle-gaps/capture-setup.mjs
	// lines 1004 to 1018).
	Verdict Phase = "verdict"
	// Final is what a unit found, written once it ends.
	Final Phase = "final"
	// Startup holds the sites reached outside every unit of the process,
	// such as by a package's initializers. Each unit rewrites it.
	Startup Phase = "startup"
)

// Record is one record of a unit's evidence, or the startup record of its
// process. The goracle command classifies a mutant by them, and bug-search
// reads its failures from them.
type Record struct {
	Key
	Phase Phase
	// Seq numbers the process's units in the order they started.
	Seq            uint64
	Property, Path string
	Route          route.Route
	Seed           uint64
	Histories      int
	Checkpoint     string
	Work, Ratio    uint64
	Clocked        bool
	// Cut says the unit's work passed its limit, which ended the unit
	// with a violation of bounded work.
	Cut               bool `json:",omitempty"`
	Hits, Infected    map[string]bool
	Branches          map[string]uint8
	Operands          map[string][]string
	Owns              []string
	Digest            string
	Kind, Law, Detail string
	Comparison        string `json:",omitempty"`
	Authority         string `json:",omitempty"`
	Statement         string `json:",omitempty"`
	Limits            string `json:",omitempty"`
	History           string `json:",omitempty"`
	// Difference is the broken law's difference, with both sides of its
	// comparison when the violation has them.
	Difference string `json:",omitempty"`
	// Replay is what the failure's Replay line selects, if it prints one.
	Replay *Replay `json:",omitempty"`
	// Prefix is the replay prefix the declaration reads outside the
	// goracle command: its Config's EnvPrefix, or GORACLE.
	Prefix string
	// Leaked says a goroutine outlived the unit, the first unit of its
	// process that one outlived. It may run in every later unit, so their
	// work is Clocked.
	Leaked bool `json:",omitempty"`
}

// Replay is what a Replay line selects: the history at Path in the stream
// of Seed, judged by the random unit Unit, which runs as the test Test.
type Replay struct {
	Test, Unit, Path string
	Seed             uint64
}

// Write saves r in dir whole, or not at all: an active or startup record
// replaces the process's one, and a verdict or final record adds a file.
func (r Record) Write(dir string) error {
	file, err := os.CreateTemp(dir, "*.partial")
	if err != nil {
		return err
	}
	if err = errors.Join(json.NewEncoder(file).Encode(r), file.Close()); err != nil {
		return err
	}
	name := file.Name() + ".json"
	if r.Phase == Active || r.Phase == Startup {
		name = filepath.Join(dir, string(r.Phase)+".json")
	}
	return os.Rename(file.Name(), name)
}

// Unit is one unit's evidence: the record that says how it ended, which
// is its final record, or its active one when its process ended inside
// it, and the verdicts it accepted before then.
type Unit struct {
	Record
	Verdicts []Record
}

// Read returns each unit that dir holds evidence of, in Seq order, and the
// startup record. Two final records of one unit, and a verdict of no unit,
// are errors.
func Read(dir string) (units []Unit, startup Record, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, startup, err
	}
	at := make(map[Key]int)
	var verdicts []Record
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, startup, err
		}
		var r Record
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, startup, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		i, ok := at[r.Key]
		switch {
		case r.Phase == Startup:
			startup = r
		case r.Phase == Verdict:
			verdicts = append(verdicts, r)
		case !ok:
			at[r.Key] = len(units)
			units = append(units, Unit{Record: r})
		case r.Phase == Final && units[i].Phase == Final:
			return nil, startup, fmt.Errorf("two final records of %s in %s", r.Test, dir)
		case r.Phase == Final:
			units[i].Record = r
		}
	}
	for _, v := range verdicts {
		i, ok := at[v.Key]
		if !ok {
			return nil, startup, fmt.Errorf("a verdict of %s in %s, which has no record of its unit", v.Test, dir)
		}
		units[i].Verdicts = append(units[i].Verdicts, v)
	}
	slices.SortFunc(units, func(a, b Unit) int { return cmp.Compare(a.Seq, b.Seq) })
	return units, startup, nil
}

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/internal/reuse"
)

// A report is results.json: the run's identity and options, the baseline,
// and one result per mutant, under upstream's names (check.mjs lines 3756
// to 3794). Omitted and Findings are Go's own: test files that did not
// compile, and the law violations of the unchanged code.
type report struct {
	Run         identity             `json:"run"`
	Options     settings             `json:"options"`
	Provisional bool                 `json:"provisional"`
	Omitted     []string             `json:"omitted,omitempty"`
	Findings    []evidence.Record    `json:"findings"`
	Baseline    []evidence.Record    `json:"baseline"`
	Excluded    map[string]exclusion `json:"excluded"`
	Evidence    totals               `json:"evidence"`
	Results     []result             `json:"results"`
	judgedOnly  string               // the --diff-base note
	loadError   string               // why the omitted test files did not compile
}

// An identity names a run by what decides its results, so the same inputs
// give the same id, and says what it read (check.mjs lines 3880 to 3920).
type identity struct {
	ID     string `json:"id"`
	Inputs string `json:"inputs"`
}

// settings are the options a report records, by upstream's names
// (args.mjs lines 300 to 360).
type settings struct {
	Pkg         string   `json:"pkg"`
	EnvPrefix   string   `json:"envPrefix"`
	Daemon      bool     `json:"daemon"`
	NoStore     bool     `json:"noStore"`
	NoMutants   bool     `json:"noMutants"`
	Ordinary    bool     `json:"ordinary"`
	Contexts    int      `json:"contexts"`
	Sources     []string `json:"sources"`
	Seed        uint64   `json:"seed"`
	DrawnSeed   bool     `json:"drawnSeed,omitempty"`
	DiffBase    *commit  `json:"diffBase,omitempty"`
	Out         string   `json:"out"`
	Only        []string `json:"only,omitzero"`
	GapsOf      string   `json:"gapsOf,omitempty"`
	Sample      int      `json:"sample,omitempty"`
	AuditReuse  float64  `json:"auditReuse,omitempty"`
	TestTimeout int64    `json:"testTimeout"`
	HangLimit   int64    `json:"hangLimit"`
	Pool        string   `json:"pool"`
	Mutants     string   `json:"mutants,omitempty"`
	Config      string   `json:"config,omitempty"`
}

// A commit is what --diff-base names and the commit it named when the
// check ran, as upstream records it (args.mjs lines 294 to 299).
type commit struct {
	Rev    string `json:"rev"`
	Commit string `json:"commit"`
}

func (o options) settings() settings {
	s := settings{
		Pkg: o.pkg, EnvPrefix: o.prefix, Daemon: o.daemon, NoStore: o.noStore, NoMutants: o.noMutants, Ordinary: o.ordinary,
		Contexts: o.contexts, Sources: o.sources, Seed: o.seed, DrawnSeed: !o.explicitSeed, Out: o.out,
		Only: o.only, GapsOf: o.gapsOf, Sample: o.sample, AuditReuse: o.audit,
		TestTimeout: o.timeout.Milliseconds(), HangLimit: o.hang.Milliseconds(), Pool: o.pool,
		Mutants: o.mutants, Config: o.config,
	}
	if o.diffBase != "" {
		s.DiffBase = &commit{o.diffBase, o.diffCommit}
	}
	return s
}

// seed is the seed as a report says it, marked when no --seed set it.
func (s settings) seed() string {
	if s.DrawnSeed {
		return fmt.Sprintf("%d (drawn)", s.Seed)
	}
	return fmt.Sprint(s.Seed)
}

// identity hashes this executable, the source and test files by name, the
// authored mutants, and the options that decide results, among them
// whether the check drew its seed and the commit --diff-base named. The
// output directory, the daemon, the store, --gaps-of and the reuse audit
// change how a result is produced, never the result, so they are left out.
func (r *runner) identity(authored []mutation, oracleFiles int) (identity, error) {
	tests, err := filepath.Glob(filepath.Join(r.pkg, "*_test.go"))
	if err != nil {
		return identity{}, err
	}
	files := slices.Clone(tests)
	for _, name := range r.sources {
		files = append(files, filepath.Join(r.pkg, name))
	}
	slices.Sort(files)
	code, err := reuse.CodeIdentity()
	if err != nil {
		return identity{}, err
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00", code)
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			return identity{}, err
		}
		fmt.Fprintf(h, "%s\x00%s\x00", filepath.Base(file), b)
	}
	decisive := r.settings()
	decisive.Pkg, decisive.Out, decisive.Daemon, decisive.NoStore, decisive.Mutants, decisive.GapsOf, decisive.AuditReuse = "", "", false, false, "", "", 0
	enc := json.NewEncoder(h)
	if err := errors.Join(enc.Encode(authored), enc.Encode(decisive)); err != nil {
		return identity{}, err
	}
	inputs := fmt.Sprintf("%d source files, %d oracle files, %d ordinary test files, %d authored mutants, seed %s, pool %s", len(r.sources), oracleFiles, len(tests)-oracleFiles, len(authored), decisive.seed(), r.pool)
	if len(r.only) > 0 || r.gapsOf != "" || r.sample != 0 || r.diffBase != "" {
		inputs += "; a partial run (--only, --sample, or --diff-base)"
	}
	return identity{ID: fmt.Sprintf("%x", h.Sum(nil))[:12], Inputs: inputs}, nil
}

// tally counts the killed, the gaps and the uncovered among the results.
func (r report) tally() (killed, gaps, uncovered int) {
	for _, m := range r.Results {
		switch m.Outcome {
		case outcomeKilled:
			killed++
		case outcomeUncovered:
			uncovered++
		default:
			gaps++
		}
	}
	return killed, gaps, uncovered
}

// totals counts how the results were produced: mutants judged from stored
// runs, from runs of this check, and from the baseline alone since they
// changed no value in it, and the audit when --audit-reuse ran one.
// Upstream counts units where these count mutants.
type totals struct {
	Reused    int `json:"reused"`
	Computed  int `json:"computed"`
	Unchanged int `json:"unchanged"`
	*Audit
}

// Audit counts the stored mutants that --audit-reuse judged again from fresh
// runs, with each whose class or outcome differed.
type Audit struct {
	Audited  int        `json:"audited"`
	Differed []differed `json:"differed"`
}

// differed is a mutant whose stored runs gave another class or outcome than
// its fresh runs.
type differed struct {
	ID       string  `json:"id"`
	Stored   outcome `json:"stored"`
	Computed outcome `json:"computed"`
}

type work struct {
	Test   string `json:"test"`
	Before uint64 `json:"before"`
	After  uint64 `json:"after"`
	Bound  string `json:"bound"`
}

// A cut is how far an operator mutant's runs got when its time ran out: they
// ended Ran of the Of units that reached it and that they run.
type cut struct {
	Ran int `json:"ran"`
	Of  int `json:"of"`
}

type result struct {
	mutation
	Outcome    outcome  `json:"outcome"`
	Class      outcome  `json:"class,omitempty"`
	Owners     []string `json:"owners"`
	Test       string   `json:"test,omitempty"`
	Law        string   `json:"law,omitempty"`
	By         []string `json:"by,omitempty"`
	Laws       []string `json:"laws,omitempty"`
	RandomAlso bool     `json:"randomAlso,omitempty"`
	BlockedBy  []string `json:"blockedBy,omitempty"`
	FailedBy   []string `json:"failedBy,omitempty"`
	Detected   outcome  `json:"detectedOutcome,omitempty"`
	Changed    []string `json:"changedTests,omitempty"`
	Operands   []string `json:"operands,omitempty"`
	InfectedBy string   `json:"infectedBy,omitempty"`
	Wanted     string   `json:"wanted,omitempty"`
	Work       *work    `json:"work,omitempty"`
	Cut        *cut     `json:"cut,omitempty"`
	Detail     string   `json:"detail,omitempty"`
	Ordinary   []string `json:"ordinary,omitempty"`
	// untracked keeps the row out of the store. A run behind it has unknown inputs.
	untracked bool
	// listed says an owner lists the mutant's code, so anything but a kill
	// is a gap.
	listed bool
}

func (m result) gap() bool { return m.Outcome != outcomeKilled && m.Outcome != outcomeUncovered }

// category is the class of a gap, or else its outcome. An uncovered mutant
// keeps its class, and reads as uncovered.
func (m result) category() outcome {
	if m.Class != "" && m.Outcome != outcomeUncovered {
		return m.Class
	}
	return m.Outcome
}

var explanations = map[outcome]string{
	outcomeKilled:            "A reproducible behavioral law rejected this fault.",
	outcomeUncovered:         "No oracle property lists this code, and no property that reaches it through a static call tree kills this mutant. This is uncovered design, not an enforcement gap. Decide whether to design its guarantees now; never narrow an `Owns` list to remove a gap.",
	outcomeUnreached:         "Add a history that executes this site.",
	outcomeBlocked:           "Fix the failing baseline before judging the change.",
	classNotJudged:           "An observation changed. Compare it with the model.",
	classNotInfected:         "The operands never distinguished the operators. Try the boundary.",
	classNotObserved:         "The decision changed. Record its public consequence.",
	classNotDistinguished:    "Add a history or observation that distinguishes this edit.",
	classBranchNeverTaken:    "Exercise the missing branch.",
	classIndeterminate:       "A stable verdict could not be established. Check determinism.",
	classOutsideAnnotation:   "Only inputs outside the type contract distinguish the edit.",
	classDeadCode:            "Check whether this code can be removed.",
	classExtraWork:           "The same result required more operations. Review the suggested Work.Ratio.",
	outcomeFrameworkError:    "Only a self-check failed. Add a behavioral law.",
	outcomeAgreementOnlyKill: "A probe prediction changed. Check the public outcome.",
	outcomeRandomOnlyKill:    "Preserve this counterexample as a fixed case.",
	outcomeUnregisteredKill:  "Register a reproducible route.",
	outcomeTimeout:           "The tests ran past a time limit before a law rejected the change. Give the property a named history that reaches this code sooner, bound the run of the owner tests so that they end, and let a law reject a run that does not end.",
	outcomeSetupError:        "Inspect setup or compilation errors.",
	outcomeCrashed:           "Record the production error and decide it in the check.",
	outcomeDoesNotApply:      "The authored text must match exactly once.",
}

func codeSpan(s string) string {
	fence := "`"
	for strings.Contains(s, fence) {
		fence += "`"
	}
	return fence + " " + s + " " + fence
}
func (r report) write(dir string) error {
	var md strings.Builder
	md.WriteString("# Oracle gaps\n\n## Unchanged code\n")
	if len(r.Findings) == 0 {
		md.WriteString("\nNo behavioral violation recorded on the plain run. Check baseline exclusions and the scope of the laws.\n")
	} else {
		md.WriteString("\nReplay these observations and verify the expected behavior with the maintainer before diagnosing a production bug.\n")
		for _, f := range r.Findings {
			authority := f.Authority
			if authority == "" {
				authority = "Unspecified. Confirm the intended result."
			}
			fmt.Fprintf(&md, "\n- %s %s failed %s at %s. %s\n  Authority: %s\n", f.Comparison, codeSpan(f.Test), codeSpan(f.Law), codeSpan(f.Checkpoint), f.Statement, authority)
			if f.Limits != "" {
				fmt.Fprintf(&md, "  Limits: %s\n", f.Limits)
			}
			if f.Detail != "" {
				fmt.Fprintf(&md, "\n```text\n%s\n```\n", f.Detail)
			}
		}
	}
	killed, gaps, uncovered := r.tally()
	fmt.Fprintf(&md, "\n## Mutation testing\n\n%d mutations, %d killed, %d gaps, %d uncovered (warnings). Seed %s.\n\nThese counts measure detection of injected changes. They do not count production bugs.\n", len(r.Results), killed, gaps, uncovered, r.Options.seed())
	if r.Provisional {
		md.WriteString("\nProvisional. Some baseline tests cannot judge changes.\n")
	}
	if o := r.Options; len(o.Only) > 0 || o.GapsOf != "" || o.Sample != 0 || o.DiffBase != nil {
		md.WriteString("\nThis run covers a selection of mutations.\n")
	}
	if r.judgedOnly != "" {
		fmt.Fprintf(&md, "\n%s.\n", r.judgedOnly)
	}
	md.WriteString("\n## Baseline\n")
	baseline := map[string]evidence.Record{}
	for _, name := range r.Omitted {
		fmt.Fprintf(&md, "\n- Could not compile %s.\n", codeSpan(name))
	}
	for _, record := range r.Baseline {
		baseline[record.Test] = record
		state := "pass"
		if why := r.Excluded[record.Test]; why != "" {
			state = string(why)
		}
		fmt.Fprintf(&md, "\n- `%s` (%s) %s\n", record.Test, record.Route, state)
		if record.Leaked {
			fmt.Fprintf(&md, "\n`%s` left a goroutine running, so work limits are off for the later units of its test process, and this check neither reuses nor stores results. Join every goroutine a unit starts, and call CloseIdleConnections on an HTTP client that outlives the unit.\n", record.Test)
		}
		if record.Detail != "" {
			fmt.Fprintf(&md, "\n```text\n%s\n```\n", record.Detail)
		}
	}
	for _, m := range r.Results {
		fmt.Fprintf(&md, "\n## %s at %s in %s\n\nChanged %s to %s. %s\n\nKey %s\n", m.category(), codeSpan(m.ID), codeSpan(m.Function), codeSpan(m.Original), codeSpan(m.Replacement), explanations[m.category()], codeSpan(m.Key))
		if m.Intent != "" {
			fmt.Fprintf(&md, "\n%s (%s)\n", m.Intent, m.Author)
		}
		if m.Law != "" {
			fmt.Fprintf(&md, "\nTest `%s`, law `%s`.\n", m.Test, m.Law)
		}
		if rec, ok := baseline[m.Test]; ok && (m.Outcome == outcomeTimeout || m.Detected == outcomeTimeout) {
			after := ""
			if m.Cut != nil {
				after = fmt.Sprintf(" after %d of %d reaching tests", m.Cut.Ran, m.Cut.Of)
			}
			fmt.Fprintf(&md, "\nThe limit ended it in %s%s. Time that test with no mutant.\n\n```text\n%s\n```\n", codeSpan(m.Test), after, evidence.NewCommand(nil, evidence.Pattern(m.Test), rec.File).Lines("replay"))
		}
		if len(m.Changed) > 0 {
			fmt.Fprintf(&md, "\nChanged observations in %s.\n", strings.Join(m.Changed[:min(len(m.Changed), 3)], ", "))
		}
		if len(m.BlockedBy) > 0 {
			fmt.Fprintf(&md, "\nWaiting for %s.\n", strings.Join(m.BlockedBy, ", "))
		}
		if len(m.FailedBy) > 0 {
			var laws []string
			for _, name := range m.FailedBy {
				laws = append(laws, codeSpan(name))
			}
			fmt.Fprintf(&md, "\nReached by failing laws (not kills): %s.\n", strings.Join(laws, ", "))
		}
		if m.Detected != "" {
			fmt.Fprintf(&md, "\nReached outcome (not a kill): %s.\n", m.Detected)
		}
		if m.Work != nil {
			fmt.Fprintf(&md, "\n%s used %d operations before and %d after. Suggested Work.Ratio %s.\n", m.Work.Test, m.Work.Before, m.Work.After, m.Work.Bound)
		}
		if len(m.Operands) > 0 {
			fmt.Fprintf(&md, "\nObserved %s.\n", strings.Join(m.Operands, ", "))
		}
		if m.Wanted != "" {
			fmt.Fprintf(&md, "\nMissing condition result `%s`.\n", m.Wanted)
		}
		if len(m.Ordinary) > 0 {
			fmt.Fprintf(&md, "\nOrdinary tests caught the change in %s.\n", strings.Join(m.Ordinary, ", "))
		}
		if m.Detail != "" {
			fmt.Fprintf(&md, "\n```text\n%s\n```\n", m.Detail)
		}
	}
	counts := map[string]int{}
	for _, m := range r.Results {
		if m.Outcome == outcomeKilled {
			for _, law := range m.Laws {
				counts[law]++
			}
		}
	}
	if len(counts) > 0 {
		md.WriteString("\n## Kills by law\n")
		for _, law := range names(counts) {
			fmt.Fprintf(&md, "\n- %s caught %d changes.\n", law, counts[law])
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "summary.md"), []byte(md.String()), 0600); err != nil {
		return err
	}
	// Keys and code keep their characters, as upstream's JSON.stringify
	// writes them, rather than HTML escapes.
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(r); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "results.json"), b.Bytes(), 0600)
}

func names[T any](m map[string]T) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

# Model styles in Go

`goracle-design` step 3 lists six model styles in order. Use the first
that can state the law. Each example uses a made-up domain: copy the shape.

Two rules hold for every style:

- **Each model rule is one sentence of the law.** A reviewer can point from a
  sentence of `Law.Statement` to the rule that enforces it, and back.
- **Legality is not the model.** If `Generated.Arbitrary` needs state to
  pick legal actions (counts, phases, open handles), track it in the
  generator, such as a `gen.Chain` step. The model stays a pure function
  from the history to the expected trace.

## 1. A pure function of the history

The default. The expected observation is a formula over the history.

Law: "A page holds the rows that match the tag, sorted by ID, from
`Offset`, at most `Limit` rows."

```go
type Row struct {
	ID  int
	Tag string
}

type Page struct {
	Rows          []Row
	Tag           string
	Offset, Limit int
}

func expectedPage(p Page) []int {
	ids := []int{}
	for _, r := range p.Rows {
		if r.Tag == p.Tag {
			ids = append(ids, r.ID)
		}
	}
	slices.Sort(ids)
	from := min(p.Offset, len(ids))
	return ids[from:min(from+p.Limit, len(ids))]
}
```

The model ignores how production finds the rows. A formula also forces the
edges into the open: an `Offset` past the end and a `Limit` of 0 both give an
empty page.

## 2. A naive reference structure

For a data structure with a simple abstract view. Keep a plain copy of that
view, and compare it with what production shows at each checkpoint.

Law: "A cache of capacity n keeps the n most recently used keys. `Get`
returns the stored value of a kept key, and reports a miss otherwise."

```go
type CacheAction struct {
	Set   bool
	Key   string
	Value int
}

type Read struct {
	Value int
	Hit   bool
}

func expectedReads(capacity int, actions []CacheAction) []Read {
	order := []string{} // least to most recently used
	values := map[string]int{}
	touch := func(k string) {
		order = slices.DeleteFunc(order, func(o string) bool { return o == k })
		order = append(order, k)
	}
	reads := []Read{}
	for _, a := range actions {
		if a.Set {
			values[a.Key] = a.Value
			touch(a.Key)
			if len(order) > capacity {
				delete(values, order[0])
				order = order[1:]
			}
			continue
		}
		v, ok := values[a.Key]
		if ok {
			touch(a.Key)
		}
		reads = append(reads, Read{v, ok})
	}
	return reads
}
```

The driver records only what the contract exposes: each `Get` result. If the
contract also promises iteration order, the driver records the key order at
the same checkpoint.

## 3. A transition table for a lifecycle

When the law names phases. Each row is one rule with its authority. Reach is
the set of rows that fired, so transition coverage is measured.

Law: "A connection opens only from idle. A failure while connecting returns
it to idle. Closing is final."

```go
type Phase string

type Rule struct {
	ID        string
	From      []Phase
	Event     string
	To        Phase
	Authority string
}

var lifecycle = []Rule{
	{"connect", []Phase{"idle"}, "connect", "connecting", "README, Lifecycle"},
	{"connected", []Phase{"connecting"}, "connected", "open", "README, Lifecycle"},
	{"fail", []Phase{"connecting"}, "fail", "idle", "README, Lifecycle"},
	{"close", []Phase{"idle", "connecting", "open"}, "close", "closed", "README, Lifecycle"},
}

func expectedPhases(events []string) (phases []Phase, fired []string) {
	phase := Phase("idle")
	for _, e := range events {
		i := slices.IndexFunc(lifecycle, func(r Rule) bool {
			return r.Event == e && slices.Contains(r.From, phase)
		})
		if i >= 0 { // no row: the event has no effect in this phase
			phase = lifecycle[i].To
			fired = append(fired, lifecycle[i].ID)
		}
		phases = append(phases, phase)
	}
	return phases, fired
}
```

Return each fired row ID from `Reached`, which can rerun the table on the
plan, or count the IDs in `Measured`. A row that never
fires shows a missing history, or a rule the law does not need.

## 4. A pure step function

For a stateful API whose answers depend on earlier calls, without named
phases. The step handles every legal action, with one `switch`.

Law: "A withdrawal succeeds only when it does not exceed the balance. A
deposit always succeeds. Each call returns the new balance, or a rejection."

```go
type Op struct {
	Kind   string // "deposit" or "withdraw"
	Amount int
}

type Result struct {
	Balance  int
	Rejected bool
}

func step(balance int, op Op) (int, Result) {
	switch op.Kind {
	case "deposit":
		return balance + op.Amount, Result{Balance: balance + op.Amount}
	case "withdraw":
		if op.Amount <= balance {
			return balance - op.Amount, Result{Balance: balance - op.Amount}
		}
	}
	return balance, Result{Balance: balance, Rejected: true}
}
```

A rejected withdrawal is an expected result, not an illegal history, so the
generator produces it.

## 5. Relations between runs

State which transformation is legal and what result it preserves. Generate
one history containing every choice needed to replay the pair. The driver
builds both inputs before either call, runs each against fresh equivalent
state and records the two outcomes at their own checkpoints. The model
returns `struct{}` and the check compares the two recorded values. See the [reversal example](../../../examples/queryids/queryids_oracle_test.go).

Law: "`Parse(Format(v))` equals `v` for every value in the domain."

```go
type Value struct {
	Name string
	Tags []string
}

func roundTripCheck(_ Value, trace goracle.Trace, _ struct{}) *goracle.Violation {
	original, parsed := goracle.Observed[Value](trace, "original"), goracle.Observed[Value](trace, "parsed")
	if len(original) != 1 || len(parsed) != 1 {
		return &goracle.Violation{Checkpoint: "parsed", Difference: "the driver did not record both values"}
	}
	return goracle.Differs("parsed", "", parsed[0], original[0])
}
```

A relation can hold for a useless implementation: a `Format` that returns
`""` and a `Parse` that returns a fixed value satisfy many symmetries. Each
relation needs calibrations that show it fails, such as a trace whose parsed
tags lose an empty string (`[""]` becomes `[]`) or split one tag in two.

Other useful relations: an incremental result equals a recompute, and the
order of independent updates does not change the final state.

## 6. An allowed set of outcomes

When the contract leaves a choice open, predict every allowed outcome, cite
the clause for each, and accept any member.

Law: "After `Save`, the store notifies `written` and `indexed`, in either
order (README, Events: the two listeners are independent)."

```go
// README, Events: the two listeners are independent, so both orders hold.
var allowedNotices = [][]string{
	{"written", "indexed"},
	{"indexed", "written"},
}

// One Save records exactly one notices observation.
func noticesCheck(_ struct{}, got goracle.Trace, _ struct{}) *goracle.Violation {
	seen := goracle.Observed[[]string](got, "notices")
	if len(seen) != 1 || !slices.ContainsFunc(allowedNotices, func(a []string) bool { return slices.Equal(a, seen[0]) }) {
		return &goracle.Violation{Checkpoint: "notices", Difference: fmt.Sprintf("notices %v", seen)}
	}
	return nil
}
```

Never pick the order production happens to use: that rejects a valid
implementation. A mutant that only switches to the other allowed order
survives a sound oracle. Report it as an allowed alternative (its ID, the
clause, and the history), apart from the kills. Do not strengthen the law to
kill it.

## Mixing styles

Mix styles when one law has parts of different shapes. A lifecycle table can
call a formula for its timeout rule:

```go
// A guard that is a formula, not more table rows.
func retiresNow(unheldSince, now, gcAfter time.Duration) bool {
	return now > unheldSince+gcAfter
}
```

# Model styles, by example

`goracle-design` step 3 lists six model styles in order. Use the first style
that can state the law. This page gives one small example of each. The
examples use made-up domains. Copy the shape, not the domain.

Two rules hold for every style:

- **Each model rule is one sentence of the law.** A reviewer can point from a
  sentence of `Law.Statement` to the rule that enforces it, and back.
- **Legality is not the model.** If the grammar or `Resolve` needs state to
  pick legal actions (counts, phases, open handles), compute it in a separate
  pure `legal(prefix, action)` guard. Keep the model a pure function from the
  plan to the expected result.

## 1. A pure function of the inputs or the whole history

Use this by default. The expected observation is a formula over the plan.

Law: "A page holds the rows that match the filter, sorted by `ID`, from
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

The model ignores how production finds the rows (an index, a cursor, a cache).
A formula like this also forces you to state edge cases: an `Offset` past the
end gives an empty page, and a `Limit` of 0 gives an empty page.

## 2. A naive reference structure and an abstraction

Use this for a data structure with a simple abstract view. Keep a plain copy
of that view, and compare it with what production shows at each checkpoint.

Law: "A cache of capacity `n` keeps the `n` most recently used keys. `Get`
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
contract also promises iteration order, the driver records the key order
(the abstraction of production's state) at the same checkpoint.

## 3. A transition table for a lifecycle

Use this when the law names phases. Each row is one rule, with an id and its
authority. Reach is the set of rows that fired, so transition coverage is
measured, not guessed.

Law: "A connection opens only from `idle`. A failure while connecting returns
it to `idle`. Closing is final."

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

Return `fired` from `Reached`, so each row id is a reach state. A row that
never fires shows a missing history, or a rule that the law does not need.

A table costs more lines than a formula. Use it when the phases are part of
the contract, or when you need to show which transitions the histories cover.
A table may also call a formula for one rule, such as a timeout guard.

## 4. A pure step function

Use this for a stateful API whose answers depend on what came before, without
named phases. The step function handles every legal action.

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

There is one `switch` on the action kind. A rejected withdrawal is an
expected result, not an illegal history, so the grammar generates it.

## 5. Relations between runs

Use this when the exact output is hard to compute. State a relation that must
hold between two runs, or between a run and its inverse.

Law: "`Parse(Serialize(value))` equals `value` for every value in the domain."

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

In an oracle, the driver records `value` and `Parse(Serialize(value))`, and the
check compares them. A relation can hold for a useless implementation: a
`Serialize` that returns `""` and a `Parse` that returns a fixed value
satisfy many symmetries. So each relation needs a calibration that shows it
fails. Good calibrations here are traces whose parsed tags lose an empty
string (`[""]` becomes `[]`) or split one tag in two (`["a\x00b"]` becomes
`["a", "b"]`).

Other useful relations: an incremental result equals a recompute from scratch,
and the order of independent updates does not change the final state.

## 6. An allowed set of outcomes

Use this when the contract leaves a choice open. Predict every allowed
outcome, cite the clause for each, and accept any member.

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

Never pick the order that production happens to use: that would reject a
valid implementation. A mutant that only switches production to the other
allowed order survives a sound oracle. The law already answers the question,
so report it as an allowed alternative: its key, the clause, and the history.
Do not strengthen the law to kill it. Until the gap check recognizes allowed
sets, it stays open in the report (see the
[mutant gap search](instruments/mutant-gap-search.md) card).

## Mixing styles

Mix styles when one law has parts of different shapes. For example, a
lifecycle table can call a formula for its timeout rule:

```go
// A guard that is a formula, not more table rows.
func retiresNow(unheldSince, now, gcAfter time.Duration) bool {
	return now > unheldSince+gcAfter
}
```

The formula states the timing rule in one line. The table keeps the phases
and makes each transition a row.

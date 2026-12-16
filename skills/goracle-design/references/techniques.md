# Oracle techniques

These techniques support `goracle-design` and `goracle-review`. They
add no requirements: the [checklist](../../references/checklist.md) holds
them all, and this page cites it by ID.

## The model

**Make the model easy to distrust.** Prefer a pure function or a small step
function. Keep production types' methods, caches, and classifiers out of the
expected result (ORC-002). A reader should be able to challenge the model
without learning the implementation. Name a partial model honestly: if it
predicts values but not callback counts, say so in `Law.Limits` (ORC-001).

**Keep the model's data apart from production's.** The model gets its own
copy of the history, but a slice or map it builds can still alias what the
driver hands to production. Copy what the model keeps (`slices.Clone`,
`maps.Clone`). A model that calls production's comparator cannot see a
comparator defect; reuse ordinary test mechanics freely, and name any
semantic helper both sides trust.

**Decompose the model by law.** When the contract has independent laws,
give each its own small model with the least state it needs, and compose
their observations in the check. A failure then names the law that diverged.
Do not split state that a legal continuation can observe only as a whole.

**Choose the judgment that fits.**

| Method | Useful judgment | Limit |
| --- | --- | --- |
| Simple model | Recompute the allowed result, or step a small state. | It can omit a distinction or encode the wrong rule. |
| Differential comparison | Run the same work through another formulation. | Both paths can share a bug. |
| Metamorphic relation | Transform a history and check a relation between results. | The transformation's premises must hold. |
| Partial invariant | Check one promise, such as "no request completes twice". | A pass says nothing else. |

**Keep only state that can matter** (ORC-008). Find two states the model
treats as equal and try a legal continuation. A handle `a` supports row `x`;
replacing `a` with `b` moves the support. "Acquire `a`" and "acquire `a`,
replace with `b`" both show one supported row, but after "release `a`" the
first loses `x` and the second keeps it. A model with only rows and a count
cannot answer both.

**Know where the expected answer comes from.** A finite model can lose
permitted values (scores held only up to 3 make `score > 3` empty), and a
model can read the wrong state. Before changing production to satisfy a red
oracle, check the contract, the model's representation, and the comparison.
Write down one difference the comparison may ignore and one it must keep.

## Histories

**Describe the input domain as a grammar** before writing `Generated.Arbitrary`:
dynamics (the actions), constraints (invariants, forbidden combinations),
and boundary conditions (starting state, scale, value domains). Mark which
rules come from the contract and which you inferred. ORC-004's four controls
apply to any claim of generated coverage: reconstruction, ablation, range,
and exclusion. A grammar that cannot rebuild a known bug omits a path; one
that generates valid and invalid histories alike hides policy elsewhere.

**Build legal histories.** Draw the action kind first, then an argument it
applies to, tracking whatever legality needs (open handles, the current
phase) inside `Generated.Arbitrary`, such as with `gen.Chain`. Shrinking
goes through the same grammar, so a history built that way stays legal as
it shrinks. The structural cases that
matter (no rows, a capacity of zero, a tie at a boundary, repeated changes to
one key) become constructions, and random draws vary the values around them.

**Generate histories that reach the problem.** Random values alone do not
create reuse, failed startup, or work after recovery. Vary relationships:
the same key versus a fresh key, one owner versus a surviving sibling,
release before versus after completion, recovery followed by another call.
Keep healthy peers alive where isolation is part of the promise. Widening a
generator can make a useful history impossible or rarer: check possibility
with a construction and frequency with the reach counts.

**Control the event, not the call's return.** An operation can have several
boundaries: request sent, response delivered, writes applied, result
visible, call returned. The driver controls and observes the ones the law
depends on. Hold delivery with a channel the driver owns or a task on a
`goracle.ScheduleFrom` scheduler, record what is visible while it is held,
release it, and record again at the promised checkpoint. Waiting for a goroutine to return does not
hold the event that goroutine already applied.

**Check that timing helpers establish their premises.** A helper such as
"wait until the worker is blocked" must prove it: assert the premise from a
counter or a probe, or add a calibration only a history meeting the premise
can reject (ORC-006). A helper that sleeps proves nothing.
`goracle.Settled` proves only that the bubble of `goracle.UseClock` went
quiet. It says nothing about work blocked outside the bubble.

**One law can need two schedules.** "Success waits for every obligation" and
"a rejection does not wait for unrelated work" need different holds: hold
`r1` and complete the rest for the first; complete `r0`, hold `r2` and `r3`,
and reject `r1` for the second.

**Keep the driver on its side of the boundary.** A fake provider can fix the
consumer by accident, for example by filtering rows the consumer should have
filtered. State what the request asks, what the provider promises, and what
production must arrange. When one law holds in two environments, give each
its own driver and share the model, histories, and check (ORC-014).

## The driver and the check

**Observe what the contract promises.** Membership, values, order,
multiplicity, callback boundaries, error identity, timing, durable storage,
and resource ownership are different facts. Record the ones the law needs.
If a callback count matters, check the count before looping over callbacks:
a loop over none checks nothing.

**Let observations represent violations.** Generate legal inputs, but never
make outputs unable to be illegal. A map keyed by request that keeps the last
completion hides a double completion: record both events and compare the
count. Do not reset a tracker before checking what must stay unchanged, drop
values that "cannot" appear, or sort away an order the contract promises.

**Errors and panics are observations.** Map an `error` to data with
`errors.Is` and `errors.As` (a sentinel's name, a typed error's fields), and
`recover` a panic in the driver into an observation field. Otherwise a
mutant that crashes production is a `crashed` gap, not a kill.

**Check incremental results and publication separately.** Accumulate emitted
changes and compare with a full recompute at the promised checkpoint; check
batches too when their boundaries are visible. When scheduling allows
several results, check for one allowed explanation of the whole history,
not each field against a different execution.

**Make the comparison prove its usefulness.** A check that only asserts "the
result changed" accepts an empty result. Compare exact values, then add
calibrations: the right answer passes, a wrong order and an arbitrary change
fail. Calibration proves the check is sensitive; reach proves the path ran.

**Compare formulations when a model might share the bug** (ORC-011). State
how two formulations agree on empty inputs, duplicates, order, and
projection before trusting their agreement. Paths that share an operator or
copied code share its faults.

## Evidence

**Test the test.** "The oracle passed" combines five claims: the property
ran (`-count=1`, and the run's subtest list), it reached the path (reach
counts), the comparison executed, and it would reject the fault
(calibrations and the gap check). For a mutant, record what happened: a law
rejected it, it timed out, it failed to build, it crashed outside the
comparison, it never ran, or it survived.

**Preserve the violation, not a red exit.** Shrinking keeps the first law, and
for `AtCheckpoint` also its checkpoint (ORC-010). Keep the replay command and the original history
beside the reduced one. A replay that ran but did not reproduce the
violation is not a reproduction.

**Vary machinery and premises separately.** Hold the law, histories, and
checkpoints fixed when comparing implementations. If removing a cache
changes no public result, it is dead code unless a law states the work it
saves. If a premise changes instead (delivery may duplicate, ordering may
tie), derive which guarantees still follow.

**Reusable boundary laws.** Consider these when the contract has the
boundary; if one does not apply, say why in `Law.Limits`:

- **Minimal ambiguity:** the smallest valid input for every branch of a
  classifier.
- **Name invariance:** renaming a caller-chosen name changes no result unless
  the contract gives the name meaning.
- **Representation symmetry:** two forms the contract treats as the same
  (nil and empty, `-0` and `0`, two encodings) give the same public result or
  the same documented error.
- **Cancellation boundaries:** cancel the `context.Context` at each point the
  law depends on and compare with the contract for that transition.
- **Partial-construction cleanup:** fail each construction step after it
  acquires a resource; keep the primary error, and show every acquired
  resource released exactly once.
- **Value and work:** when bounded work is promised, check the exact result
  and a deterministic work count.

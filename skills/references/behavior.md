# Confirm intended behavior

Read before proposing a law, comparing related histories, classifying a
mutation result or acting on a discrepancy. Apply ORC-001 and ORC-002 in the
[checklist](checklist.md) to each caller-visible promise.

## Choose the question

| Question | Experiment | Evidence |
| --- | --- | --- |
| Does the implementation honor the contract? | Predict the public result from a cited source. Run the unchanged code and compare at the promised checkpoint. | A contract mismatch or agreement for the histories tried. |
| Should different histories agree? | Identify a legal transformation and its preconditions. Run both histories from equivalent fresh state. Check the approved relation at matching checkpoints. | A history divergence shows the relation failed. Either side could be wrong. Both sides could agree on a wrong value. |
| Would the suite notice a regression? | Run the same checks against one injected edit at a time. Compare ordinary test failures, oracle violations and crashes separately. | A detection or a coverage gap for that edit. A mutation alone says nothing about a defect on unchanged code. |

For a broad audit, try all applicable questions. For a focused request,
answer that question first. Record what you did and what remains untested.

## Confirm with the developer

1. **Predict before judging.** Trace the obligation to the public API,
   schema, documentation or an adopted decision. Cite the path and section.
   Check whether an existing test asserts this distinction independently.
   A test using the implementation's limit can pass when the limit changes.
   A length check can accept both a nil slice and an empty slice.
2. **Show the choice.** Give the smallest legal input or history pair, the
   observed result on unchanged code, the expected result and its source,
   the competing result, and the consequence for callers. Label an injected
   result explicitly. If sources conflict or only current behavior supports
   a rule, use [law discovery](instruments/law-discovery.md) to separate the
   predictions. Keep that choice open.
3. **Ask for the intended result.** Group related decisions into one short
   request. Recommend an outcome and ask which behavior to require, including
   which differences callers may ignore. Get the developer's answer before
   adopting a new promise, changing an existing one or treating an ambiguity
   as a defect. Record the decision, date, scope and authority with the law.
   Reuse explicit instructions and adopted laws that already settle the
   exact question. Strengthen their checks directly.
4. **Respect the task scope.** A diagnostic run may probe alternatives and
   report a documented mismatch while a decision is pending. Keep tentative
   checks in scratch space. Continue independent work. A request to audit
   or confirm behavior alone leaves production unchanged. Before a repair,
   establish the intended behavior and that the developer wants the fix.
   Use existing authorization when it covers both.

## Example decision

> The schema requires an array of query IDs, empty for version ties. The
> unchanged response contains `[]`. With one injected change it contains
> `null`. Existing tests check only the length, so both pass. The client
> validator rejects `null`. I recommend enforcing `[]` at the JSON boundary.
> Should the oracle require an empty array for every version tie?

If the schema permits both forms, ask whether callers rely on a stricter
guarantee. If the schema already governs an adopted law, add the missing
wire-level assertion directly. If unchanged production emits `null` against
that law, replay it and check the serializer, driver and model before
reporting an implementation defect.

## Report separately

- **Unchanged code.** Give the contract mismatches and history divergences,
  their authority, a reduced witness and replay, and what failed at which
  checkpoint. Label a confirmed implementation defect only after validating
  the law, inputs, observation and judge. Keep errors in the harness separate.
- **Injected changes.** Give the selected scope, detections, survivors,
  exclusions and crashes. A missed change calls for a stronger check only
  if the contract distinguishes the outcomes. Replay any new check against
  unchanged production first.
- **Open decisions.** Give the concrete alternatives and the question for
  each unsettled promise. Say which obligations remain untested. A clean
  run establishes agreement only within its measured scope.

---
name: goracle-review
description: Review Go oracle work done with github.com/chrisprijic/goracle. Challenge whether an oracle enforces its law, whether it is the right law, and whether the work took a shortcut. Use for a new or changed oracle, a production change in code a property owns, or a proposed change to what an oracle promises.
---

# Review Go oracle work

Ask two questions: does the oracle enforce its stated law, and is that the
right law to promise? A passing oracle can coexist with a wrong law. A
failing one can coexist with correct production.

Read the [checklist](../references/checklist.md) and the
[glossary](../references/glossary.md) in full before you judge anything.
Judge by the checklist's requirements, not by headings or templates. After a
handoff or a context reset, read them again: another agent's claim that it
read them does not give you their definitions.

The repository may add review rules in its `AGENTS.md` or its own review
skill. Apply both.

## 1. Rebuild one observation yourself

- Use [confirm intended behavior](../references/behavior.md) to check each
  finding against the developer's decisions. Flag a new expectation inferred
  from production, a passing test, or a mutant alone.
- For a metamorphic relation, verify the transformation preserves its premises,
  each side starts fresh, and both observations are at the promised boundary.
- Follow the law's authority to its source, and read the neighboring
  promises there. The oracle's summary can omit an obligation it should
  check.
- From the contract alone, without production, predict one promised
  observation for one history.
- Then trace what the oracle does with that history: the model's rule, the
  legal histories that reach it (`Enumerated` or `Arbitrary` with `Fixed` and `Constructed`), the
  production path the driver calls, what it records with `Observe`, and the
  check at the checkpoint.

Every claimed model output must reach the check at its promised checkpoint.
A final state can hide a wrong intermediate observation.

Run the package yourself: `go test -count=1 -v -run '^TestName$'` shows each
campaign, the reach counts, and the calibrations. Label anything you only
read as read from source.

## 2. Check the order of the work

These are the shortcuts. Report each one as a finding. A change that
contains one is not ready.

| Shortcut | What to look for |
| --- | --- |
| **Law after code** | An oracle without approved potential laws, a law with no authority, or a law block that disagrees with `Law` or the model. Also a law block that lists fields or law IDs instead of prose (ORC-003), or one that carries review material or open questions. |
| **Law as examples** | A law written as cases, not one sentence over the domain; a law with no new case it predicts; no block for a law people forget. |
| **Skipped design grammar** | A trigger from `goracle-design` step 1 fired when the laws were proposed or after a gap check, and the design grammar card was not used. |
| **Production first** | A defect fix in owned code without RED from the extended oracle on the code before the change. A later run does not count. |
| **Unproven refactor** | A refactor of owned code without the refactor evidence in `goracle-design` step 7. |
| **Re-asking an adopted law** | Stopping for approval to strengthen enforcement of a law already adopted or approved by the task. |
| **Model hacking** | A model rule changed to match production output without an authority. |
| **Unreachable claim** | A claim about a state no construction enters, or a reach count nobody measured. Also a state a law depends on that sits in `Measured`. |
| **Quiet exclusion** | Any `t.Skip`, build tag, narrowed generator, early return on an input, relaxed comparison, or normalization the contract does not permit. |
| **Pinned only** | A `FixedHistory` where the law needs a generator dimension. |
| **Lowered budget** | Lower `Runs`, a removed seed, or a removed construction, without a stated reason. |
| **Inserted, not refactored** | A production change that adds a branch, flag, or path beside a similar one, or leaves code no law needs. |
| **Unit test in an oracle file** | An ordinary `TestXxx` or a fixed expected answer in a `*_oracle_test.go` file. |
| **"Pre-existing" as a dismissal** | A reachable counterexample labeled as older than the change and left without a fix or a developer decision. |
| **No mutant** | A claim that a defect is closed without a mutant, such as the original defect, that fails the oracle. |
| **An exit** | Counting a gap closed because a limit covers it, or inventing a stricter promise solely to reject a mutation. Keep unresolved decisions visible. |

The evidence counts only as a set, chosen by the kind of change
(`goracle-design` step 7): law, reach, before-and-after runs, mutant,
gaps, limits. A missing item is a finding, even when the rest is strong.

## 3. Look for what the tools cannot see

`go vet`, `goracle lint`, reach counts, the gap check, and calibrations miss
the weaknesses below. Look for each across the whole oracle, not only the
diff. This search is your main job.

- **Run but not checked.** A history executes the code, but the check never
  observes its effect. Find a line the oracle claims and name the mutant on
  it that would survive.
- **A model that copies production.** The model mirrors production's
  branches, helpers, or types' methods, so both agree on the same wrong
  answer. Compare its structure with production, not only its results.
- **A grammar narrower than the law.** The law claims a domain the generator
  never produces: a type value it never draws (negatives, `-0`, NaN, nil,
  invalid UTF-8), an exclusion missing from `Law.Limits`, or a bound on
  `gen.Integer` that makes part of the range unreachable. Check each claim against a
  generator dimension.
- **Easy declared states.** A `Reached` entry or state probe that fires where it
  is always true, or on a weaker condition than the state it names.
- **A late or coarse checkpoint.** The check runs only at the end, or
  observes only a summary, so a wrong intermediate value disappears.
- **Lossy observations.** A comparison that cannot see what the law speaks
  about: a custom `Check` that compares only a summary, a map that keeps the last
  of two completions, a sort that erases a promised order, an error reduced to
  `err != nil`.
- **A limit that hides in-scope work.** A limit that excludes a legal case
  the law promises.
- **A dismissed survivor.** A gap called equivalent, unobservable, out of
  scope, or invalid and treated as closed. Reporting a suspected invalid
  mutant as a framework bug, with its ID and evidence, is correct.
- **An invariant guard without a witness.** A `panic` or error for an
  impossible state or a contradictory collaborator that no history reaches.
  Require a history step that simulates the contradictory signal.
- **Nondeterminism in the driver.** `time.Now`, `time.Sleep`, unjoined
  goroutines, `select` races, or map iteration order reaching an
  observation. Each makes kills `indeterminate` and baselines unstable.
- **Unreleased resources.** A driver that leaks goroutines, files, or
  listeners across histories, or hides a cleanup error behind the primary
  one (ORC-010).

## 4. Choose challenges for the real uncertainty

Use the [instrument cards](../references/instruments/index.md) when they
fit. Do not run every card, and do not require a finding at every level.
Ask these of every model and generator:

- **What does each distinction contribute?** For each law, model field, and
  branch, is there a legal history that needs it (ORC-008)?
- **Is the complexity in the right place?** Laws stay simple; generators may
  be elaborate.
- **Did the domain shrink?** A changed generator, construction, or validity
  rule removes histories from the claim: a contract change that needs its own
  reason (ORC-004).
- **Does the oracle keep the contract's freedoms?** Where the contract allows
  several outcomes, the model must predict the allowed set.

When you can, use a fresh reviewer for an independent challenge: give it the
work, the sources, and the task, not the author's preferred verdict. Label a
self-review as one.

Techniques: [techniques](../goracle-design/references/techniques.md),
especially its evidence and reusable boundary laws.

## 5. Report findings

Use [separate findings](../references/behavior.md#report-separately).
For each finding, give:

1. The claim you challenge.
2. Its source or authority.
3. The smallest legal witness, or a concrete design consequence.
4. The evidence status: run, read from source, or a proposed experiment.
5. The repair, or the next experiment.

- **A confirmed bug:** say why the existing oracle missed it, and name the
  smallest general improvement: a generator dimension, an observation, or a
  law. A pinned case alone is not the repair.
- **Defects and proposals stay separate.** A defect breaks an accepted
  contract. A proposal changes it, and must name the standard or engineering
  reason behind it, and its cost.
- **Setup failures, crashes, and timeouts are not kills,** nor evidence that a
  law rejected a mutant.

Report the supported findings and the remaining uncertainty. Do not invent
findings, retire laws, or rewrite expectations to look decisive. If the
review leads to oracle edits, load `goracle-design`; to act on findings,
load `goracle-evaluate-review`.

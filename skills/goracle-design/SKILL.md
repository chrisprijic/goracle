---
name: goracle-design
description: Write or change a Go contract oracle or metamorphic relation with github.com/chrisprijic/goracle. Use for a new property, an oracle repair, changes to owned production code, or investigation of a surviving mutation.
---

# Design a Go oracle

An oracle states a law, generates the histories where the law matters, and
checks production against an independent model. Make the law clear enough
that someone could predict an observation without reading production. The
code comes after that.

Read this skill in full, then the [glossary](../references/glossary.md) in
full. The [checklist](../references/checklist.md) is the complete list of
requirements; this skill cites it by ID, such as ORC-004. The current fields
of `goracle.Property` and its helpers come from
`go doc -all github.com/chrisprijic/goracle`: read them there before you write one.
[A worked oracle file](references/oracle-file.md) shows every part together.

**Work in this order.** Reviewers check the order as well as the result. The
common shortcuts are changing production first, editing the model to match
production, narrowing histories until a failure goes away, and pinning one
example. `goracle-review` step 2 lists them all.

## 1. Start from approved potential laws, then write the oracle file

**A new oracle starts from potential laws the developer approved**, usually
in an explore session (`goracle-explore`). Open design questions may stay
open: they are limits until the developer settles them. With no approved
laws, probe the behavior and propose laws first, as `goracle-explore`
does, and stop for approval. Exploration and review stay in the
conversation, never in the oracle file.

**Confirm behavior** with the [developer decision steps](../references/behavior.md#confirm-with-the-developer).
Apply these distinctions to the proposed change.

- **Strengthening an adopted law** (a missing history, observation, driver
  path, or check) reuses the law. Do not stop. Name the law in the evidence.
  Widening histories inside the law's stated domain is strengthening.
  Changing the domain, a checkpoint, or `Law.Limits` is a law change.
- **Changing a law** (its promise, domain, checkpoint, assumptions, or
  allowed freedoms) needs a law delta: show the old and new law with the
  probe or result behind it, stop for review, then rewrite the law block in
  the same change.
- **A new law, or missing or contradictory authority,** needs approval of
  that potential law. An analogy to another documented rule is not authority.
- **The developer's answer to an open question is its review.** Rewrite the
  law block and continue. A change nobody asked for (you found a law is
  wrong) needs the delta and a stop.
- **The task already approved these laws?** An approved potential law is an
  adopted law. Do not ask again.

**Production output is evidence, never authority.** A rule that exists only
because production does it is model hacking. When the law and the code
disagree, the adopted law decides.

When the promise is unclear, or two readings predict different behavior, use
the [law discovery](../references/instruments/law-discovery.md) card.

**Use the [design grammar](../references/instruments/design-grammar.md) card
when any trigger fires.** Check the list when you propose laws, when the
developer adds or splits one, and after each gap check:

- more than five laws for one boundary (adopted, observed, and open laws
  count; an open question stated only as a limit does not)
- a law with no new case that it predicts
- a model with more than one branch per law
- work that changes or simplifies an existing model
- three or more gaps in one function

Say in the evidence which trigger fired, or that none did. When one fires
before the oracle is written, show the developer the card's design and get
approval with the laws.

**Name the oracle file `<subject>_oracle_test.go`**, in the package it tests
or its `_test` package. It holds only properties: each `TestXxx` calls
`goracle.Run(t, p)`. Ordinary tests live in other files (ORC-016).

**Write the law block** as the file's opening `//` comment, above the
`package` clause. The file is a literate program (ORC-003). Its reader is a
maintainer or a serious user who knows the codebase: spend the words on what
that reader could get wrong. Write continuous prose in this order, without
labeling the parts:

1. **What this oracle owns**, in about 40 words: the concrete promise, the
   public entry point and checkpoint where it is owed, and the `Owns`
   entries. "This oracle owns `Quota.Spend`'s budget promise, checked on the
   result and `Remaining` after each call. It owns `quota.go#Quota.Spend`."
2. **The contract at a glance:** right after those sentences, an indented
   doc-comment code block of public calls, one result per line as
   `call // → result`. Use the caller's syntax and concrete values. A
   condition goes at the end as "when ...". An open law ends with `(open)`.
   About five results. Never an assertion, a helper, or how production
   computes the answer.

   ```go
   //	q := quota.Quota{Remaining: 10}
   //	q.Spend(4) // → true, Remaining 6
   //	q.Spend(0) // → false, Remaining unchanged: only positive amounts spend
   //	q.Spend(7) // → false when 7 > Remaining
   ```

3. **The hook:** the one concrete case where the promise is easy to get
   wrong. For state, timing, or order, a question that names the surprise
   ("Why does the third push lose 1 and not 3?"). For a documented pure
   function, the documented example and the nearby case a careless reading
   gets wrong. When the obvious implementation is wrong, that implementation
   and the input where it fails.
4. **The mechanism:** the two or three moving parts that make the behavior
   necessary, each with a short name (the window, the head). Reuse each name
   in law names, `States`, and calibrations.
5. **The laws:** each one sentence over its domain ("For every ..."), with
   its source in the documentation's own words where you can, the edges
   where it is easy to get wrong, and what a caller sees when it breaks.
6. **How the oracle knows:** what the model reads, which histories reach the
   edges, what the driver observes and does not, and where the check
   compares.
7. **Limits**, last, each with its reason.

Keep it to about 40 lines plus the contract block. It never mentions a
review, an open question, or the session's story. A developer's decision is
written as the rule it made: "Decision by <name> (GitHub <login>), <date>:
<rule>", the same way in `Law.Authority`. Take the login from
`gh api user --jq .login`, or ask. Write it without `@`.

**Then write the code under it.** One property per law, so a failure names
the law it breaks; the properties may share a history type, generator,
model, and driver. Each law's sentence, authority, and limits go in that
property's `Law`. Each boundary condition from the probes and the law
worksheet (`goracle-explore` step 4) becomes a construction or a case.
Put a short comment beside the model, generator, driver, and check saying
why each one predicts or tests the promised result.

**Check the law block yourself:** from the prose alone a reader can predict
one observation of each law; it opens with what the oracle owns, then the
contract block; no law restates the code; each law sentence matches the one
the developer approved. The adopted law decides any disagreement: fix the
prose and say so. Keep the law block, `Law`, and the model in step in every
change (ORC-003).

## 2. Freeze what the oracle must preserve

Write these down. They stay fixed while you build:

- the laws and their checkpoints, as approved
- the owned production code
- the freedoms the contract leaves open (the order of independent events,
  scheduling, representation): the oracle accepts every allowed choice

Never weaken a check, history, or law in the step that clears a failure.
Each weakening is its own decision, with its own reason.

**Name the parts, then reconstruct.** List the model's actions, state, and
observations, each with its job: the law sentence it serves or the legality
it decides. Write each model rule as one sentence of the law, marking rules
you added. Rebuild the known examples (docs, issues, existing tests) with the
histories and the model: one the model cannot reproduce shows a missing part
or a wrong rule. When two rules conflict, record the conflict as an open
question. Do not pick a winner.

## 3. Choose the model

Build the strongest model the approved laws need: one that predicts every
observation they make a claim about. The choice is yours; never offer the
developer a weaker design as an option. Use the first style that can state
the law, and mix styles when one law has parts of different shapes.
[Model styles](references/model-styles.md) shows each in Go.

1. **A pure function** of the history to the expected trace. The default.
2. **A naive reference structure** (a slice, a map, a sorted copy) compared
   with production's observable state at each checkpoint.
3. **A transition table** of `{from, event, to, authority}` rows for a
   lifecycle with named phases.
4. **A pure step function**, `step(state, action) (state, expected)`, defined
   for every legal action.
5. **Relations between runs** for replay, retry or order independence. Use
   [paired histories](references/model-styles.md#5-relations-between-runs).
   Calibrate by corrupting one side. Check an independent contract example
   too, since the two runs can agree on the same wrong result.
6. **An allowed set** when the contract allows several outcomes: a custom
   `Check` accepts any member, citing the clause for each choice.

**Structure rules:**

- One dispatch per role: the model and the driver may each `switch` on the
  action kind once.
- The model is pure: no production calls, no globals, no mutation of the
  history, no `time.Now`, no map iteration order in its output.
- Reach is a predicate over the history or trace, or a state probe, never a
  side effect inside the model.
- Every model rule cites its authority in a comment.
- Use the project's terms; for anything the model combines, splits, or
  invents, apply the glossary's model alignment rule (ORC-009).

**Banned patterns** (each is a review finding):

| Pattern | Go form |
| --- | --- |
| B1: expected values captured from production | golden files written by the code under test, an `-update` flag |
| B2: a raw campaign in an oracle file | `testing/quick`, a property library, a loop over random inputs, a fuzz target with its own assertions |
| B3: rejecting generated histories after the fact | a driver or model that returns early or calls `t.Skip` on an input. Define legal inputs in `Generated.Arbitrary`. |
| B4: a judgment that calls production | any production function or method in `Resolve`, `Model` or `Check` |
| B6: a check that only proves "no error" or "not nil" | unless the adopted law is "returns without error on valid input", with its own calibration |
| B7: the same expression on both sides of a comparison | |
| B8: a model that branches on a case or construction name | |
| B9: a property with no `Owns` | `Run` refuses it |
| B10: no law block, no contract block, or a helper in a contract line | |
| Unit tests in an oracle file | a `TestXxx` that asserts on its own |

`goracle lint` checks the patterns it knows; review checks the rest.
Techniques: [model](references/techniques.md#the-model).

## 4. Account for every distinction

- **A law:** give a legal history that the other laws allow and this law
  rejects.
- **A model state or field:** give a legal continuation after which two
  states that differ only in it give different observations, or allow
  different actions (ORC-008). A FIFO holding `[1 2]` and one holding
  `[1 3]` agree after one dequeue and differ after two.
- **A branch:** give the history that needs it. If none exists, remove it.

With no witness, look for a simpler representation before adding machinery:
three disjoint sets of IDs may be one `map[ID]Status`. Complexity moved into
helpers still counts. **Laws stay simple; generators may be elaborate.**

## 5. Build histories that reach the law

- **Grammar.** `Generated.Arbitrary` is a `gen` grammar that draws only
  legal histories. Choose the action kind first, then an argument it applies
  to (`gen.Chain`). Bound every list with the maximum length of `gen.Slice`.
  Draw numbers with `gen.Integer` and `gen.Float`. `gen.Float` draws every
  power of two in its range about as often as any other, so bound it to the
  magnitudes the law needs. Draw distinct IDs or keys with `gen.UniqueSlice`
  and maps with `gen.MapOf`, a set as a map to `struct{}`.
  `gen.Chain` cannot take a history back (`TakeBack`), so `Run` refuses a
  `Fixed` history with it: use a reversible grammar or `gen.Custom` there.
- **Changing `Generated.Arbitrary` or a construction's domain is a contract change.**
  Say which previously legal histories it removes and why (ORC-004).
- **Reach.** Declare each state a law needs in `States`, name it in
  `Reached` from a predicate over the plan, and give each one a
  `ConstructedHistory` whose `Build` enters it on every base (ORC-015). Count
  incidental states in `Measured`. A `FixedHistory` covers a regression. Keep
  each `Build` result inside the generator's domain, deriving values from the
  generated history ("capacity plus one") rather than constants that may
  collide.
- **Need a state N times?** Give it N constructions.
- **Data domain.** Histories and observations must be data, as
  [data](../../docs/data.md) defines it: exported fields, no funcs or
  channels, no `time.Time` from `time.Now()`. Two values are equal when
  their encodings match, so `-0` differs from `0` and a nil slice from an
  empty one: the model produces exactly what the contract returns.
  [Problems](../goracle-explore/references/problems.md#data) lists the
  common failures.
- **Cover the law's whole domain, and the type's.** A mutant shows only what
  the histories vary. When `Generated.Arbitrary` covers part of the stated domain, say
  so in `Law.Limits`, or better, widen it. Validity follows the Go types: a
  domain narrower than the type, stated only in prose ("positive counts"),
  does not make a mutant invalid. An `int` includes negatives and a
  `float64` includes `-0` and NaN: cover them, decide them as open
  questions, or narrow the type. `gen.Float` draws `-0` when its range
  reaches below zero, and
  `gen.OneOf(gen.Float(lo, hi), gen.Constant(math.NaN()))` adds NaN.
- **State probes.** Where production decides to enter a state, report it
  with `probe.Report(ctx, "pkg#name", entered)` in production and pass the
  driver's `ctx` into the call. Bind the state with `State.Probe` and
  predict it with `Predict`.
- **ORC-004 controls.** For a claim of generated coverage, account for
  reconstruction, ablation, range, and exclusion.

**Choose the run budget.** Random runs explore around critical states; they
do not reach them.

- For generated histories, cover every required state by construction.
  Never raise `Runs` to reach a state. With `Enumerated`, the runner checks
  that the inputs collectively reach every required state.
- Give at least one fixed seed in `Generated.FixedSeeds`. A kill that only the fresh seed
  finds is a gap until its history is kept in `Fixed` or `Constructed`.
- Start `Runs` at 100 for a fast synchronous driver, 25 to 50 for one that
  drives a clock or goroutines. Each oracle test should finish in a few
  seconds: the gap check runs it once per mutant.
- Read the reach counts the run logs. Fix a rare measured state with a
  construction, not more runs.
- Run longer sweeps with `GORACLE_RUNS_MULTIPLIER`, not by raising `Runs`
  in the file.
- Lowering `Runs`, removing a seed, or removing a construction is a
  weakening. State its reason.

Techniques: [histories](references/techniques.md#histories).

## 6. Write the driver and the check

- **The driver** calls the real production entry point and records public
  observations with `observe(checkpoint, value)`.
  - It records production errors and panics as observations: convert an
    `error` to data (a sentinel name from `errors.Is`, a code, a message) and
    `recover` a panic into a field, so the check can reject it. A mutant that
    only crashes the test is not a kill. Return an error from the driver only
    when the oracle itself is broken.
  - It records only data, in order, from one goroutine. It joins every
    goroutine it starts (`sync.WaitGroup`, closed channels) before it
    returns.
  - It controls time and order: it runs production inside
    `goracle.UseClock`, where `time.Sleep` and `time.Now` are virtual, and
    uses `goracle.ScheduleFrom` for orders stored in the history. It waits on events, never the wall clock.
  - It bounds its own work, and releases what it created with `defer`.
  - It identifies error kinds with `errors.Is` and `errors.As`, never by
    comparing message text the contract does not promise.
- **The check** compares observations with the model at each checkpoint. It
  is the only place that reports a violation. `goracle.Exact` is the default;
  write a `Check` for an allowed set or a relation.
- **Calibration.** Give each law at least one `Calibration` bound to a case
  or construction by name: a wrong answer (`Corrupt` the trace, or a faulty
  `Driver`) and the law that must reject it (ORC-006). The named history
  must pass clean and reach its states.
- **Ownership.** `Owns` is required: a file (`ring.go`), a function
  (`ring.go#New`), or a method (`ring.go#Buffer.Push`). List only what the
  laws cover: an entry obliges the property to catch the mutants of the
  unit's own text, or of the whole file. A kill in the unit's static
  reference tree counts too, and a survivor there is `uncovered`, a warning,
  until an entry lists it ([ownership](../../docs/ownership.md) has the
  rules). When an entry pulls in another contract,
  write that contract's oracle or report its gaps as outside this oracle's
  scope. Several properties may own one function; any owner can kill.
- **Lint and vet as you go.** After each edit to an oracle file or owned
  production file, run `go vet` and `goracle lint` on the package
  (`go run github.com/chrisprijic/goracle/cmd/goracle lint -h` gives its arguments),
  and `gofmt -l`. Fix every report. Never silence one.

Techniques: [driver and check](references/techniques.md#the-driver-and-the-check).

## 7. Show the evidence that fits the change

| Work | Evidence |
| --- | --- |
| **Fix a defect** | The extended oracle fails on unchanged production (RED). The repaired production passes (GREEN). Neighboring laws still pass. The original defect, as a mutant, fails the oracle. |
| **Refactor without changing behavior** | Oracle files unchanged or only strengthened, passing on old and new production with the same `GORACLE_SEED`. Every mutant ID killed in both gap runs stays killed; every new ID in a changed function is killed or its directive acted on. No RED is expected. |
| **Add or strengthen an oracle** | Record the unchanged result first. On a pass, show a calibration and a mutant failing the intended law. Investigate a mismatch before attributing it to production. |

A refactor that needs a changed law, check, or history is not a pure
refactor: treat the law change first (step 1).

**To fix a defect:**

1. Run the extended oracle on **unchanged** production. Replay the mismatch
   under the approved law and rule out a driver, model or check error.
   Only a reproduced violation on that code establishes RED.
2. For an authorized repair, change production and rerun after each attempt.
3. Run it again: GREEN.
4. Show that a mutant, such as the original defect, fails the oracle
   (`--mutants`, or `--only` for a generated one).

A later run does not make up for a skipped RED.

**Clean up production once GREEN.** Refactor around the change rather than
adding a branch beside a similar one. Remove states, flags, and branches no
law needs, after ruling out a missing history, observation, or law (step 8).
Prefer a change that shrinks the code. For a larger cleanup, draft two or
three designs that pass the same oracle and give each trade-off. Rerun the
oracle and the gap check after each cleanup.

## 8. Close every gap

Run the gap check on the owned files (`goracle-setup` step 7) and work
from its report. Each gap line names its class, and
[how a result is decided](../../docs/gaps.md#how-a-result-is-decided) gives
each one's directive. Exit 2 is a refusal: do what its message says. Exit 3
is an internal error of `goracle gaps`: report it as a CLI bug with the
report directory's logs, and leave the oracle as it is.

- **There are no equivalent mutants.** A survivor shows a missing history,
  observation, or law, or dead code.
- **No history reached it** (`unreached`, `branch-never-taken`): add a
  construction that reaches the site, or the outcome it never took.
- **It ran but changed nothing** (`not-infected`): widen the generator to
  values where the two expressions differ.
- **The effect is not seen** (`not-observed`, `not-distinguished`): add a
  history where the two versions diverge, or record the effect the mutant
  changed.
- **The trace changed and the check accepted it** (`not-judged`): compare
  what the law promises at that checkpoint, or tighten a loose `Check`. If
  the law allows both results, it is an allowed alternative (below).
- **A fast path** (`extra-work`): the mutant gives the same results with more
  work. Keep the shortcut and declare the `WorkRatio` the directive suggests.
- **Only the fresh seed killed it** (`random-only-kill`): keep the witness as a
  `FixedHistory` in `Fixed`.
- **Only probe agreement killed it** (`agreement-only-kill`): find the
  observable behavior the probe stands for, and observe it.
- **A plain test killed it** (`unregistered-kill`): move that judgment into a
  property.
- **It crashed** (`crashed`): record the error or panic as an observation
  (step 6), then rerun.
- **The verdict did not repeat** (`indeterminate`, `blocked`): repair the
  baseline, or remove the driver's nondeterminism (time, goroutine order, map
  order).
- **Uncovered code** (`uncovered`, a warning): no property lists it, and
  none that reaches it kills the mutant. Decide whether to design its
  guarantees: list it in the `Owns` of the property whose laws cover it, or
  write the oracle that owns it. Never narrow an `Owns` list to remove a gap.
- **A framework error** (`framework-error`, `setup-error`, `does-not-apply` on
  a generated mutant) is a framework bug: report it.
- **A `timeout`** from a mutant that loops forever is a known CLI limitation:
  report it as one, and add no driver timeout for it.
- **Dead code.** First rule out a missing history, observation, or law. Then
  remove the code in the same change, give the contract's reason, and rerun.
- **A law that kills nothing** owns no mutated code, or its witness never
  varies. If every change that breaks it also breaks another law, it may
  restate that law: run hand mutants aimed at it alone before merging the
  two as a law change.
- **An allowed alternative:** a survivor that only moves production to
  another member of an allowed set. Report its ID, the clause, and the
  history, apart from the kills. It stays open; the developer decides
  whether it blocks the work.
- **A stated limit does not close a gap.** A survivor that differs only on
  inputs the limits leave out stays open: recommend widening the grammar and
  the law. The developer decides.
- **A gap that existed before your change still counts** in a function you
  changed.
- **Keep unresolved gaps open.** Give the ID and histories tried. Ask for
  the missing decision if the contract is silent. Report a tool defect
  when a reproduction shows the checker lost or misclassified evidence.
- **Few mutants are weak evidence.** When the gap check makes few mutants on
  a law's decisions, write authored mutants and pass their directory with
  `--mutants` ([authored faults](../../docs/gaps.md#authored-faults)). Use the
  [mutant gap search](../references/instruments/mutant-gap-search.md) card
  for a survivor whose missing history is not obvious.
- **Three or more gaps in one function** fire the design grammar trigger:
  write the card's parts list for that function before adding a history.

Iterate with `--only <id>` for one mutant and `--gaps-of <dir>` to rerun the
gaps of an earlier report. Both are partial: finish with a full check.

## 9. Report the evidence

Use [separate findings](../references/behavior.md#report-separately).
Give the items that fit the change (step 7):

- **Law:** the law and its authority, and whether it was reused, changed, or
  new.
- **Reach:** each declared state and how many histories entered it.
- **Before and after:** RED and GREEN for a defect; the same oracle passing
  on old and new production for a refactor; production passing for a new
  oracle.
- **Mutant:** a mutant and the law that rejected it, plus the calibrations.
- **Gaps:** the gap check's totals, and any gap reported as a framework bug.
- **Limits:** the states, paths, and observations the evidence does not
  cover.

Put the evidence block in the pull request description. When a change
claims an oracle is new, repaired, or fully audited (ORC-012), also keep it
in a versioned record tied to the reviewed commit. When review findings
arrive, load `goracle-evaluate-review`.

## Instruments

When a specific uncertainty is real (an unclear promise, a shared mistake, a
collision of obligations, overlapping laws, a growing model, a suspicious
green), pick the card from the [instrument index](../references/instruments/index.md).
There is no required sequence.

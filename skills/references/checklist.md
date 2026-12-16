# Oracle checklist

Version 1 for Go, ported from TanStack Oracles checklist v1 (2026-11-10). Cite
requirements as `ORC-NNN (checklist v1)`. The IDs match upstream, so a
citation means the same requirement in either port.

This is the complete list of requirements for an oracle built with
`github.com/chrisprijic/goracle`. The review skill reads it in full. The design skill
cites it by ID. Other references explain techniques and add no requirements.

`MUST` is required when its trigger applies. `SHOULD` is expected unless a
review accepts an explicit, technically grounded reason. `MAY` is optional.
Only these uppercase words create a requirement.

Each requirement says what **the framework enforces** and what is left for
the author and the reviewer. A workaround of an enforced part is a finding,
even when the tests pass.

An **important generated property** is a property with `Generated.Arbitrary` that
protects a reusable law, claims coverage beyond named examples, or
demonstrates a bug-class repair.

Score the stated obligation, not the presence of a heading or comment.

## There are no exits

- There are no equivalent mutants. A surviving mutant shows a missing
  history, observation, or law, or dead code.
- An effect that no check observes means that the driver does not record it.
  Record it, or remove the code that causes it.
- An author claims no exclusions. Code the gap check declines to mutate is
  the tool's decision, stated in its reference.
- Keep unresolved gaps open with their keys and evidence. Distinguish a
  missing contract decision from a reproducible bug in the gap checker.

---

### ORC-001: Contract authority and limits

- **Trigger:** A test computes or constrains an expected product result.
- **Obligation:** The oracle MUST identify the promised law, its authority,
  and the limits of the claimed result. The developer MUST confirm new or
  changed expectations before adoption. Follow
  [confirm intended behavior](behavior.md) for ambiguous or conflicting
  sources and for findings from injected changes.
- **Framework:** None. Review checks that `Law.Statement`, `Law.Authority`,
  and `Law.Limits` are set, and what they say.
- **Acceptance evidence:** A reviewer can trace the expected result to an API
  doc, contract section, or a decision with who made it (name and GitHub
  login) and its date, and can say what the oracle does not establish.
  Production output is evidence, never authority.

### ORC-002: Independent judgment

- **Trigger:** An oracle compares production with an expected result.
- **Obligation:** The expected result MUST be derived independently of the
  production semantic machinery it judges.
- **Author:** `Model` receives the plan. A relation's check judges two
  outcomes under a separately justified transformation. Neither calls
  production.
  Review checks this.
- **Acceptance evidence:** The model, alternate implementation, or relation
  does not import or reproduce the production classifier, transition,
  comparator, or state machine without a separately justified trusted base.
- **Not required:** Independence of the driver, which calls production.

### ORC-003: Distinguishable oracle responsibilities

- **Trigger:** Any oracle.
- **Obligation:** The oracle file MUST be a literate program.
  - Its opening comment MUST state the law and its limits before the
    mechanics.
  - Comments beside the model MUST explain why its rule predicts the promised
    result.
  - Comments MUST explain the legal histories, the production path, the
    public observations, and the checkpoint where the check compares.
  - The contract, model, history grammar, driver, and check MUST remain
    distinguishable.
  - A change to the executable law MUST update its prose in the same change.
- **Framework:** A property declares `Law`, histories, a model, a driver
  and a check. The check compares against the model's answer or judges two
  observations.
- **Does not satisfy:** Code alone, headings without explanations, or
  explanations that exist only in a pull request.

### ORC-004: Generated-history grammar controls

- **Trigger:** A generated property claims coverage of a legal history or
  input grammar.
- **Obligation:** The change MUST account for reconstruction, ablation, range,
  and exclusion for that grammar.
- **Acceptance evidence:**
  - **Reconstruction:** every known valid witness in scope can be generated.
  - **Ablation:** each axis, rule, or overlap has a stated contribution.
  - **Range:** the bounded domains and marginal cases are stated.
  - **Exclusion:** a nearby invalid history is named, and the grammar rejects
    it.
- **Contract changes:** Narrowing `Generated.Arbitrary`, a construction, or a validity
  rule removes histories from the claim. It MUST say which previously legal
  histories it removes and why.
- **Not required:** One test per control, or a product of unrelated axes.

### ORC-005: Production path and observation

- **Trigger:** Any oracle used as product evidence.
- **Obligation:** The driver MUST exercise the named production entry point
  and MUST record the promised public observation at the named checkpoint.
- **Framework:** `Observe` snapshots each value. A value that is not data
  fails its history with a data failure.
- **Acceptance evidence:** The intended path ran, and the check ran at the
  checkpoint. The observations can represent the violations relevant to the
  law: duplicates, omissions, order, errors, panics, or partial output.
- **Information sufficiency:** When a result is owed at a checkpoint before
  the production path has the facts it needs, the evidence MUST show whether
  those facts arrive by then. A green comparison after later delivery MUST NOT
  be cited as proof of the earlier result.

### ORC-006: Checker calibration

- **Trigger:** An important generated property, or a claimed oracle repair.
- **Obligation:** The evidence MUST name at least one plausible wrong answer
  and show that the relevant law rejects it.
- **Framework:** A `Calibration` names a case or construction, a wrong answer
  (`Corrupt` or a faulty `Driver`), and the law that must reject it. The run
  fails if the clean history fails or that law does not report the fault.
- **Conditional obligation:** When a mutant runs, the evidence MUST classify
  its outcome: law violation, timeout, build failure, crash outside the
  comparison, unreached code, or survival. A survivor is a gap.

### ORC-007: Fixed and random campaigns with direct replay

- **Trigger:** An important generated property.
- **Obligation:** The same property, generator, driver, check, and budget
  MUST run with fixed seeds and a fresh seed, and a failure MUST be
  replayable directly.
- **Framework:** Partly enforced. `Run` runs each seed in `Generated.FixedSeeds` and a fresh seed,
  shrinks a failure, and prints a `goracle replay` command. Review checks that `FixedSeeds` is set.
- **Author:** Do not work around this with `testing/quick`, a third-party
  property library, a hand-written loop over random inputs, or a fuzz target
  with its own assertions in an oracle file. Use `goracle.Run`.

### ORC-008: Stateful-model minimality

- **Trigger:** A change introduces, removes, combines, or splits model state.
- **Obligation:** The change MUST explain whether a legal continuation (one or
  more actions) can distinguish states that the model treats as equal, by a
  later observation or by which actions are legal.
- **Acceptance evidence:** A distinguishing history justifies retained state.
  Removed state needs an argument that it cannot change a promised
  observation or the legality of an action.

### ORC-009: Vocabulary mapping

- **Trigger:** A model combines or splits production concepts, or introduces
  a model-only term that could be mistaken for a production one.
- **Obligation:** The oracle MUST map the differing concepts explicitly, using
  the project's term for a domain concept and the
  [glossary](glossary.md)'s term for an oracle concept.

### ORC-010: Failure fidelity and cleanup

- **Trigger:** Shrinking, capture, or cleanup can replace or erase a failure.
- **Obligation:** The harness MUST preserve the original violated law and
  checkpoint, keep cleanup diagnostics distinguishable, and release its
  resources.
- **Framework:** Enforced for shrinking: a property keeps failures of the
  same law, and a custom runner's `AtCheckpoint` also of the same checkpoint.
- **Author:** The driver releases what it created on every path (`defer`),
  joins its goroutines, and keeps cleanup errors apart from the primary one
  (`errors.Join` keeps both).

### ORC-011: Independent second formulation

- **Trigger:** A reviewer names a plausible fault that production and the
  model could share, and a meaningfully different formulation could
  distinguish it.
- **Obligation:** The change SHOULD add that formulation. If not, the evidence
  MUST say why it is impractical and keep the risk in `Law.Limits`.
- **Does not satisfy:** Agreement between two structurally identical paths.

### ORC-012: Review evidence

- **Trigger:** A change claims that an oracle is new, repaired, or fully
  audited against this checklist.
- **Obligation:** The evidence MUST record the outcome of every applicable
  requirement and name each one that does not apply, with a reason tied to
  its trigger.
- **Bug-class closure:** A claim that a change eliminates a bug class MUST name
  its contract × history × production path × observation boundary, the
  original and nearby distinguishing witnesses, and a wrong design rejected
  at the intended checkpoint. A known reachable counterexample prevents a
  closure claim.
- **Evidence location:** Evidence outside the oracle that decides the verdict
  MUST be in a versioned record tied to the reviewed commit. An editable pull
  request description alone does not satisfy this.

### ORC-013: Distinguishing witness for a reusable boundary law

- **Trigger:** An oracle is cited as protecting a conditional, threshold, or
  range law beyond its named examples.
- **Obligation:** The evidence MUST show a legal witness that reaches the
  law's premise, and a nearby in-domain witness that distinguishes the law
  from a plausible wrong boundary. Otherwise the claim is limited to the
  tested cases, and the gap is stated in `Law.Limits`.
- **Acceptance evidence:** For a numeric threshold, cases on opposite sides
  are not enough if a misplaced threshold still produces every expected
  result.

### ORC-014: Controlled-premise handoff

- **Trigger:** A controlled provider (a fake clock, a stub server, a
  `ScheduleFrom` order) supplies a premise that matters, and the result is
  cited for behavior with the real provider.
- **Obligation:** The evidence MUST identify the premise and either point to
  a witness where the real provider supplies it, or state the cross-boundary
  claim as unresolved in `Law.Limits`.
- **Shared law:** The receiving witness SHOULD be another driver for the same
  model, histories, and check.

### ORC-015: Declared reach

- **Trigger:** A change adds or changes an important generated property, its
  histories, or its driver, or cites one for a bug-class repair.
- **Obligation:** The property MUST declare the states its laws depend on, and
  a history MUST be constructed to enter each one.
- **Framework:** Enforced. Each state in `States` needs a construction that
  names it, every base of that construction must enter it, and undeclared
  states fail. `Measured` states are reported, not required.
- **Author:** Reach is a predicate over the history or trace, or a state
  probe. A literal example is not reach. A law that needs a state N times per
  campaign needs N constructions that enter it.

### ORC-016: Law-only oracle files

- **Trigger:** A file defines an oracle, its histories, or a campaign.
- **Obligation:** The file MUST NOT contain ordinary example-based tests.
  Fixed regressions MUST belong to the same property, judged by the same
  model, driver, and check, and MUST NOT state their own expected answers.
- **Framework:** The gap check credits only an owning property's law
  violation; a plain test failure is a crash, not a kill.
- **Does not satisfy:** Renaming a unit test, adding prose, or wrapping fixed
  expectations in a property.

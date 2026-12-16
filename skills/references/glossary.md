# Oracle glossary

This glossary owns the terms for oracle work with `github.com/chrisprijic/goracle`.
The project's own docs own its domain terms. Use one term for one concept, and
keep it every time. Field and function names below are the stable core of the
API; `go doc github.com/chrisprijic/goracle` lists the current set.

## Laws and evidence

| Term | Meaning |
| --- | --- |
| law | A promised behavior, stated so that a reader could predict an observation without reading production. A property states it in `Law.Statement`, and a violation names it in `Violation.Law` or by its checkpoint. |
| authority | Where a law comes from: an API doc or contract and its section, or a decision with who made it (name and GitHub login) and its date. It goes in `Law.Authority`. Production output is evidence, never authority. |
| limits | What a property does not establish, with the reason. Unresolved parts of a law go in `Law.Limits`. |
| probe | A small Go program or test that calls the real public API with chosen inputs and prints what happens. A finding needs one. Distinct from a state probe. |
| finding | Something a probe showed: a possible bug, two sources that disagree, untested behavior, or a design question. |
| potential oracle | A candidate oracle proposed in conversation: the public behavior it would own, its contract as calls and results, its potential laws, and its open questions. |
| law status | `adopted` (has an authority, and a developer approved it), `observed` (production does it, nobody adopted it), or `open` (a question for the maintainer). Only an adopted law becomes an expected result. |
| rival | A plausible different law that predicts a different observation for some history. |
| witness | A history that shows something: a state is reached, two laws differ, or a distinction matters. |
| distinguishing witness | A legal history where a law and its rival, or two model states, predict different observations. |
| allowed set | The answers a model accepts where the contract leaves a choice open, such as the order of independent events. The check accepts any member. |
| dynamics | How the result or the state changes with each action or input. The model's rules state them, and the histories vary them. |
| constraint | What holds in every history, such as a count that never exceeds its limit. The check tests it at every checkpoint. |
| boundary condition | An edge of the domain or the lifecycle (empty, zero, `-0`, nil, a size limit, capacity, cleanup), where most defects live. Each one needs a constructed history or an open question. |
| adjacent form | A different design that keeps every adopted law: another representation, allowed-set choice, or production structure. |
| design grammar | A check, run when the laws are many or share a lot, that finds the few parts they share so the model stays small. See the [design grammar card](instruments/design-grammar.md). |
| oracle | The parts that judge production behavior: law, histories, model, driver, and check. In Go, one `goracle.Property` value per law. |
| oracle file | A `_test.go` file whose tests only run `goracle.Property` values through `goracle.Run`. Name it `*_oracle_test.go`. |

## The parts of a property

| Term | Meaning |
| --- | --- |
| history | Starting conditions plus a sequence of actions, including scheduling and timing choices. In Go, a value of the property's type `H`. It must be data, as [data](../../docs/data.md) defines it. |
| history grammar | The values, actions, and schedules that form legal histories. `Enumerated` lists them all. For a generated property, the `gen` grammar in `Generated.Arbitrary` draws them and `Fixed` and `Constructed` supply additional histories. |
| plan | The concrete actions a history stands for. In most Go oracles the history type is the plan. It never holds expected observations. |
| model | The part that gives the expected trace of a history without production: `Model`. It is pure, and never calls the production package. |
| driver | The part that runs a history through the real production entry point and records observations: `Driver`. Its returned error reports a broken oracle, never a verdict. |
| observation | One recorded public fact: `observe(checkpoint, value)` in the driver. The value must be data; two values are equal when their encodings match. |
| trace | The ordered observations of one history: `goracle.Trace`. |
| checkpoint | The exact point where the contract owes an observation. |
| check | Compares the observed trace with the model's answer using `Check`, such as `goracle.Exact`, or compares two recorded outcomes. |
| metamorphic relation | A rule for how a transformation of a history affects its result. For example, reversing the inputs must preserve the sorted output. |
| violation | A check's report that a history broke a law at a checkpoint: `*goracle.Violation`. |
| calibration | A named wrong answer, a `Corrupt` trace or a faulty `Driver`, bound to one case or construction, and the law that must reject it. |
| campaign | One run of a generated property. Each seed in `Generated.FixedSeeds` gets a campaign, plus one for a fresh seed. `GORACLE_SEED` fixes the fresh one. |
| replay | Rerunning a recorded failure with the `goracle replay` command it prints. |
| shrinking | Reducing a failing history through its grammar while it fails the same way. |
| seed | The number that makes a run's generated histories the same every time. A failure prints it; `GORACLE_SEED` sets it. |
| bounded exhaustiveness | Running every input inside stated finite bounds with `Enumerated`. |

## Reach

| Term | Meaning |
| --- | --- |
| reach | The declared states that a history entered, named by `Reached` or recorded at checkpoint `reach`. |
| declared state | A state in `States`. Each one needs a history built to enter it. |
| measured state | A state in `Measured`. The run reports how often histories enter it, but nothing requires it. |
| constructed history | A `ConstructedHistory` whose `Build` turns every generated base into a history that enters the states in `Enters`. Only constructions make reach required in a generated property. |
| enumerated history | One input in `Enumerated`. Together the inputs cover the stated domain. |
| fixed history | A named `FixedHistory` in `Fixed`, such as a regression. A generated property still needs a construction for each required state. |
| state probe | A production call, `probe.Report(ctx, "pkg#name", entered)`, that reports where production decides to enter a state. The driver passes its `ctx` into production. Outside a recorded history it does nothing. |

## Gaps

| Term | Meaning |
| --- | --- |
| owns | The production files or units a property answers for: `Owns` entries such as `quota.go`, `quota.go#New`, or `quota.go#Quota.Spend`. A unit entry owns its static reference tree within the package ([ownership](../../docs/ownership.md)). The gap check judges owned code only. |
| gap check | `goracle gaps`: it runs the package's properties against production and against mutants of the owned code, and reports every mutant no law rejects. |
| mutant | A small deliberate change to owned production code, such as `<` for `<=`. Every mutant is wrong, so do not qualify the word. |
| mutation testing | The older technique the gap check builds on: change the code, and see whether the tests notice. |
| kill | A mutant that an owning property's law rejects on a case, a fixed seed, or a fixed history. One run decides, since two baseline runs set aside unstable tests. A plain test failure, or a kill only the fresh seed finds, is not a kill. |
| survivor | A mutant that no law rejects. Every survivor is a gap. |
| gap | Owned behavior that no law judges: every report status except `killed`. It closes only when a law kills it or the code is removed. |
| exit | Any reasoning that puts a gap out of reach: calling a mutant equivalent or unobservable, or accepting a gap. None is allowed. |
| framework bug | A reproducible error in the checker. Report the key, expected result and evidence. |
| exclusion control | ORC-004's control: a nearby invalid history that the grammar rejects. Required, and distinct from a quiet exclusion, which is a finding. |
| dead code | Code whose removal no legal history can observe. Remove it. |
| invalid mutant | A mutant that no oracle could detect. The gap check must not generate one, so meeting one is a framework bug. The author never decides that a mutant is invalid. |
| failing law | A property that fails with no mutant active. It judges nothing until fixed. |
| RED | The extended oracle failing on unchanged production. It shows that the oracle can see the defect. |
| GREEN | The same oracle passing after the change. |

There is no "equivalent mutant" and no "unobservable effect". A survivor
shows a missing history, observation, or law, or dead code. An effect that no
check sees is an effect that the driver does not record.

The gap check's own result classes (`not-observed`, `extra-work`, and the
rest) are defined in
[how a result is decided](../../docs/gaps.md#how-a-result-is-decided).

## Model alignment rule

For every model state, action, and observation, apply one of these rules:

1. If it represents a production concept, use the production term.
2. If it combines production concepts, name the abstraction and list what it
   combines.
3. If it splits one production concept, qualify each part and state the split.
4. If it exists only in the model, say so. Do not give it a production name.

Aligned names do not mean copied logic. A model should not use production
types' methods, caches, or helpers merely to share their names.

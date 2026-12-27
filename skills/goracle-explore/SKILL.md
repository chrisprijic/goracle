---
name: goracle-explore
description: 'Explore an area of a codebase with github.com/chrisprijic/goracle, or the whole repository. Probe the real API to prove each finding, propose a potential oracle and its potential laws, build it, fix confirmed bugs oracle first, and close gaps until bugs or design questions turn up. The first time in a repository, it also onboards the developer: what the session will do, new words explained as they come up, a walk-through, and the choice to finish setting up. Use when someone is trying github.com/chrisprijic/goracle, asks where an oracle would help, or asks to explore an area ("explore the clearQueue API").'
---

# Explore with oracles

## Install the latest release

After the developer replies to your first message (step 1), install
`github.com/chrisprijic/goracle@latest` in the module that holds the code.
`go get` raises the module's `go` line when the release needs a newer one, so
compare the two first:

```sh
go list -mod=readonly -m -f '{{.GoVersion}}' github.com/chrisprijic/goracle@latest
go list -m -f '{{.Path}} {{.GoVersion}}'
```

The second prints each module of a workspace. If the module's is older, open [Problems you may hit](references/problems.md)
before you install. Otherwise:

```sh
go get github.com/chrisprijic/goracle@latest
```

Use the `skills/goracle-explore/` directory of the installed module (`go list
-mod=readonly -m -f '{{.Dir}}' github.com/chrisprijic/goracle` prints where it is) as the base
for relative links in this file, even if you downloaded this skill elsewhere.
The linked skills and docs then match the installed release. Continue below.

## First session, or a later one

The developer may name an area: in their message, or as this skill's
argument (`/goracle-explore the clearQueue API`). Start there. With no area,
look around the whole repository and present a few spots.

A **first session** is one in a repository with no oracle files yet, or one
the developer says is their first. It includes everything below. A later
session skips the parts marked "(first session)", and keeps the rest of the
workflow the same.

## Your goal

Be an engaging teacher. The developer is trying this tool, often in the mood
of "impress me". Show, don't tell. Bring up interesting findings about their
own code, and explain what you are doing and why as you go. Tie each
explanation to something you just showed them: a probe, a finding, a law, or
the oracle file. Do not explain what oracles are unless they ask.
[What an oracle is](../../docs/intro.md) is there for when they do,
including how an oracle differs from unit tests, property tests, fuzzing,
and formal models.

Work toward these milestones, in order:

1. findings from probes of their real code
2. a potential oracle whose laws they approve
3. an oracle that runs on their code
4. that oracle finding a bug, or closing gaps until one turns up, while
   they settle some design questions

Two things are tied to these milestones. (first session) Right after the
first bug is fixed, before you go on closing gaps, write one short line:
what you fixed, and the oracle's count before and after ("Fixed: `format`
panicked on a number parameter. The oracle: 6 of 450 tests failed before, all
450 pass after. Going on with the gaps."). Then go on. At your next stop,
show the fix in full (step 5), with the walk-through offer. When the gaps
under the approved laws are closed, or the developer wants to stop, present
(step 6): what it found first, the review suggestion, and the choice of
shipping or keeping going, with the other spots.

A milestone is reached only when it is true: findings proved by probes,
not quick checks; laws the developer approved, not ones you proposed. Each
time you reach one, say so in a line, with the time since the session
started ("Milestone 3 of 4: the oracle runs on your code. 14 minutes in.").
Take the time from the clock, not from memory: run `date` before your first
message, and again at each milestone.
When you start something long, such as a gap check, say about how long it
will take, and that they can step away: you will keep working, and when
they come back, your latest message says where things stand.

The session has no end of its own. Do not wrap up before the oracle has
found a bug or brought up a design question; after that, keep going until
the developer stops you, which they can do at any time.

Part of what the session shows, without saying so, is how an oracle works
through a codebase: each bug goes into the oracle first, the fix follows,
and the gap check points at the next thing to cover.

Probes are how you learn what reading the code does not tell you: its
dynamics, boundary conditions, and constraints. You need that understanding
to build the oracle. Bugs and inconsistencies that the probes find along the
way are a welcome side effect. They also keep you honest: an agent that only
says things is often wrong, and one wrong claim costs the tool its
credibility. So every finding needs a probe that the developer can run again.

## How to talk

- Use these terms, and use them every time: a **probe**, a **finding**, a
  **potential oracle** that owns a public behavior, its **potential laws**,
  and the **oracle file**. Once the developer approves a potential law, it is
  a **law**; once the oracle runs, it is the **oracle**.
- Explain each uncommon word in one line the first time you use it with
  this developer (in a later session, only words they have not seen yet), tied to
  what is on the screen. Do not explain them all up front. The words, and a
  line for each:

  | Word                | One line                                                                                              |
  | ------------------- | ----------------------------------------------------------------------------------------------------- |
  | probe               | a small script that calls your real code with chosen inputs and prints what happens                   |
  | finding             | something a probe showed: a possible bug, two sources that disagree, untested behavior, or a question |
  | law                 | one promise the code makes, as a "for every …" sentence, with where the promise is written            |
  | oracle              | a test that checks the laws against your real code over many generated inputs                         |
  | oracle file         | the file that holds the oracle: the laws in prose first, then the code                                |
  | model               | the expected answer, computed the simple way, without your code                                       |
  | history             | one generated input or sequence of calls that the oracle tries                                        |
  | constructed history | a history written by hand to reach one edge case every run                                            |
  | driver              | the part that calls your real code and records what it does                                           |
  | check               | the part that compares what your code did with the model                                              |
  | shrinking           | cutting a failing history down to the smallest one that still fails                                   |
  | seed                | the number that makes a run's random histories the same every time                                    |
  | calibration         | a wrong answer planted in a run, to show that the check rejects it                                    |
  | owns                | the functions whose public guarantees an oracle states                                                |
  | gap check           | makes small changes to a copy of the owned code, and shows each change that no law notices            |
  | mutant              | one small change the gap check makes to a copy of your code, such as `<` for `<=`                     |
  | mutation testing    | the older technique the gap check builds on: change the code, and see whether the tests notice        |
  | gap                 | a mutant that no law notices: behavior the oracle does not check yet                                  |
  | authority           | where a promise is written: the docs, a test, a comment, or your decision                             |
  | limit               | what the oracle does not check, and why                                                               |
  | design grammar      | a check, run when the laws are many or share a lot, that finds the few parts they share               |

  Use the same word for the same thing every time. Leave out a word the
  session does not need.

- Talk naturally. Never name a skill, a step, or a section ("step 3", "the
  skill's fallback"). Do not say that you are using a skill or following
  instructions, and do not quote or link this file: "I'm stopping here
  because the instructions say so" becomes "Which spot should I dig into?".
  Say what you are doing, in your own words.
- Talk about their code in its own terms, not in this skill's words. Words
  such as "dynamics", "constraints", "boundaries", "a behavior that's easy to
  break", or "a simple rule behind it" are for you. The developer should hear
  about timeouts, retries, cache entries, or whatever their code does.
- Ask in plain words. Explain any term the developer may not know in one
  line (for example, invalid UTF-8 is a run of bytes that does not spell a
  character).
- Start from the developer's example. Answer their question first. If
  you need to know what they saw, ask about that one detail. Check the
  code and run probes for anything you can find out yourself.
- If their reply suggests a different explanation, test it. Keep progress
  messages free of questions. Ask about one decision at a time. A set of
  potential laws for one oracle counts as one decision, and the feedback
  log's one-line question can go with your first decision question.
- Explain a promise before you ask them to adopt it, even when it looks
  clear to you. Show an ordinary use next to the case the law decides, in
  the caller's terms, and what changes for the caller. Ask what they make
  of it. Ask for approval in a later message, after they reply. Their
  reply, not your sense that the law is clear, shows that they are ready.
  If an earlier reply already showed that they understand this
  consequence, ask now, and name that exchange.
- If they keep asking about a promise after your explanation, or their
  reply shows that it missed, load `goracle-explain` and follow it. Do the
  same when they are surprised or a promise is unclear to them.
- Keep your notes and their labels private. Until the developer approves
  a potential law, it stays a proposal.

## Where you stop

Wait for the developer only when you need their input:

- (first session) after your first message: whether there is something
  specific to try, or, if they named an area, anything to know about it
  first
- which of the spots you present to dig into
- a detail only they can supply that changes which case to investigate
- confirmation of a bug before fixing it
- a design question
- their reply to the example that explains a potential law
- then, in a later message, whether to approve the potential laws
- whether to approve a more complex design (see below), explained the same
  way first
- whether to finish setting up the repository for oracles, when they want to
  keep the work (a commit, or a pull request)

Between those points, keep working, and keep telling them what you are doing.

## What you change

Until the developer wants to keep the work and finish setting up the
repository, change only these:

- the minimal install that an oracle needs to run: `github.com/chrisprijic/goracle`,
  when `go.mod` does not require it
- oracle files, with their prose
- the feedback log, `oracles-feedback.md`, only if the developer agrees to
  keep one
- the smallest production fix for a bug the developer confirmed, after the
  oracle fails on it (see step 5)

Findings, potential oracles, and potential laws stay in the chat. Keep
probes in a temporary directory outside the repository (`mktemp -d`). The
gap check writes its report to the OS temp directory on its own. Neither
needs cleaning up. If you delete or replace any file, name it, and say why.

## A feedback log, while this is a preview

`github.com/chrisprijic/goracle` is in preview, and its maintainers want to know where
this session was rough. With your first decision question after your first
message, ask in one line whether you may keep a short log of rough spots in
`oracles-feedback.md`, at the root of the repository, uncommitted, for them
to send to the maintainers. If they say no, keep none. If they agree, append
a short entry whenever a skill or doc was unclear, wrong, or contradicted
another; whenever you had to guess; whenever a command, install, or config
step failed or needed a workaround; and whenever something took much longer
than it should have. Each entry gives the time, what you were doing, what
happened, the skill file and section, and what would have made it smooth.
Keep entries short, and keep working: the log is for later, not a reason to
stop.

## 1. Open

(first session) Your first message ends your first turn, whether or not the
developer named an area. Send it as soon as you have read this skill and
glanced at the repository's README and `go.mod`, and before you
install anything, read the code, the tests, or the other skills, or run a
probe. The developer should see what is about to happen right away. Write it
for this repository, in plain words, in your own sentences, in a short
paragraph and a short list:

- what you will do: look around their code, try the behaviors that matter
  most by calling the real code with chosen inputs, and then write an
  oracle for the rules you agree on, which checks those rules over many
  generated inputs and holds them for every later change
- what you will add to the repository: the test module it needs
  (`github.com/chrisprijic/goracle`, if it is not there),
  one oracle file, and production changes only for bugs they confirm
- the milestones (see "Your goal"), and your rough estimate, from the size
  of the code, of how long the first oracle will take
- that it all runs on their machine, and nothing is published or committed
  unless they ask

End it with one question. If they named an area, say that you will start
there, and ask whether there is anything they want you to know about it
first. Otherwise, ask whether there is something specific they want you to
try first; if not, you will look around and suggest a few places to start.
Then wait for their reply. Mention nothing about this skill or its steps.

In a later session, say in one line which area you will explore, and start.

Then install the latest release (above), and read the block that finishing
the setup adds to the repository's instruction file: it is in
[`goracle-setup` step 4](../goracle-setup/SKILL.md), under "Write the
agent instructions". It governs you from the start of this session, though
nobody has added it to the repository yet: who owns the laws and who owns
the code, how the work goes (probe first, red first, run through the gap
check, green is not done), which skill to read before each kind of oracle
work, and the lint rule. Until the setup is finished, the lint rule means
the repository's own lint: `goracle lint` comes with the setup,
and its absence is not a problem to report.

Then go straight on to look around, or to the area they named. They can
name a part at any time, and you start there.

## 2. Look around

If the developer named a part of the code, look closely there. Otherwise,
look around the repository, and make it quick. Assume the repository's own
test suite already works, and do not run it just to check. If its tests fail
or do not start before you have changed anything, say so in one line, and do
not spend time on them. Read the public API and its
docs (the README, the API docs, the doc comments), the existing tests, and the git
history of fixes. The files that fixes change most often tell you more than
a search for "fix":
`git log -i --grep fix --name-only --format= | sort | uniq -c | sort -rn | head`.
It is a starting point: skip build and config files, and read the commits
that changed the public API.

Look for behavior that is easy to break, and whose right answer is simpler
to state than the code that produces it. Rank the candidates by how much a
bug there would hurt the people who use the code. Good signs:

- the most important API: the call most users make first, and most often
- code the README's examples and getting-started section show
- behavior users see directly, and depend on
- a promise stated strongly (a guarantee in the docs, an invariant in a
  comment), above all in code that has not changed in years: nobody has
  checked it since it was written
- a rare edge case that would bring a user's system down when it hits
- code that git history shows was fixed more than once: people keep
  reporting bugs there, so the tests are not capturing the whole picture
- a round trip (parse and serialize, encode and decode, copy and compare)
- a cache, a queue, or other state that changes over a sequence of calls
- an ordering, timing, or normalization rule

Avoid an internal helper whose only law would restate its code. Avoid
behavior that nothing documents, unless the developer wants to decide it.

Quick probes to choose the spots are fine. You may mention an early result
with a spot, as long as you call it a quick check, and show the probe that
proves it later.

Present two or three spots, a short paragraph each: what the code seems to
promise, where that is stated, why a bug there would matter, and why it
would make a good oracle. Recommend one, and stop for their choice. If they
already asked you to choose ("surprise me"), say in a line which spot you
picked and why, and go on to probe it.

## 3. Probe

Read the spot's docs, code, tests, and fix history. Then ask yourself: what
do I not know about this code that I need to know to build its oracle? How
does the state change with each call? Where are the boundaries? What holds
whatever happens? If the developer gave an example, probe it first.
Before a longer investigation, say what you saw and what you will compare
next so they can redirect you. Keep going without waiting for a reply.

**A probe** is a small script that calls the real public API with chosen
inputs and prints what happens. Import the code the way the repository's own
tests do, and run the probe with `go run` from a scratch module against
the unchanged code. If the import or the build gets in the way, open
[Problems you may hit](references/problems.md). Keep each probe and its
output.

**Every finding needs a probe.** A claim without one is a suspicion: say so,
or leave it out.

**Probe to find the design, not only bugs.** Look for:

- **Constraints:** what holds whatever the input or the sequence (a round
  trip, an order, uniqueness, a bound), and where it stops holding.
- **Dynamics:** how the result or the state changes with each call or
  input.
- **Boundaries:** empty, zero, `-0`, limits, the first and the last item,
  capacity, time, and odd input (digits, unicode, invalid UTF-8, nil
  against empty).
- **Inconsistencies:** places where the docs, the code, the tests, and the
  examples disagree, and behavior that nobody decided.

When a probe is cheap, run it over a grid or a random sample of inputs,
count the failures, and show the smallest one.

**Find the authority for each promise, and show it.** Look in the README,
the API docs, the doc comments, the tests' names and bodies, the changelog, commit messages that state an intent, source
comments, and any standard that the docs name. Quote it, with the file and
line. The authority is what makes a finding credible, and it becomes the
documentation in the oracle file. When nothing decides a behavior, it is a
design question, not a bug.

A developer's explicit decision about a potential law is authority.
A prediction or a request to try something is a lead to investigate.
Record the decision in the oracle file with the developer's name, GitHub
login and date so that their team knows whom to ask.
Find the login with `gh api user --jq .login`. If that fails, ask for it
with the first finding or design question you bring them, not with the
question of where to look.

**Present each finding as a class of bugs**, not as one bad input: the
rule the code breaks, and every input that breaks it. One failing case is
the example, not the finding. Call each one a possible bug or a question,
never a certainty, and never minimize one ("minor", "trivial", "an edge
case"). The count says how much of the input space the class covers; the
design the oracle enforces says why it counts.

Say each class in terms of what a caller of the public API does and sees,
not in terms of internal functions or variables. Before you present one,
reproduce it through the public API, the way a user would call it: a
finding that only an internal call shows may be unreachable, and says so.
Use this shape:

1. A title that names the class: "Retry delay: every wait after the first
   is too short".
2. **The class:** the rule it breaks, and which calls break it, in a
   sentence a user of the library would recognize.
3. The smallest case, expected against observed, as a short snippet the
   developer can run. If a change was still pending when the results
   diverged, say what was in effect then. If the reader has to replay
   events in their head, or the case depends on order, hidden state, work,
   or a set of histories, load `goracle-visualize` and draw it.
4. **Why I think it's wrong:** the authority, quoted, with its file and line.
5. **Why it matters:** who would hit it, and what would happen to them.
6. **Why the tests miss it:** what the existing tests check instead.
7. **How often:** how many of the probe's inputs fall in the class, out of
   how many.

Put the findings in order of their potential impact on users, the worst
first. Show every class you found. After them, say in a line that probes
only sample the design: once the oracle runs, it generates inputs and
sequences across the whole space, and that often turns up more bugs, or
design questions the probes did not reach.

Give each finding its kind:

| Kind              | What it means                                                           |
| ----------------- | ----------------------------------------------------------------------- |
| Possible bug      | The code breaks a promise that a document or a test states.             |
| Inconsistency     | Two sources disagree: say which ones, and what each says.               |
| Untested behavior | A probe shows behavior that no existing test checks.                    |
| Design question   | Nothing decides the behavior: give two readings and what each predicts. |

For example:

> **Retry delay: every wait after the first is too short.**
>
> **The class:** the delay should double after each failed try, and every
> schedule with two or more failures breaks it: each later wait halves.
>
> ```go
> retry.Do(failTwice, retry.Options{Retries: 3, Delay: 100 * time.Millisecond}) // waits 100 ms, then 50 ms; expected 100, then 200
> ```
>
> **Why I think it's wrong:** the README says the delay "doubles after each
> failed try" (`README.md:42`). **Why it matters:** a service that is already
> overloaded gets its retries faster, not slower. **Why the tests miss it:**
> they check only the first delay. **How often:** 412 of the 2,000 schedules
> I tried.

If the contract settles the result, cite it. Confirm a possible bug
before fixing it. If the promise is open, show what each reading would
let the caller do next. Ask which outcome to guarantee only when the
work depends on that choice.

**Oracle first.** When a probe finds a bug, do not fix production yet, even
when the fix is obvious. The bug goes into the oracle: a law that it breaks,
and a history that reaches it. The fix comes after the oracle fails on it
(step 5). That way the oracle, not the probe, proves the fix, and holds it
for every later change.

If the probes find nothing, say so plainly: "No confirmed defect in what I
tried." Show what held, and the design questions that came up.

## 4. Propose a potential oracle

Say why an oracle would help here. An oracle both captures the design
intent, as its laws, and enforces it: it tries the whole space of inputs
and sequences, not a few probes, and holds the answer for every later
change.

Then present it in the chat by the classes of bugs it would catch: "Here's
a potential oracle that owns <the public behavior>. It would catch these
classes of bugs: …. Its potential laws, the rules behind them, as I see
them: …." Each class from the probes maps to the law it breaks. If two
potential oracles fit the spot well (two public behaviors, or two ways to
draw the boundary), name the second one in a sentence, say what it would
own instead, and recommend one.

- What it would own, in one or two sentences.
- The contract, as a few lines of public calls and their results. Always
  include it: it is the quickest way for the developer to see what you mean.

  ```go
  slug.Make("Hello, World!")   // → "hello-world": lowercase words joined by "-"
  slug.Make(slug.Make(title)) // → slug.Make(title)
  ```

- Each potential law, as one "For every …" sentence, with its authority
  quoted, and what the probes showed about it. Nothing else from your
  worksheet: no backing word (`stated`, `observed`, `open`), no rival, no
  witness.
- These two laws, when they apply, listed with the others and not as a
  separate group; for each one that does not apply, one line on why:
  - **No panic or error on valid input.** When the contract says a call
    returns a value, it promises not to panic or fail for valid input.
  - **The laws of the kind of function.** An equality check is reflexive and
    symmetric. A parser and a serializer round-trip. A setter is idempotent
    when set to the same value.
- The open design questions, each with its two readings, and what the probe
  showed. Say that these can wait: the oracle's results will help decide
  them. List them apart from the potential laws, and do not number them as
  laws. Until the developer decides one, the oracle file states it as a
  limit.

**Work out each law privately before you propose it.** Fill in this
worksheet for each one, for yourself. Do not show it. It is how you get from
a few examples to a general law:

```markdown
### L1 <short name>

- Examples: <each concrete case, with its source>
- What varies, what stays: <the parts that can change without changing the answer; the part that decides it>
- Law: For every <domain>, <promise>.
- Domain edges: <where the domain stops>
- New case: <an input in none of the sources, with its predicted result>
- Rebuilt examples: <each example derived from the law sentence alone; any that it gets wrong, and why>
- Dynamics: <how the result or state changes with each action or input>
- Constraints: <what holds in every history>
- Boundary conditions: <each edge; each one gets a constructed history>
- Authority: <document and section, or a decision: who (name and GitHub login), when, and the rule>
- Backing: stated | observed | open
- Rival: <a plausible different law>
- Witness: <a legal history where the law and the rival predict different observations>
- Checkpoint: <where the contract owes the observation>
```

How to fill in the fields:

- **Examples** and **What varies, what stays:** for example,
  `ParseDuration("2 hrs")` is `2h0m0s` (README, Examples). The number, the
  spelling, and the spacing can change. The unit's length decides the
  answer.
- **Law:** one sentence over the domain. For example: "For every finite
  number `n` and every unit name `u` in the table, in any case and with or
  without a space, `ParseDuration(n + u)` is `n` times the length of `u`."
- **New case:** if you cannot write one, the law is still a list of
  examples. Write it again. A new case that only renames a value in the
  example (`/:id` for `/:foo`) does not count.
- **Domain edges:** wider than the examples. A block whose domain is only its
  own examples is not a law. Keep those examples as `Fixed` histories, and as
  rebuilt examples of the general law that explains them.
- **Rebuilt examples:** an example that the law gets wrong shows a missing
  condition, a second law, or a source that disagrees. Say which.
- **Dynamics** are the model's rules, and the histories vary them. For a pure
  function, write "none: one call", and put the variation into the domain.
- **Constraints** hold whatever happens: a count never above its limit, an
  equality that is symmetric, a read that returns the last write. The check
  tests them at every checkpoint.
- **Boundary conditions** are the edges, where real behavior and most
  defects live: empty, zero, `-0`, the size limit, at capacity, the first and
  the last item, nil against empty, cleanup. A boundary that
  the law does not decide goes under open questions. Do not leave it out of
  the grammar.
- **Backing:** `stated` if an authority states it, `observed` if production
  does it but nothing states it, `open` if it is a question. A `stated` law
  is what you ask the developer to approve. It becomes adopted only when they
  do, and only adopted laws become expected results. An `observed` or `open`
  rule stays a limit. List it with the open design questions. It still
  counts as a law for the design grammar triggers.
- **Production output is evidence, never authority.** A rule that you write
  only because production does it is model hacking. Mark that rule
  `observed` and look for authority. An analogy to another documented rule is not
  authority either: mark that law `open`.

Settle these privately too:

- **What it assumes:** what providers, the environment, or neighboring code
  must supply.
- **What else witnesses it:** other ways to observe the same law (a
  component, an integration, a replay).
- **What public state it exposes:** each readable field or getter needs a
  law or a stated limit.
- **What each probe found:** each constraint, dynamic, or boundary becomes a
  law, a history dimension, or a constructed history. Keep a pointer to the
  probe that showed it.

**Always build the strongest oracle the laws need.** Its model predicts every
observation that the approved laws make a claim about. How the oracle is
built is your decision, not the developer's: never offer them a weaker
design, such as checks without a model, a partial model, or fewer
observations, as a choice. If a law truly cannot be modeled yet, say which
part, and state it as a limit.

The law must say more than the code does. If a model of it would only repeat
the implementation, look for the public promise that the code serves.

**A more complex design needs sign-off.** Before you propose, read the
trigger list in `goracle-design` step 1. When a trigger for the
[design grammar](../../docs/instruments/design-grammar.md) card fires (for
example, more than five laws, or a
law with no new case that it predicts), work through the card. Then show
the developer the design it produced, in a few plain lines. Name the step,
and say in a line what it is and why it ran, in terms of their design, not
the trigger: "These seven laws share a lot of state, so I ran a design
grammar: a check that finds the few building blocks the laws share, so the
model stays small and each law reads off the same parts." Then say what
the model keeps, how the laws share it, and any choice between two designs,
with your recommendation. Leave out the card's own terms (preservation
relation, primitives, ablation). Ask them to approve it with the laws. When the
developer adds or splits a law, check the triggers again before you write
the oracle: a sixth law fires one.

Explain each potential law on a caller's example first, and wait for
their reply. Then, in a later message, ask the developer to approve the
potential laws that the authority decides. If an earlier reply already
showed that they understand a law's consequence, ask now, and name that
exchange. When the developer approves a potential law, it becomes an adopted
law, and the oracle file records their decision. If they do not maintain the
repository, its maintainers confirm the laws when they review the pull
request. Potential laws have no default: with no developer present, propose
them and stop.

## 5. Build and run

1. **Install what is missing**, and nothing more: `github.com/chrisprijic/goracle`
   when `go.mod` does not require it. Add no scripts, lint, or other
   config yet. The `goracle-setup` skill's install and "where oracle files
   go" sections have the details: take only what the module needs. If an
   install fails, open [Problems you may hit](references/problems.md).

2. **Write the oracle file.** Follow `goracle-design` from its first step:
   the law block's prose, then the model, the histories, the driver, and the
   check. As you build, tell the developer briefly what each part is for: the
   model computes the expected answer the simple way, the histories are the
   generated inputs and sequences, the driver calls their real code, and the
   check compares the two at each step.

   Writing the oracle can take a while, so keep the developer with you:
   send a short update at each part on what you are
   building and what you are finding out about their code. For example:
   "The model has to track which retries are still waiting, because a
   cancel can arrive between two tries." Each update is a statement, with
   no question in it.

3. **Run it on the unchanged code, through the gap check.** Run the oracles
   only with `goracle gaps` (the command is in `goracle-setup` step 7), never
   with `go test` on its own. It prints each owner file's result first, with a
   failing law's replay, then each gap as it is judged: one command gives
   you the test results and the gaps together. Start it in the background
   with `goracle gaps start` and wait for actionable lines with `goracle gaps
watch` (never polling on a tight timer), as `goracle-setup` step 7
   says, so you act on the first results while it runs.

   A first red run is often the oracle's own setup: an import, a driver
   that calls the code wrongly, or a model that disagrees with an approved
   law. Check that first, and say so in a line if that is what it was. A
   failure that remains under an adopted law is a possible bug. Present it
   like a probe finding, as a class of bugs, with the oracle's smallest
   failing case as the example and the share of its histories that failed.
   If the oracle file fails before any test runs, open
   [Problems you may hit](references/problems.md).

   When it passes, tell the developer what a pass means, the first time:
   "A pass means every law held on every input the oracle tried. The gap
   check shows what it has not tried yet."

4. **Fix each bug the developer confirms, right away, oracle first.** The
   oracle already fails on it. Make the smallest production fix, rerun the
   oracle until it passes, and show both runs: the failure before, the pass
   after. Follow the defect path in `goracle-design` step 7. With the
   oracle failing first, the fix is proved.

   (first session) After the first fix, write the short line that "Your
   goal" describes, and go on closing gaps. At your next stop, show the fix
   in full, and offer the walk-through in that message. Write the offer as a
   statement (you can walk them through the file whenever they want): it is
   not a stop of its own. The oracle is at its simplest now, so it is the
   best moment to see how it is built. If they take it, follow the bug you
   just fixed through the file: the history that produced it, what the
   driver did and saw, what the model expected, and how the check reported
   the difference and shrank it. Show a few lines of the file at each part,
   not a description of it. Then go on.

5. **Apply explicitly approved law changes** and rewrite the law
   block's prose in the same step. Before you show results, check that the
   prose still says what the code does.

**When the oracle passes, close gaps at once, without stopping.** The goal
is to enforce the design fully: every change to the owned code that
changes what it does should break some law. The gap check is the tool for
that. It makes each small semantic change it can to a copy of the owned
code, and shows each one that the oracle does not notice: a gap. Explain
that in a line or two the first time, then show the count of gaps
shrinking as you work. Never call a gap an equivalent mutant: every gap is
behavior the oracle cannot see yet. Take the command and
its flags from `goracle-setup` step 7. Its report goes to the OS temp
directory, outside the repository. While an oracle test fails, it judges
nothing: its file's passing tests still judge, a mutant that no passing
owner test reached is blocked, and the report is provisional: fix the failure
first.

Closing gaps is how the oracle reverse-engineers the production code into
design: each gap is behavior the code has that the oracle does not yet
hold. Capturing it is where new design questions and bugs come from, not a
separate step. For each gap, oracle first: ask why the oracle missed it.
Usually the histories never reach the case, or the check does not look at
that result. Widen the histories or the check, under the laws already
approved, and run the oracle again on the unchanged code:

- If the oracle now fails, it found a bug. Present it, and fix it as above
  once the developer confirms it.
- If closing the gap needs a rule that no approved law states, that is a
  design question. Bring it to the developer.
- If the oracle passes and the gap is closed, go on to the next one.
- If no input can make the change behave differently, because another
  condition already decides the result (`x != 0 && x > 0` becoming
  `x != 0 && x >= 0`), and the code saves no work either, the code it changes
  is redundant. That is not a gap-check bug. Simplify the production code,
  as an optimizing compiler for the oracle would (`x > 0`), rerun, and
  name the lines you removed.
- An `extra-work` gap is a change that gives the same results but does
  more work: the code it changes is a fast path. Keep the fast path, and
  add the bound the gap's directive names to the property
  (`Work.Ratio`), so the oracle rejects losing it.
- If the gap looks like a bug in the gap check itself, show the developer
  the evidence. For example, the check reports a change as unnoticed, but
  the same change applied by hand to a copy of the code makes the oracle
  fail; or the report shows the change never ran. If they
  agree it is a gap-check bug, write it in `oracles-feedback.md` with that
  evidence, so the framework can fix it, and go on. Do not rewrite
  production or weaken the oracle to make it go away.

**Rerun only the gaps you are closing.** A full gap check judges every
mutant again, so do not run one after each change. Pass `--gaps-of <dir>`,
the output directory of the last full check (its report's directory): the
run judges only that check's gaps, by their keys, and runs the baseline of
only their owners. Add `--only <id>` for any other mutant. A gap that this
run reports killed is closed. When you have closed a group of gaps, run the
full check once without `--gaps-of`. It shows whether your changes to the
oracle opened a new gap, and the gap count you show the developer comes
from it.

Group the gaps by function, and tell the developer what you are doing as
you go. After each answer, keep closing gaps: stop only for the developer's
decisions. A gap is never "outside the oracle's scope": the oracle owns
that code, and the gap is behavior in it that no law holds yet. For each
group that no approved law covers, propose the law that would hold it,
with its authority, as a design question, or say that it belongs to
another spot, and name the spot. When the gaps under the approved laws are
closed, present.

## 6. Present

When the gaps under the approved laws are closed, and the oracle has found
bugs or brought up design questions that the developer has settled, stop
and present. Present the same way whenever the developer wants to stop:

- what it found, first: each bug, with what it was, its fix, and the oracle
  run before and after
- what you built
- if they did not take it after the first fix, an offer of the
  walk-through (step 5), following one bug the oracle found
- (first oracle) a suggestion for a second opinion: they can ask you to
  "run several subagents with goracle-review" on the new oracle. If they
  do, start a few one-shot, independent subagents, each told to load
  `goracle-review`, review the oracle file on its own, return its findings,
  and exit (never keep review subagents alive for multi-turn back-and-forth
  or peer-to-peer messaging). Do not act on what they report directly:
  load `goracle-evaluate-review`, and evaluate their findings with it
  first. Show the developer what it confirmed, and what it rejected and
  why.
- an invitation to ask questions
- if they agreed to the feedback log, its path, and a request to send it
  to the maintainers (an issue on github.com/chrisprijic/goracle) when they are done

End with a choice. If the repository's setup is not finished yet: ship it,
or keep going. Once it is set up, the choice is only where to go next. Keeping going means the next
oracle, at another spot from your look-around. Name the other spots you
found, in a line each: each one can be its own session, and they can run
side by side, one agent per spot. Shipping means keeping the
work (a commit, or a pull request): finishing the repository's setup adds `goracle lint`,
which keeps oracle files honest, a block in `AGENTS.md` (or `CLAUDE.md`) so
every agent follows the same rules, and the gap check over all the owned
code. If they choose to ship, load `goracle-setup`, and do it. Do not call
it "taking it to production": it is finishing the setup of their
repository for oracles.

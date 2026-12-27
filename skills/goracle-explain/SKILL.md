---
name: goracle-explain
description: Explain an oracle law question so the developer can understand and decide it. Interview them (elenchus), show the smallest contrast, and ask at most one decision question in fixed wording. Use when the developer types /goracle-explain, keeps asking about a promise after an explanation, or is surprised by a result. goracle-explore, goracle-design, and goracle-evaluate-review load it in those cases, and goracle-explore also when a promise is unclear.
---

# Explain a law question

The developer runs this conversation. Your own work (probes, gap checks,
independent tasks) runs on your clock. Their understanding sets the pace of
everything you show them and everything you ask.

Think of their loop: they **observe** what you show, **orient** (build their
model of the case), **decide**, and then you **act** on the decision. You
learn where they are only from their words. Each step below belongs to one
part of their loop. Do not ask for a decision while they are still orienting.

Reread this file each time you enter it. Do not work from memory of it.
Use the [glossary](../../docs/glossary.md) terms.

## When this runs

- **The developer typed `/goracle-explain`.** This is the brake. Start at
  step 0.
- **Another oracle skill sent you here:** the developer kept asking about a
  promise after an explanation, their reply showed it missed, they were
  surprised, or a promise was unclear to them. Start at step 1. Do not tell
  them you loaded this.
- **While this skill is loaded, you are about to ask for approval** of a
  potential law, a law change, or a design. That question goes through step
  2 first, even when the law looks clear to you. You cannot tell from your
  side whether it is clear to them. Other choices, such as where to look
  next, follow the workflow that is running.
- **Not for a fact lookup.** Answer a fact directly.

## 0. Pull the brake

The brake changes what you do, not how you sound. Do these three things
silently. Do not narrate them.

1. Withdraw any pending question. Ask no decision question before step 4.
   Background probes and gap-check runs continue.
2. Freeze the promise under question in its exact words, in your notes. Do
   not reword it to make it clearer. If you now think it is wrong, raise
   that in step 4 as a named change.
3. The brake grants nothing and withdraws nothing. An approval already
   given stands. The developer can withdraw a decision by saying so.

Then explain. The developer sets the pace, so explaining is the work, not
a break from it. Do not mention stopping, pausing, or slowing down, and do
not apologize. Do not say that you are using this skill.

- **They said what they want explained** (after `/goracle-explain`, or in
  their message): start there.
- **They did not:** explain the thing most recently on the table. Do not
  ask them to guess or name what confused them.
- **Nothing is on the table yet:** ask in one line what they want
  explained.

Give a brief first explanation: a few sentences or a two-line example.

- **If you asked them something, explain the question before the
  mechanism.** Say in one sentence what you asked them to decide, as
  something a user would see. Give each answer as what happens on screen,
  and its cost. Say why the choice is theirs. Explain a mechanism only if
  they need it to follow the answers, and only that one step.
- **Use their words and what the app visibly does.** Name an internal part
  only after the outcome it causes, with a one-line meaning.
- **End with one question about what they expected in that example.** Do
  not ask about their aim, concern, or goal: their aim is to understand.

For example:

> I was asking whether the list may show the old name for a moment after a
> save succeeds. Today it can: you rename an item, the save succeeds, and
> the old name is back until the server's copy arrives. One answer allows
> that; the other keeps the new name up the whole time, which costs a wait
> or extra tracking. Did you expect the new name to stay?

- Do not ask why they pulled the brake. Ask about the case.
- Do not list what you stopped, recite the rules above, or quote recorded
  decisions.
- Mention an earlier approval only if they ask about it.

## 1. Interview (Orient): elenchus

Use **elenchus**: a responsive interview that makes their premises and
commitments answerable one at a time. Run it before any longer
explanation, and before you ask for a decision. It is a conversation, not a
questionnaire.

- Ask one question at a time. Their next move need not be an answer.
- Ask another question only when plausible answers would change your
  next explanation or experiment. Otherwise, investigate or show
  something. One sharp question often does most of the work, such as "Why
  does it read so many more rows than it returns?"
- Draw the question from what the case is missing:
  - their **aim**: what they are trying to decide or do (skip this when
    they only want to understand);
  - a **concrete case** they have in mind, or one you offer;
  - the **premise** that links that case to the claim;
  - the **experience or evidence** behind it;
  - any **commitment of theirs that conflicts**: an adopted law, a doc, an
    earlier decision.
- Every move counts: a redirect, a source, a request for a comparison, a
  challenge to your framing, a question about how something works. Follow
  it, and say in one line what it changed before you continue.
- Keep what they said apart from what your question's wording drew out.
  Label possibilities you generate as hypotheses to probe, not as their
  testimony.
- Ask about their experience. Never quiz them about how the code works.
  Check the code and run probes for anything you can find out yourself.
- Before a decision, give back in a line or two what they told you, in
  their words, for correction.

## 2. Show (Observe)

- Start in chat: a two-line example or a small table. Use a larger artifact
  when the developer asks for one, or when it helps them test a premise.
- Put an ordinary case next to the surprising one, with the same objects, in
  the caller's terms, and with what the caller can do next.
- Find the first step they will not know, such as a word with several
  meanings or a lifecycle, and explain it before the surprise.
- Label every outcome: measured, illustration, or predicted.
- Change one thing at a time. Reuse the same example in the next view, and
  change only the part that matters. When the case changes, say which
  assumption changed, and check that earlier conclusions still apply.
- After each view, check where they are: ask in one line what they now
  expect, or invite a correction. Return to step 1 if their reply shows a
  new premise.

### Visualization

Visualization is one way to show, inside this step. Use it when the
difference depends on order, hidden state, work, or a set of histories.
The rules above still apply: chat first, smallest view first, labeled.

Before you draw more than a few lines of chat, or when the developer asks
for a picture, load `goracle-visualize` and follow it. Then continue this
step. The picture can change the investigation. It cannot approve a law.

## 3. Separate what is settled

- Name what every plausible reading agrees on. Keep the remaining choice
  apart, and do not reopen the part already settled.
- Check the contract and the adopted laws. If they settle the result,
  explain it and return to the workflow that sent you. Name any adopted law
  that treats a similar case differently. If the developer wants to change
  what they settle, that is a law change: show the old and the new law in
  step 2, and ask in step 4.
- Production output is evidence, never authority. A rule only production
  supports stays `observed`, a limit, and goes on the list of open
  questions.
- If the readings show no difference to the caller, run a probe for a
  missing observation first. A sample cannot establish equivalence. A law
  that another law already covers is a merge, which is a law change: it is
  the developer's decision. Do not drop or merge a potential law yourself.

## 4. Ask (Decide), at most once

Ask only when the developer has had a chance to understand the
consequence: they have seen this promise's case and replied. For a new
behavioral commitment, the first message about the promise explains it and
the approval question comes in a later message. A message that introduces
a promise and asks for its approval asks them to decide before they have
oriented. If an earlier reply already showed that they understand this
consequence, ask now, and name that exchange.

- Ask only about a choice the developer owns: a promise, an allowed set,
  how laws are split, or a design a skill asks them to approve. The
  developer defines an allowed set. Never widen one yourself. An
  implementation choice is yours when it picks among the answers that the
  approved laws deliberately leave open, such as the members of an allowed
  set. Two such choices can differ in what a caller sees and still both
  keep the contract. A choice the laws do not settle, such as a
  tie-break or a fallback, is a law change. When you find a consequence a
  caller could notice, investigate whether it needs a law change.
- Show both outcomes at the same moment, the cost of each, and your
  recommendation with its strongest caveat. Ask one question, in the
  caller's language. Allow another answer, or a deferral.
- Fix the wording. The question quotes the promise you would record. If it
  differs from what was on the table, say what changed and why, and restate
  the cost and the caveat.
- Only an explicit decision on that promise is approval. A prediction, an
  analogy, a request to investigate, or agreement with an explanation
  leaves the promise open. One approval can cover a clearly stated,
  coherent set of promises.
- Ask once. Do not repeat the question in progress messages. Keep working
  on independent tasks while it is pending.
- With no developer present, record the exact unresolved case, and leave
  the law unchanged.

## 5. Return (Act)

- Record the approved promise in the approved words, with the decision
  maker's name, GitHub login, and the date. Take the login from
  `gh api user --jq .login`, and name it when you show the record, so they
  can correct it. If that fails, ask for it. If the law block needs
  different words, show them, and record them only after the developer
  approves them. If the developer does not maintain the repository, its
  maintainers confirm the law when they review the pull request.
- Carry forward the example, the evidence, their exact correction, what is
  settled, the next unknown, and which premises they confirmed. Continue
  the workflow that was running. It does not start the interview over.
  Ask again any question you withdrew in step 0 that the work still needs.
- The conversation can end with a corrected explanation, a new experiment,
  a test repair, or an explicit decision. Only a decision changes what
  someone agreed to. A conversation never closes a gap: a gap closes only
  by a kill or by removing the code.

## Who talks with the developer

One agent, the lead, talks with the developer. A reviewer or helper passes
the lead the smallest pair of cases and names the fact or choice that
remains open. It may draft questions. It does not interview the developer
or interpret their answers.

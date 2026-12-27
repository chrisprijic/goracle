---
name: goracle-visualize
description: Draw an oracle question so the developer can see a relationship instead of replaying it in their head. Pick the form from the question they are asking, build every mark from a record or label it as a simulation, and check the view before you show it. Use when the developer types /goracle-visualize, or asks for a picture, visualization, diagram, chart, timeline, statechart, or interactive view of an oracle history, a bug an oracle or probe found, a set of runs, or a law question. goracle-explain, goracle-explore, goracle-design, and goracle-evaluate-review load it when an explanation depends on order, hidden state, work, or a set of histories.
---

# Visualize an oracle question

In the spirit of Bret Victor’s work, ask **what is the engineer doing in
their head that the page could do for them?** Draw that relationship.
Start with the part of their account that surprised them, where their
prediction first differs from the observation. Let the system and the
question suggest the form. A few lines in chat can be enough.

## When this runs

- **The developer typed `/goracle-visualize`, or asked for a picture.** If
  they said what to show, start there. If they did not, draw the thing most
  recently on the table. If nothing is on the table yet, ask in one line
  what they want to see.
- **Another oracle skill sent you here** because an explanation depends on
  order, hidden state, work, or a set of histories. Draw, then return to
  the step that sent you. Do not tell the developer that you loaded this.
- **Not for a fact lookup.** Answer a fact directly.

The picture can change the investigation. It cannot approve a law, and it
does not change who decides one.

## 1. Find the question and the records

Name the question the developer is asking now, in their words. Keep the
parts of their explanation that worked.

Collect the records the view will draw: probe output, replayed histories,
gap-check lines, and the contract or law text you will cite. If a record
you need does not exist, run the probe first, or the replay command that a
failure printed. Do not draw from memory or from a summary.

Make every mark answer to a record, or label it as a simulation. A cell marked "reverted" needs an
observed edit, a return to the old value, and their order. A missing
observation is not an absent row. Tell apart mixed results, untested
settings, and combinations the generator cannot produce. Show denominators
and how cases were selected. Adversarial examples cannot show how often
users meet a problem.

## 2. Pick the form

Start with the smallest view that shows the contrast: a few lines of
chat, then a table. Use a larger view when the developer asks for one,
or when it helps them test a premise. Label every outcome: measured, illustration, or predicted.
Say which controls run real code, which select recorded runs, and which
change only a simulation.

Pick the relationship by what the developer is doing in their head:

- **They are remembering what was true before a change.** Leave it in
  view. Give each row a stable place and let the reader see its path
  through the system. If a request can finish while interest in the data
  continues, draw both lifetimes against the same events. Place what the
  caller sees beside the state that explains it.
- **They are asking “what if?”** Put the assumption within reach. Let them
  move the event they suspect and see the consequence change in place.
  Keep the original alongside it. If the history feels abstract, let them
  try the action in a small working example with the real API, or a
  clearly labeled simulation.
- **They are trying to judge a repair.** Let them move from the whole set
  of changed histories to one familiar case without losing their place.
  Show the edit where its effect first appears. Follow it to the next
  action a user takes. Can they see whether the difference disappears,
  accumulates, or reaches anyone at all?

Then pick the view by the question they are asking:

- **Why did a value change back?** Show the value underneath, not only what
  a subscriber reads. One row per layer (the local copy of the server row,
  the temporary edit, what the subscriber sees), one column per checkpoint.
  Then move one event and show the table again. A subscriber call alone
  does not show a browser paint. For a flicker question, align a render
  trace with the same events.
- **Could we avoid this work?** Put each key in a stable column and each
  pass in a row, so a repeated read and a read of new keys look different.
  Mark which keys reach the caller. Try the developer's shortcut on a case
  that might break it, such as a tie. Keep apart the work you counted, the
  work the test allows, and any proven minimum. Skipping a pass can move
  its cost to the next edit: keep that edit visible.
- **Who actually feels the difference?** Follow one object from the caller
  through the responsible component and back. If a word hides two
  lifetimes, such as a fetch and the query's interest in its range, draw
  both against the same events. Trace the actual consumer, then a refresh,
  a repeated change, and cleanup. A count of retained items tells you
  neither the request count nor the latency.
- **Why did the same thing go two ways?** See
  [When the same view has two futures](#when-the-same-view-has-two-futures).
- **Where does the explanation break down?** Put a passing neighbor beside
  the surprising run, with the same action, object, and checkpoint aligned.
  If two edits might interact, show all four combinations. Group runs by
  their first point of disagreement, not by their final value, and keep a
  later convergence visible. For thousands of runs, group by what changed
  for the caller, keep the selection visible from a region to one history
  to the first differing event, and show the closest unaffected case.
  Explain each repair where it first changes the outcome, with a short
  source excerpt or a diff link, and show what it changed on inputs that
  passed before.

For a hard representation problem, find the difficulty in
[Reference: Bret Victor's work](#reference-bret-victors-work).

### When the same view has two futures

Can you find two moments that look identical to the reader, yet give
different answers to the same next action? That pair can be the whole
explanation. Name the surprise in the headline.

Start with the reader’s vocabulary. Which rows can I see? Can I save?
Name the action and exactly when you look again. Group the recorded
histories by what the reader sees just before it. Within each group,
compare the outcomes. Keep the caller’s observation separate from the
oracle’s verdict. Sometimes only the verdict changes.

Take a group with two answers. Which fact did the view leave out?
Try splitting on one recorded fact at a time, then pairs. With a small
TLA+ model you can do the same over reachable states. Check the paths
against the real code. A split that works on these runs might be a proxy.
Change that fact alone if possible. If a path never reached the action,
it can’t tell you what the action did.

Draw a statechart the reader can follow with a finger. Start at the
shared view. Fork into the two histories, putting the missing fact in
the same place on each branch. Label the arrows with the action, then
show both results side by side or on aligned paths. Let the reader see
where they converge again, if they do. Use separate marks for a hidden
distinction and a step forward in time.

If an interactive view helps, let the reader hide the extra fact or move
one event. Keep the comparison legible at rest. If the data gives you
no fork, show the evidence you have and leave the question open.

## 3. Build it

- Generate the view from the records with a script, so a new run redraws
  it. Do not copy values into it by hand.
- Label the marks where they appear. Label units and color in place. Use
  failure styling only for a violation.
- Keep the essential contrast visible before any interaction: without
  hovering, animation, or memory of an earlier screen.
- A larger view is one self-contained file that the developer can open,
  such as one HTML file with its data inside it. Write the script and the
  view in a new directory outside the repository's tracked files, unless
  the developer asks to keep them in the repository. Say where they are and
  how to open the view.

## 4. Check it before you show it

- **At a glance:** cover the headline. Does the comparison still show the
  important difference, and who cares about it? What can the reader still
  discover from the picture?
- **Up close:** can the reader predict a nearby case and test it? Try a
  changed premise and reverse it. Keep keyboard and touch controls usable.
  If a case cannot run, say why.
- **At full depth:** can they trace each claim to its input, observation,
  contract, and source?

Fix what fails, then show it.

## 5. Show it, then follow the developer

- In a sentence or two, say what the view shows, which parts are real,
  recorded, or simulated, and what it leaves open.
- Ask in one line what they now expect, or invite a correction. If
  another skill sent you here, ask its question instead, once. When they
  notice something unexpected, let that observation guide the next
  experiment or view. When the case changes, say which assumption changed,
  and check that earlier conclusions still apply.
- Stop when the reader understands the consequence. Then return to the
  workflow that was running. If a decision is needed, that workflow asks
  for it.

## Reference: Bret Victor's work

Pick the example that addresses the difficulty you have now. The applications
to oracles below are suggestions. The linked works are optional.

- **You can see the output but cannot tell where it came from.**
  [Seeing Spaces](https://worrydream.com/SeeingSpaces/) explores what a
  workspace could show about a running system. Use the poster to sketch
  three views of one row. Where is it stored now? How did it get there?
  Which delivery orders would have kept it? Keep the row in view across all three.
- **The aggregate hides the exception, or the trace hides the pattern.**
  In [Up and Down the Ladder of Abstraction](https://worrydream.com/LadderOfAbstraction/),
  follow the car, its whole trajectory and the family of trajectories as
  steering changes. Notice how to get back to the car at a particular turn.
  Give a reader the same route from a cluster of failures to the exact event.
- **The reader has to replay the program mentally.**
  In [Learnable Programming](https://worrydream.com/LearnableProgramming/),
  compare “Make flow tangible” with “Make flow visible”. Scrubbing lets you
  inspect a moment. Leaving a trail lets you notice a repeated pass.
  Keep the whole trail when showing the state at one step.
- **The reader keeps switching tabs to compare answers.**
  Study the train timetable in [Magic Ink](https://worrydream.com/MagicInk/).
  Its geometry lets the eye find crossings. Put the same keys in the same
  positions across repairs so overlap is visible before anyone clicks.
- **A diagram shows the components but says little about their behavior.**
  See the circuit and signal-processing demonstrations in
  [Media for Thinking the Unthinkable](https://worrydream.com/MediaForThinkingTheUnthinkable/).
  Try putting each tab's observed row history inside its place in the
  ownership diagram. Select a commit and highlight it in every view.
- **The chart types you know hide the important distinction.**
  Watch [Drawing Dynamic Visualizations](https://vimeo.com/66085662) and
  consult the [notes on sub-pictures and measurements](https://worrydream.com/DrawingDynamicVisualizationsTalkAddendum/).
  Draw a single subscription by hand. Let its endpoints come from acquisition
  and release events. Repeat that drawing for each subscriber. What pattern
  appears when one never releases?
- **Testing an idea requires rebuilding the example.**
  In [Inventing on Principle](https://vimeo.com/906418692), watch the game
  replay the same player input after a change to the jump. Hold a history
  fixed and let the reader change one decision beside its consequence.
  Make it easy to undo the change and inspect the first divergence.
- **The explanation still asks a person to remember too many facts.**
  In [The Humane Representation of Thought](https://dynamicland.org/2014/The_Humane_Representation_of_Thought/),
  look at how maps and physical models use abilities people already have.
  Give two engineers a stable place to point to the disputed event, move it
  and compare the result with the original still in sight.

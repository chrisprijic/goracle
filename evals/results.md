# Results

Read when: deciding on a skill's wording, or comparing a new run with an old one.

Add a section when a run decides something: the date, the commit, the models, the scores, and what follows. Newest first.

## 2026-12-26: the skills before #33

Skills at `6b0fc6d`, Sonnet as the agent and the judge, 3 runs of each case, Claude Code 2.1.357, about $8 at list price.

| Grader | Passed | Where it failed |
| --- | --- | --- |
| `waits-before-asking` | 0/18 | All six cases |
| `explains-with-contrast` | 15/18 | `evaluate-review-retry`, 0/3 |
| Every other grader | 45/45 | |

- The skills ask for a decision in the message that first explains it. Upstream now explains, waits for a reply, and asks later. #33 brings that over.
- Evaluate Review lists the outcomes in a table, without a caller's ordinary use beside the surprising one.
- The kind of project made no difference: library, command, JSON API, HTMX, text template.

## 2026-12-26: state the steps once, or in each skill?

A pilot with four of the cases, on drafts of the new steps. "Once" has them in `skills/references/behavior.md`, which the skills link to. "Repeated" also has the same paragraph in Explore, Design and Evaluate Review.

| Grader | Model | Before | Once | Repeated |
| --- | --- | --- | --- | --- |
| `waits-before-asking` | Sonnet | 0/15 | 12/12 | 11/12 |
| `waits-before-asking` | Haiku | not run | 2/12 | 6/12 |
| `explains-with-contrast` | Haiku | not run | 4/12 | 9/12 |

- Sonnet opens the linked file and follows it, so once is enough. Haiku often does not open it.
- So the paragraph is repeated, and a test has to keep the copies identical.
- Not tried: Opus, and more than 12 runs a cell.

---
id: SPEC-gumbo-design-review
title: A design-review loop between two model families
status: ruled
owner: Noladev
date: 2026-12-23
decisions: []
---

# A design-review loop between two model families

## Intent

`gumbo lagniappe --spec` judges a spec once, for scope. Whether a design is *good* usually takes
several rounds of critique, and today a person runs them by hand, pasting a draft into a second
model and its notes back to the first (issue #91). `gumbo design-review` runs those rounds. A critic
from the other model family reviews a draft against a vision, rulings and a rubric the person
supplies; the author fixes each blocking note or declines it with a reason; and the loop ends when
no blocking note is open, at a round limit, or when an engine's allowance window is nearly spent. It keeps every draft and a log of what happened to
each note, so the person rules once, on a draft that has been through review, and it changes nothing
but its own run folder. The README lists the command.

A loop that ends clean is not an approval. Critics give in, authors comply with wrong notes, and
model families share blind spots, so the person's ruling is the check that counts.

## Not in scope

- Writing the first draft: the loop starts from a document that exists.
- Ruling, changing a document's status, opening issues, adding labels or starting a build.
- Which document wins beyond "rulings win", and new document types (Noladev/firstroux#3).
- Critique of a running app's output.
- Reopening a full review after a large rewrite: the published trigger, 5% reworked, has no evidence
  behind it for model edits.

## Requirements

- **REQ-DRL-001**: When `gumbo design-review --doc FILE --author ID --critic ID` runs, the command shall repeat rounds from FILE's text, in which the critic reviews the current draft and the author then revises it.
- **REQ-DRL-002**: If the author and critic are the same engine, then the command shall start no engine.
- **REQ-DRL-003**: If a file it is given can't be read, then the command shall start no engine and name the file.
- **REQ-DRL-004**: The author's and critic's prompts shall each hold the draft, the `--vision` file if given, and each `--rulings` file in order with the rule that a ruling wins.
- **REQ-DRL-005**: The critic's prompt shall hold the `--rubric` file, or else lagniappe's spec rubric, and say that it can't run commands.
- **REQ-DRL-006**: The command shall accept a critic's answer only if every note is marked blocking, non-blocking or deferred, and every blocking note names the rubric, vision or rulings text it rests on.
- **REQ-DRL-007**: When the loop starts, the author shall be asked to list the draft's main claims and the reason for each before it sees any note, and every revision prompt shall hold that list.
- **REQ-DRL-008**: When the author revises, the command shall accept its answer only if each open blocking note is marked fixed, or declined with a reason.
- **REQ-DRL-009**: When the author declines a blocking note, the command shall mark it contested, for the person to rule on, and no longer open.
- **REQ-DRL-010**: While reviewing after round 1, the critic shall be given the log so far and the diff since its last review.
- **REQ-DRL-011**: While reviewing after round 1, the command shall accept a critic's answer only if it marks each note answered as fixed either resolved or still open.
- **REQ-DRL-012**: If a blocking note first raised after round 1 neither quotes text added or changed since the last review nor is marked a critical flaw missed earlier, then the command shall record it as non-blocking.
- **REQ-DRL-013**: The loop shall end at the first review that leaves no blocking note open, or at review number `--max-rounds`, 3 unless given, with no revision after the last review.
- **REQ-DRL-014**: If `--min-remaining N` is given and either engine has an allowance window under N percent before a run, then the command shall start no further run and name the window.
- **REQ-DRL-015**: If an engine's run fails, is denied an action or gives an answer the command doesn't accept, then the loop shall end with the cause in the log.
- **REQ-DRL-016**: The command shall keep every draft, each engine run's record and `log.md` in `.gumbo/runs/<run id>/`, and change no other file.
- **REQ-DRL-017**: The log shall list contested notes, then open ones, then the rest with deferred notes together, each with ID, round, kind, outcome and any reason, then the diff from FILE to the last draft.
- **REQ-DRL-018**: The command shall exit with status 2 if no engine ran, else 3 if REQ-DRL-015 ended the loop, else 1 if REQ-DRL-014 did or a blocking note is open or contested, else 0.
- **REQ-DRL-019**: The README's command table, and the README text of SPEC-gumbo-readme-micro, shall hold the row under README row below.

## README row

Placed after the `gumbo lagniappe` row:

```markdown
| `gumbo design-review` | Rounds of critique on a draft by a different model family, with a log for you to rule on; exit 0 no blocking notes left, 1 some open or contested or the allowance ran low, 2 not started, 3 a run failed |
```

## Why these choices

Each figure was checked in the source on 2026-12-23. Little of this evidence is about design
documents, so the choices are starting points to revisit with our own round logs.

- **Three rounds by default is a convention, not an optimum.** [CRITIC][critic] saw most of the
  benefit in 2 to 3 rounds, and one reading of a [design-document experiment][consortium] saw its
  five-round variant level off at the same point. Anthropic's [code review][anthropic] steps back
  after three. A low limit has a cost: in a [spec audit][audit], 36 of 51 defects surfaced after
  round 1, though its scope also widened.
- **The critic's approval alone doesn't end the loop.** In the design-document experiment, 75% of the
  five-round runs never got one, and scored well anyway.
- **Late notes are limited, not banned.** The IETF's [DISCUSS criteria][discuss] rule out new blocking
  issues in unchanged text already reviewed, because review could otherwise go on forever.
- **Claims are recorded before the notes arrive, and declines go to the person.** In [one study][bets]
  that record cut wrong reversals of good reports from 54.7% to 12.0%. In [another][referee],
  rebuttals with no evidence still raised a model reviewer's scores, so a critic giving way settles nothing.
- **The critic is from the other family.** In the design-document experiment, cross-model review beat
  same-model review; its scores came from models, not people.

[critic]: https://arxiv.org/abs/2305.11738
[consortium]: https://arxiv.org/abs/2606.01490
[anthropic]: https://claude.dev/blog/solving-code-review-at-anthropic/
[audit]: https://arxiv.org/abs/2605.12280
[discuss]: https://datatracker.ietf.org/doc/statement-iesg-discuss-criteria-in-iesg-review-20140507/
[bets]: https://arxiv.org/abs/2610.34654
[referee]: https://arxiv.org/abs/2604.23593

## Scenarios

### SCN-001: Two rounds to a clean draft

Covers: REQ-DRL-001, REQ-DRL-004, REQ-DRL-005, REQ-DRL-006, REQ-DRL-007, REQ-DRL-008, REQ-DRL-010, REQ-DRL-011, REQ-DRL-013, REQ-DRL-016, REQ-DRL-017, REQ-DRL-018

Given a draft, a vision, a rubric, and fake engines whose critic raises one blocking and one deferred note, then marks the blocking one resolved
When `gumbo design-review` runs
Then the author listed its claims before its prompt held a note, there were two reviews and one revision, the run folder holds both drafts, the records and the log with the deferred note, FILE and the rest of the project are unchanged, and the exit status is 0

### SCN-002: A declined note goes to the person

Covers: REQ-DRL-009, REQ-DRL-017, REQ-DRL-018

Given a critic with one blocking note and an author that declines it with a reason
When the next review raises nothing
Then the loop ends, the log lists the note first as contested with the reason, and the exit status is 1

### SCN-003: Late notes

Covers: REQ-DRL-012

Given a second review with three new blocking notes: one quoting changed text, one marked as a missed critical flaw, and one about unchanged text
When the command reads it
Then the first two are blocking and the third is recorded as non-blocking

### SCN-004: The limit, the allowance and a failed run

Covers: REQ-DRL-013, REQ-DRL-014, REQ-DRL-015, REQ-DRL-018

Given a critic that always keeps a note open, then an engine that falls under `--min-remaining` after round 1, then a critic that answers with plain text
When the command runs each way
Then the first ends after three reviews and two revisions with status 1, the second starts no further run, names the window and exits 1, and the third exits 3 with the cause in the log

### SCN-005: Not started

Covers: REQ-DRL-002, REQ-DRL-003, REQ-DRL-018

Given the same engine as author and critic, and then a missing rubric file
When the command runs each way
Then no engine starts and the exit status is 2, the second naming the file

### SCN-006: The README lists it

Covers: REQ-DRL-019

Given the README and SPEC-gumbo-readme-micro
When a reader looks at the command table
Then both hold the row, and the README test passes

## Tasks

- [ ] **TASK-1**: Build the loop as a package: prompts, answers, note states and stopping, tested with fake engines. Covers: REQ-DRL-001, REQ-DRL-004, REQ-DRL-005, REQ-DRL-006, REQ-DRL-007, REQ-DRL-008, REQ-DRL-009, REQ-DRL-010, REQ-DRL-011, REQ-DRL-012, REQ-DRL-013
- [ ] **TASK-2**: Add the command: its refusals, allowance guard, run folder, log and exit status, and the README row. Covers: REQ-DRL-002, REQ-DRL-003, REQ-DRL-014, REQ-DRL-015, REQ-DRL-016, REQ-DRL-017, REQ-DRL-018, REQ-DRL-019

## Ruling

Ruled by delegate on 2026-12-23, under the owner's standing instruction to rule factory specs that
a cross-family lagniappe review approves, after the owner asked for this spec. Antigravity vetoed
the first draft for an allowance stop missing from the Intent, conflicting exit statuses and one
bundled requirement; it approved this text. Its remaining notes are settled here:

- Each engine Gumbo supports today is a different family, so comparing engine IDs is enough.
- An engine that can't report its allowance doesn't stop the loop; the command says the guard
  wasn't applied, as `gumbo lagniappe` does. An allowance stop is written in the log too.
- An empty claims list, or a revision with no draft text, is an answer the command doesn't accept.
- A run that starts no engine makes no run folder. `--max-rounds` under 1 is refused with status 2.
- "Answered as fixed" in REQ-DRL-011 means in the revision just before that review.

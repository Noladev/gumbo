---
id: SPEC-gumbo-lagniappe-no-verdict
title: A judge that never judged gives no verdict, not a veto
status: ruled
owner: Noladev
date: 2026-12-08
decisions: []
---

# A judge that never judged gives no verdict, not a veto

## Intent

Lagniappe fails closed: if the judging engine errors, times out, is denied an action or answers
with something that isn't a verdict, the change is not approved. Today that outcome is recorded
and printed as a veto, so a caller reads "the judge rejected this" when the judge never looked.
Lagniappe shall report these runs as **no verdict**, distinct from a veto and still never an
approval, and say what stopped the judge (issue #3). A dispatch's evidence shows the same.

## Not in scope

- Splitting a large diff, or retrying the judge inside lagniappe. A dispatch already retries
  once, and that retry runs the judge again.
- Changing which actions the judging engine may take.
- Changing what a dispatch does after a review that isn't an approval.

## Requirements

- **REQ-NOV-001**: If the judging engine errors, times out or is denied an action, or its answer is not a valid verdict, then lagniappe shall record the run with no verdict, rather than a veto, and with the cause as the result's summary.
- **REQ-NOV-002**: The lagniappe check shall never count a run with no verdict as an approval.
- **REQ-NOV-003**: When a run ends with no verdict, `gumbo lagniappe` shall print `NO VERDICT` followed by the cause, and exit with status 3.
- **REQ-NOV-004**: If the engine was denied actions, then the cause lagniappe records and prints shall name each denied action.
- **REQ-NOV-005**: When a dispatch's review ends with no verdict, the dispatcher shall record that attempt's status as `no verdict` and show `no verdict` and its cause as the review's result in the evidence.

## Scenarios

### SCN-001: A denied action

Covers: REQ-NOV-001, REQ-NOV-002, REQ-NOV-003, REQ-NOV-004

Given a fake engine that finishes but reports it was denied the action `command`
When `gumbo lagniappe` judges a diff with it
Then it prints `NO VERDICT` naming `command`, exits 3, and its run record has no verdict

### SCN-002: An answer that isn't a verdict

Covers: REQ-NOV-001, REQ-NOV-002

Given a fake engine that answers with plain text
When lagniappe judges a spec with it
Then the outcome is not an approval and its run record has no verdict

### SCN-003: In a dispatch

Covers: REQ-NOV-005

Given a dispatch whose judge errors on the first review and approves on the retry
When the dispatch ends
Then the first attempt's status is `no verdict`, and the evidence shows `no verdict` and the
engine's error for the first review, not a veto

## Tasks

- [x] **TASK-1**: Report no verdict from lagniappe, in its outcome, run record and command. Covers: REQ-NOV-001, REQ-NOV-002, REQ-NOV-003, REQ-NOV-004
- [ ] **TASK-2**: Show no verdict in a dispatch's attempt status and evidence. Covers: REQ-NOV-005

## Ruling

Ruled 2026-12-08 by delegate, under the owner's standing instruction to rule factory specs that a
cross-family lagniappe review approves. Antigravity approved the draft with notes; the clarified
text was approved again, and its notes on scenario wording were applied before ruling.

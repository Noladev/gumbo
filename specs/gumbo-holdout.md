---
id: SPEC-gumbo-holdout
title: Holdout tests the building agent never sees
status: ruled
owner: Noladev
date: 2026-12-09
decisions: []
---

# Holdout tests the building agent never sees

## Intent

An author that can read the tests it's measured by can bend its work, or the tests, to pass
them; issue #7 records a builder that altered its own scorer. Holdout tests are kept from the
author, the way a model is scored on a test set it never trained on. The owner ruled the v0
shape: holdout tests live in a separate source the author's workspace never holds; another model
family can write them from the spec's scenarios; a dispatch copies them in only after every task
is approved, runs its locked checks with them in place, then removes them; and a failure says
only that holdout tests failed. `gumbo intake` passes the source on, and the holdout run's
results stay in a local run record.

## Not in scope

- Stopping an author that deliberately fetches the holdout source with the person's own
  credentials. V0 keeps holdouts out of the author's workspace, prompt and feedback.
- Running holdouts again after a CI round, or retrying the author after a holdout failure.
- Pushing or publishing holdout tests; the person keeps their holdout repository.
- Checking what `gumbo holdout write` produced, beyond it landing in DIR; the person reviews it.
- Git access for a remote source: it uses the person's own, and Gumbo stores no credentials.

## Requirements

- **REQ-HLD-001**: The `gumbo dispatch` command shall take `--holdout SOURCE`, where SOURCE is a git repository URL (its default branch) or a local folder.
- **REQ-HLD-002**: The `gumbo intake` command shall take `--holdout SOURCE` and pass it unchanged to each dispatch.
- **REQ-HLD-003**: The dispatcher shall not name the holdouts or their source in any author's prompt or feedback.
- **REQ-HLD-004**: When a dispatch given `--holdout` has every task approved (or its one attempt, for a spec without tasks), the dispatcher shall copy the source's files, apart from its `.git` folder, into a folder outside the worktree, and not before.
- **REQ-HLD-005**: When the holdouts are copied, the dispatcher shall place each file in the worktree at its path in the source, run the locked checks, then remove the placed files and restore any file they replaced, whether or not a check fails.
- **REQ-HLD-006**: If the holdouts can't be copied, then the dispatcher shall end the dispatch not ready, before pushing anything.
- **REQ-HLD-007**: If any locked check fails with the holdouts in place, then the dispatcher shall end the dispatch not ready, before pushing anything.
- **REQ-HLD-008**: If the worktree differs from the last commit after the holdouts are removed, then the dispatcher shall end the dispatch not ready, before pushing anything.
- **REQ-HLD-009**: The evidence shall say only whether the holdouts passed, failed, couldn't be read or were left behind, without the source, file names, check output or a count of failures.
- **REQ-HLD-010**: The dispatcher shall record the holdout checks' exit codes in a local run record of its own, with the action `holdout`.
- **REQ-HLD-011**: The dispatcher shall delete its copy of the holdouts before the dispatch ends, however it ends.
- **REQ-HLD-012**: The `gumbo holdout write --spec FILE --engine ID --into DIR` command shall have the engine write test files into DIR from the spec's scenarios, with the project readable and only DIR writable.

## Scenarios

### SCN-001: Holdouts pass

Covers: REQ-HLD-001, REQ-HLD-003, REQ-HLD-004, REQ-HLD-005, REQ-HLD-009, REQ-HLD-010, REQ-HLD-011

Given a holdout folder holding `hidden_test.go`, and a dispatch with `--holdout` whose author prompts never mention it
When every task is approved and the locked checks pass with `hidden_test.go` in place
Then the evidence says the holdouts passed, the branch has no `hidden_test.go`, a `holdout` run record exists, and the copy is gone

### SCN-002: Holdouts fail

Covers: REQ-HLD-007, REQ-HLD-009

Given a holdout test the build fails
When the dispatch runs the holdouts
Then it ends not ready without pushing, and the evidence says only that the holdouts failed

### SCN-003: A holdout left behind

Covers: REQ-HLD-008

Given a holdout file that a check copies elsewhere in the worktree
When the holdouts are removed
Then the dispatch ends not ready without pushing

### SCN-004: Writing holdouts

Covers: REQ-HLD-012

Given a spec with scenarios and an empty folder
When `gumbo holdout write` runs with a fake engine
Then the engine was asked to write tests from the scenarios, in that folder only

### SCN-005: Intake and an unreadable source

Covers: REQ-HLD-002, REQ-HLD-006

Given `gumbo intake --holdout` naming a folder that doesn't exist
When intake dispatches an issue whose tasks are all approved
Then the dispatch was given the same source, and ends not ready without pushing

## Tasks

- [ ] **TASK-1**: Run holdouts in a dispatch, and pass `--holdout` from intake. Covers: REQ-HLD-001, REQ-HLD-002, REQ-HLD-003, REQ-HLD-004, REQ-HLD-005, REQ-HLD-006, REQ-HLD-007, REQ-HLD-008, REQ-HLD-009, REQ-HLD-010, REQ-HLD-011
- [ ] **TASK-2**: Add `gumbo holdout write`. Covers: REQ-HLD-012

## Ruling

The v0 shape (a separate source fetched only after the author is done, written by the other
model family from the scenarios, pass/fail only to the author, files placed in the worktree for
the locked checks then removed) was ruled by the owner on 2026-12-09. The spec text was ruled by
delegate the same day, under the owner's standing instruction to rule factory specs that a
cross-family lagniappe review approves: Antigravity vetoed the first draft (the prompt promise had
no requirement; one requirement bundled two commands) and approved the fixed text with notes.

---
id: SPEC-gumbo-dispatch-pr
title: Dispatch to a pull request, with CI failures sent back to the author at most twice
status: ruled
owner: Noladev
date: 2026-12-07
decisions: []
---

# Dispatch to a pull request, with CI failures sent back to the author at most twice

## Intent

SPEC-gumbo-dispatch stops at a local branch and an evidence file. With `--pr`, a dispatch that
ends ready goes further: Gumbo pushes the branch, opens a draft pull request whose description is
the evidence, and waits for the repository's CI. When CI fails, the failing jobs' logs go back to
the author for a CI round, handled like a dispatch attempt, and at most two rounds run. The cap
keeps a stuck run from spending the allowance; a person still reviews and merges.

## Not in scope

- Merging, approving, closing or requesting reviewers.
- Review comments on the pull request; only CI results go back to the author.
- Forges other than GitHub. Gumbo uses the `gh` CLI and the person's own login.
- Updating a pull request from an earlier dispatch.

## Requirements

### Setup

- **REQ-DPR-001**: If `--pr` is given and the repository has no `origin` remote or `gh` isn't logged in, then the dispatch command shall not start, exiting with status 2.
- **REQ-DPR-002**: If `--pr` is given and neither `--base` nor the person's checkout is on a local branch, then the dispatch command shall not start, exiting with status 2.

### Opening

- **REQ-DPR-003**: When a dispatch with `--pr` has a ready attempt, Gumbo shall push its branch to `origin` and open a draft pull request from it into the base branch, with `evidence.md` as its description.
- **REQ-DPR-004**: The dispatcher shall push only the dispatch's own branch, without force.
- **REQ-DPR-005**: The dispatcher shall never merge, approve or close a pull request.

### CI

- **REQ-DPR-006**: When a push succeeds, the dispatcher shall wait for the pull request's CI checks to finish, for at most `--ci-minutes` (30 unless given).
- **REQ-DPR-007**: If no CI check appears within two minutes of a push, then Gumbo shall treat the pull request as having no CI and say so in the evidence.
- **REQ-DPR-008**: When every CI check passes or is skipped, or there is no CI, Gumbo shall mark the pull request ready for review.
- **REQ-DPR-015**: While less than two minutes have passed since a push, Gumbo shall not treat CI as passed, so checks that appear late are waited for.
- **REQ-DPR-009**: If a CI check fails, then Gumbo shall run a CI round: an author run with the failed checks' names and the end of their logs in its prompt, then the commit, locked checks and review of a dispatch attempt, and when the round is ready, a push.
- **REQ-DPR-010**: The dispatcher shall run at most two CI rounds per dispatch, with no retry inside a round.
- **REQ-DPR-011**: If CI times out, fails after the last round, or a round isn't ready, then Gumbo shall leave the pull request as a draft.
- **REQ-DPR-012**: When a push succeeds or the dispatch ends, the dispatcher shall set the pull request's description to the current `evidence.md`.
- **REQ-DPR-013**: The evidence shall list each CI wait's checks with their result and link.
- **REQ-DPR-014**: When a dispatch with `--pr` ends, the dispatch command shall exit with status 0 if the pull request is ready for review, and 1 otherwise.

## Scenarios

### SCN-001: CI passes

Covers: REQ-DPR-003, REQ-DPR-004, REQ-DPR-005, REQ-DPR-006, REQ-DPR-008, REQ-DPR-012, REQ-DPR-013, REQ-DPR-014

Given a ready dispatch with `--pr`, a local bare repository as `origin` and a fake `gh` whose checks pass
When the dispatch ends
Then the branch is on `origin`, one draft pull request was opened with the evidence and then marked ready, the evidence lists the checks, nothing was merged, and the exit status is 0

### SCN-002: A CI round fixes a failure

Covers: REQ-DPR-009, REQ-DPR-012, REQ-DPR-013, REQ-DPR-014

Given CI that fails on the first push with a log line and passes on the second
When the dispatch ends
Then the author's CI-round prompt held the failed check and log line, the branch was pushed twice, the pull request is ready, and the exit status is 0

### SCN-003: CI keeps failing

Covers: REQ-DPR-010, REQ-DPR-011, REQ-DPR-014

Given CI that always fails
When the dispatch ends
Then exactly two CI rounds ran, the pull request is still a draft, and the exit status is 1

### SCN-004: No CI

Covers: REQ-DPR-007, REQ-DPR-008

Given a fake `gh` that never reports a check
When the dispatch ends
Then the evidence says there was no CI and the pull request is ready

### SCN-006: A check that appears late

Covers: REQ-DPR-015

Given a fake `gh` whose one check passes at once, and whose second check appears a moment later and fails
When the dispatch waits for CI
Then CI fails rather than passing on the first check alone

### SCN-005: Refusing to start

Covers: REQ-DPR-001, REQ-DPR-002

Given `--pr` with no `origin`, or with `gh` logged out, or on a detached checkout with a commit as `--base`
When dispatch runs
Then no worktree is created and the exit status is 2

## Ruling

Ruled 2026-12-07 by delegate, under the owner's standing instruction to rule factory specs that a
cross-family lagniappe review approves. Antigravity approved the first draft with notes only.

Amended 2026-12-08: REQ-DPR-015 added after the first live intake run, where a review bot's check
appeared after the others had passed and Gumbo called CI passed without it.

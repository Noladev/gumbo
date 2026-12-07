---
id: SPEC-gumbo-intake
title: Intake, dispatching approved GitHub issues
status: ruled
owner: Noladev
date: 2026-12-07
decisions: []
---

# Intake, dispatching approved GitHub issues

## Intent

Gumbo's work list is the repository's GitHub issues, and a person approves work by adding the
`approved` label (CONCEPT §5, CAPABILITIES). `gumbo intake` takes approved issues oldest first, up to a
limit, checks that someone with write access approved each, dispatches the spec it names with `--pr`
from the default branch, links the pull request to the issue, and reports back on the issue with
labels and a comment. A person still starts intake, or schedules it, and still merges.

## Not in scope

- Turning issues, CI failures or alerts into specs or draft issues.
- Writing or approving specs; the issue names a spec already on the default branch.
- Running dispatches in parallel.
- Forges other than GitHub, through the `gh` CLI and the person's own login.

## Requirements

### Choosing work

- **REQ-INT-001**: When `gumbo intake` runs, it shall choose from the repository's open issues that carry the approval label (`approved` unless `--label` is given) and no label starting `gumbo:`, oldest created first.
- **REQ-INT-002**: If the last event adding the approval label to an issue was by an account without write, maintain or admin permission on the repository, then intake shall skip that issue and print why.
- **REQ-INT-003**: The intake command shall take at most `--limit` issues (1 unless given), one at a time.
- **REQ-INT-004**: If the checkout isn't on the repository's default branch, then intake shall not start, exiting with status 2.

### Working an issue

- **REQ-INT-005**: When intake takes an issue, it shall add the label `gumbo:building` before dispatching.
- **REQ-INT-013**: When intake adds a `gumbo:` label the repository lacks, it shall create the label first.
- **REQ-INT-006**: If the issue's body has no line `Spec: <path>` naming a file on the default branch as it is on `origin`, then intake shall comment that a spec is needed, label the issue `gumbo:failed`, and remove `gumbo:building`.
- **REQ-INT-007**: The intake command shall dispatch the issue's spec with `--pr`, from the default branch as it is on `origin`, with the pull request going into the default branch.
- **REQ-INT-008**: The intake command shall put `Closes #<issue>` in the pull request's description.
- **REQ-INT-009**: When a dispatch that started ends, intake shall comment on the issue with the result and the pull request's link if one was opened, and replace `gumbo:building` with `gumbo:review` if the dispatch exited 0 and `gumbo:failed` otherwise.
- **REQ-INT-010**: If a dispatch exits with status 2, then intake shall remove `gumbo:building`, comment with the reason, and take no further issue.
- **REQ-INT-011**: The intake command shall never change the approval label, close an issue, or comment on an issue it didn't take.

### Ending

- **REQ-INT-012**: When an intake that started ends, the intake command shall exit with status 0 if every issue it took ended labelled `gumbo:review` or there was nothing to take, and 1 otherwise.

## Scenarios

### SCN-001: An approved issue becomes a pull request

Covers: REQ-INT-001, REQ-INT-003, REQ-INT-005, REQ-INT-013, REQ-INT-007, REQ-INT-008, REQ-INT-009, REQ-INT-011, REQ-INT-012

Given two approved issues naming specs, the older one approved by a maintainer, and a fake forge
When `gumbo intake` runs
Then only the older issue is dispatched, the missing `gumbo:` labels are created, it is labelled `gumbo:building` then `gumbo:review`, the pull request says `Closes #<issue>`, the issue gets one comment with the link, and the exit status is 0

### SCN-002: Approval must come from a maintainer

Covers: REQ-INT-002

Given an approved issue whose label was added by an account with read permission
When intake runs
Then the issue is skipped with a printed reason and gets no label or comment

### SCN-003: No spec, or no start

Covers: REQ-INT-006, REQ-INT-010, REQ-INT-012

Given an issue with no `Spec:` line, and an issue whose dispatch refuses to start
When intake runs on each
Then the first is labelled `gumbo:failed` with a comment, the second loses `gumbo:building` and gets the reason, and the exit status is 1

### SCN-004: Wrong branch

Covers: REQ-INT-004

Given a checkout on a branch other than the default
When intake runs
Then it exits 2 and touches no issue

## Ruling

Ruled 2026-12-07 by delegate, under the owner's standing instruction to rule factory specs that a
cross-family lagniappe review approves. Antigravity vetoed two drafts (exit statuses that
contradicted each other, label rules that conflicted, and a bundled requirement) and approved the third.

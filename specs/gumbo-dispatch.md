---
id: SPEC-gumbo-dispatch
title: Dispatcher v0, from an approved spec to a reviewed branch with receipts
status: ruled
owner: Noladev
date: 2026-12-07
decisions: []
---

# Dispatcher v0, from an approved spec to a reviewed branch with receipts

## Intent

Today a person drives every build by hand: start an agent, run the checks, ask for a review,
collect the evidence. `gumbo dispatch --spec FILE --author ENGINE --judge ENGINE` does that loop
for one approved spec. It refuses to start without checks, and on request on a nearly empty allowance window,
makes a fresh git worktree, has the author engine build from the spec within a time limit, runs
the project's own checks, has a different engine review the change against the spec, allows one
retry, and leaves a branch plus an evidence file a person can turn into a pull request. The checks
are locked when the run starts, so the author can't redefine what passing means, and every result
comes from a check Gumbo ran itself, not from the agent's word. The spec is a file in any format.

## Not in scope

- Pushing, pull requests and CI rounds, which SPEC-gumbo-dispatch-pr adds behind `--pr`.
- Picking up issues, schedules or any trigger other than a person running the command.
- Splitting a spec into tasks. v0 builds the whole spec as one task.
- Cheaper models for leaf tasks; that experiment needs tasks first.
- Choosing what the checks are. The project lists them.
- Cleaning up old worktrees and branches. Git's own commands do that.

## Requirements

### Setup

- **REQ-DSP-001**: The dispatch command shall read the checks from `.gumbo/checks` as it is at the base, one shell command per line, ignoring blank lines and lines starting with `#`.
- **REQ-DSP-002**: If `.gumbo/checks` is missing or lists no command, then the dispatch command shall not start, exiting with status 2.
- **REQ-DSP-003**: If the author and judge are the same engine, then the dispatch command shall not start, exiting with status 2.
- **REQ-DSP-004**: If `--min-remaining N` is given and any allowance window the author or judge reports has under N percent left, then the dispatch command shall not start, exiting with status 2, naming the window.
- **REQ-DSP-005**: When a dispatch starts, Gumbo shall create branch `gumbo/<run id>` in a new worktree under `.gumbo/worktrees/`, from `--base` or the current commit.
- **REQ-DSP-006**: When a dispatch starts, Gumbo shall record the SHA-256 hash of the `.gumbo/checks` file it read, with line endings normalized to LF.

### The loop

- **REQ-DSP-007**: The dispatcher shall give each engine the spec's path and its text unchanged, and shall never parse the spec.
- **REQ-DSP-008**: The dispatcher shall run the author in the worktree with edit rights, allowed to run exactly the listed checks.
- **REQ-DSP-020**: The dispatcher shall stop an author run after `--max-minutes` (30 unless given).
- **REQ-DSP-010**: When an author run ends, however it ended, the dispatcher shall commit any changes in the worktree to the branch.
- **REQ-DSP-009**: If, after that commit, `.gumbo/checks` in the worktree no longer has the recorded hash, then the dispatcher shall reject the attempt as invalid and stop, running no checks, review or retry.
- **REQ-DSP-011**: While the checks still have the recorded hash, the dispatcher shall run every check in the worktree itself after the commit and keep each one's command, exit status, duration and output.
- **REQ-DSP-012**: When the author run succeeded and every check passes, the dispatcher shall have the judge engine review the branch's change since the base against the spec, read-only.
- **REQ-DSP-013**: If the author run errors or times out, a check fails, or the judge vetoes or fails to give a valid verdict, then the dispatcher shall run one more attempt on the same branch, handled the same way with what went wrong in the author's prompt, and no more.

### Evidence

- **REQ-DSP-014**: The dispatcher shall write a run record for each attempt in `.gumbo/runs/<run id>/`, holding the checks' hash and each check's command, exit status and duration.
- **REQ-DSP-015**: When a dispatch that started ends, Gumbo shall write `evidence.md` in `.gumbo/runs/<run id>/`, naming the spec, base, branch, worktree, each attempt's results, and the run record IDs, and print its path.
- **REQ-DSP-016**: When a dispatch that started ends, the dispatch command shall exit with status 0 if the last attempt's checks all passed and the judge approved, and 1 otherwise.
- **REQ-DSP-017**: The dispatcher shall leave the worktree and branch in place.
- **REQ-DSP-018**: The dispatcher shall push only when given `--pr`.
- **REQ-DSP-019**: The dispatcher shall never change the person's own checkout (its branch, index or files) outside `.gumbo/`.
- **REQ-DSP-021**: The dispatcher shall keep its `.gumbo/` files out of git status, except `.gumbo/checks` and `.gumbo/tasks`, using an ignore file there.

## Scenarios

### SCN-001: A spec becomes an approved branch

Covers: REQ-DSP-001, REQ-DSP-005, REQ-DSP-006, REQ-DSP-007, REQ-DSP-008, REQ-DSP-020, REQ-DSP-010, REQ-DSP-011, REQ-DSP-012, REQ-DSP-014, REQ-DSP-015, REQ-DSP-016, REQ-DSP-017, REQ-DSP-018, REQ-DSP-019, REQ-DSP-021

Given a repo whose `.gumbo/checks` lists one passing command, and fake author and judge engines that write a file and approve
When `gumbo dispatch --spec specs/a.md --author A --judge B` runs
Then the author got the spec's text and the check as its only command, branch `gumbo/<id>` holds the author's file, the judge saw the diff, the record holds the check's result and the hash, `evidence.md` names the branch and verdict, the exit status is 0, the worktree remains, nothing was pushed, the person's branch and files are unchanged, `git status` is clean, and `.gumbo/checks` isn't ignored

### SCN-002: One retry after a failing check

Covers: REQ-DSP-013, REQ-DSP-016

Given a check that fails on the first attempt and passes after the author's second run
When dispatch runs
Then the second author prompt contains the check's output, there are two attempts, and the exit status is 0; had it failed twice, the status would be 1 after exactly two attempts

### SCN-003: The author edits the checks

Covers: REQ-DSP-009

Given an author that rewrites `.gumbo/checks` to `true`
When dispatch runs
Then the attempt is invalid, no check, review or retry runs, and the exit status is 1

### SCN-004: Refusing to start

Covers: REQ-DSP-002, REQ-DSP-003, REQ-DSP-004

Given no `.gumbo/checks`, or one with only comments, or the same engine as author and judge, or a judge window below `--min-remaining`
When dispatch runs
Then no worktree is created and the exit status is 2

## Ruling

Ruled 2026-12-07 by delegate, under the owner's standing instruction to rule factory specs that a
cross-family lagniappe review approves. Antigravity vetoed three drafts (scope creep, a
contradiction in exit statuses, bundled requirements, and ordering between the lock, the commit
and the checks) and approved the fourth with notes only.

Amended 2026-12-07 for SPEC-gumbo-dispatch-pr: REQ-DSP-018 now allows pushing under `--pr`, and REQ-DSP-012 drops its `gumbo lagniappe` example to stay within the size limit; for SPEC-gumbo-dispatch-tasks, REQ-DSP-021 also keeps `.gumbo/tasks` visible to git.
